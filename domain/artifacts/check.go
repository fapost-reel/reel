package artifacts

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/fapost-reel/reel/domain/jigformat"
)

// Question is one thing a stage cannot decide alone. It carries what the stage would choose and
// why, so that an autopilot without stops has something to apply and a person has a hint.
type Question struct {
	ID          string   `json:"id"`
	Text        string   `json:"text"`
	Options     []string `json:"options"`
	Recommended string   `json:"recommended"`
	Reason      string   `json:"reason"`
}

// Answer is the decision on one question. The choice may be none of the options: a person is not
// bound by them.
type Answer struct {
	ID     string `json:"id"`
	Choice string `json:"choice"`
	Reason string `json:"reason,omitempty"`
}

type questionsFile struct {
	Questions []Question `json:"questions"`
}

type answersFile struct {
	Answers []Answer `json:"answers"`
}

// Check checks the form of an artifact's content. No stage sees an artifact that did not pass.
func Check(kind Kind, content []byte) error {
	switch kind {
	case Questions:
		_, err := ParseQuestions(content)
		return err
	case Answers:
		_, err := ParseAnswers(content)
		return err
	// Consolidation may change the project's knowledge, so its report comes with the patch, as a change does.
	case Change, Knowledge:
		if _, err := ParseChange(content); err != nil {
			return err
		}
		return checkClass(kind, content)
	case PullRequest:
		_, err := ParsePullRequest(content)
		return err
	case Findings:
		_, err := ParseFindings(content)
		return err
	case Release:
		_, err := ParseRelease(content)
		return err
	case Conflict:
		_, err := ParseConflict(content)
		return err
	case Classification:
		// Without both the answer is none: taken for anything, it would be the lowest class.
		class, reason := AskedClass(kind, content)
		if !utf8.Valid(content) || blank(class) || blank(reason) {
			return errors.New("artifacts: the classification does not name its class and class_reason in front matter")
		}
		return checkClass(kind, content)
	case Design:
		if _, err := ParseDesign(content); err != nil {
			return err
		}
		return checkClass(kind, content)
	case Alternatives:
		if err := CheckShown(kind, content); err != nil {
			return err
		}
		return checkClass(kind, content)
	case Brief, Discovery, Specification, Plan, Verification, Review, PlanCheck, Refusal:
		if !utf8.Valid(content) || len(bytes.TrimSpace(content)) == 0 {
			return fmt.Errorf("artifacts: the %s is empty or not text", kind)
		}
		front := jigformat.ParseDocument(content)
		if result, _ := front.Get("result"); (kind == Verification || kind == Review) && result != "passed" && result != "failed" &&
			!(kind == Verification && result == "unproven") {
			return NoResult(kind)
		}
		if checks := ChecksOf(content); kind == Refusal && checks != "failed" && checks != "blocked" {
			return fmt.Errorf("artifacts: the %s does not say in its front matter what the scripts came to, failed or blocked", kind)
		}
		if _, ok := PlanFindings(content); kind == PlanCheck && !ok {
			return fmt.Errorf("artifacts: the plan_check names no number of findings, 0 to %d, in its front matter", findingsLimit)
		}
		return checkClass(kind, content)
	}
	return fmt.Errorf("artifacts: unknown kind %q", kind)
}

// NoResult is the refusal of a verification or a review that names no result Reel knows.
func NoResult(kind Kind) error {
	return fmt.Errorf("artifacts: the %s names no result, passed or failed, in its front matter", kind)
}

// findingsLimit is how many findings a check of a plan reports at most, as in Jig.
const findingsLimit = 8

// PlanFindings is the number of findings a plan_check names, and whether it names one it may.
func PlanFindings(content []byte) (int, bool) {
	value, _ := jigformat.ParseDocument(content).Get("findings")
	n, err := strconv.Atoi(value)
	return n, err == nil && n >= 0 && n <= findingsLimit
}

func checkClass(kind Kind, content []byte) error {
	if class, _ := AskedClass(kind, content); class != "" && !slices.Contains([]string{"T0", "T1", "T2", "T3", "T4"}, class) {
		return fmt.Errorf("artifacts: the %s names the class %q", kind, class)
	}
	return nil
}

// AskedClass is the risk class a classification, a discovery, a design, a specification, the
// alternatives, a plan or the report of a change names in its front matter, with the reason given
// for it, or "".
func AskedClass(kind Kind, content []byte) (class, reason string) {
	switch kind {
	case Discovery, Design, Specification, Alternatives, Plan, Classification:
	case Change:
		c, err := ParseChange(content)
		if err != nil {
			return "", ""
		}
		content = []byte(c.Summary)
	default:
		return "", ""
	}
	front := jigformat.ParseDocument(content)
	class, _ = front.Get("class")
	reason, _ = front.Get("class_reason")
	return class, reason
}

// DidNotPass reports whether a verification or a review says that the work may not go on. A refusal never
// does. A verification of work that could not be proven here goes on only where nothing is open but checks of
// the pull request and what Reel says could not run here. With the latter the mode of the run is asked too,
// see nodes.GoesOn.
func DidNotPass(kind Kind, content []byte) bool {
	switch kind {
	case Refusal:
		return true
	case Review:
		return resultWord(content) == "failed"
	case Verification:
		result := resultWord(content)
		return result != "passed" && !(result == "unproven" && onlyCI(content))
	}
	return false
}

// ResultOf is what a verification says of the work, "passed", "failed" or "unproven", and "" for one that
// says none.
func ResultOf(content []byte) string {
	switch result := resultWord(content); result {
	case "passed", "failed", "unproven":
		return result
	}
	return ""
}

// ParseQuestions reads a questions artifact and refuses one that leaves nothing to choose.
func ParseQuestions(content []byte) ([]Question, error) {
	var f questionsFile
	if err := json.Unmarshal(content, &f); err != nil {
		return nil, fmt.Errorf("artifacts: the questions are not JSON: %w", err)
	}
	if len(f.Questions) == 0 {
		return nil, errors.New("artifacts: there is no question")
	}
	seen := map[string]bool{}
	for _, q := range f.Questions {
		switch {
		case blank(q.ID) || seen[q.ID]:
			return nil, fmt.Errorf("artifacts: the question id %q is empty or repeated", q.ID)
		case blank(q.Text):
			return nil, fmt.Errorf("artifacts: the question %s has no text", q.ID)
		case len(q.Options) == 0 || slices.ContainsFunc(q.Options, blank):
			return nil, fmt.Errorf("artifacts: the question %s has no options or an empty one", q.ID)
		case !slices.Contains(q.Options, q.Recommended):
			return nil, fmt.Errorf("artifacts: the question %s recommends none of its options", q.ID)
		case blank(q.Reason):
			return nil, fmt.Errorf("artifacts: the question %s does not say why it recommends that", q.ID)
		}
		seen[q.ID] = true
	}
	return f.Questions, nil
}

// ParseAnswers reads an answers artifact.
func ParseAnswers(content []byte) ([]Answer, error) {
	var f answersFile
	if err := json.Unmarshal(content, &f); err != nil {
		return nil, fmt.Errorf("artifacts: the answers are not JSON: %w", err)
	}
	if len(f.Answers) == 0 {
		return nil, errors.New("artifacts: there is no answer")
	}
	seen := map[string]bool{}
	for _, a := range f.Answers {
		if blank(a.ID) || seen[a.ID] || blank(a.Choice) {
			return nil, fmt.Errorf("artifacts: the answer to %q has no id of its own or no choice", a.ID)
		}
		seen[a.ID] = true
	}
	return f.Answers, nil
}

// EncodeAnswers writes an answers artifact.
func EncodeAnswers(answers []Answer) ([]byte, error) {
	return json.Marshal(answersFile{answers})
}

func blank(s string) bool { return strings.TrimSpace(s) == "" }
