package artifacts

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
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
		_, err := ParseChange(content)
		return err
	case PullRequest:
		_, err := ParsePullRequest(content)
		return err
	case Brief, Specification, Verification:
		if !utf8.Valid(content) || len(bytes.TrimSpace(content)) == 0 {
			return fmt.Errorf("artifacts: the %s is empty or not text", kind)
		}
		if result, _ := jigformat.ParseDocument(content).Get("result"); kind == Verification && result != "passed" && result != "failed" {
			return fmt.Errorf("artifacts: the verification names no result, passed or failed, in its front matter")
		}
		if class := RaisedClass(content); kind == Specification && class != "" && !slices.Contains([]string{"T0", "T1", "T2", "T3", "T4"}, class) {
			return fmt.Errorf("artifacts: the specification names the class %q", class)
		}
		return nil
	}
	return fmt.Errorf("artifacts: unknown kind %q", kind)
}

// RaisedClass is the risk class a specification asks for in its front matter, or "".
func RaisedClass(specification []byte) string {
	class, _ := jigformat.ParseDocument(specification).Get("class")
	return class
}

// VerificationFailed reports whether a verification says that the work did not pass.
func VerificationFailed(verification []byte) bool {
	result, _ := jigformat.ParseDocument(verification).Get("result")
	return result == "failed"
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
