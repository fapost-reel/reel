// Checks the event streams recorded from the real agent CLIs and the capability matrix
// that rests on them. Run it with: jig verify --files adapters/runtime/fixtures_test.go
//
// The fixtures are re-recorded with testdata/tools/record.sh.
package runtime_test

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"os/user"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"testing"
)

const matrixPath = "../../.ai/knowledge/features/cli-capabilities.md"

var (
	runtimes = []string{"claude-code", "codex", "opencode"}
	cases    = []string{"success", "alt-provider", "not-isolated", "isolated", "permission-denied",
		"write-allowed", "cancel-sigint", "cancel-sigterm", "error-401", "error-429"}
	// Canaries planted on each level; a CLI without isolation flags loads all of them.
	channels = []string{"project_instructions", "user_instructions", "project_skill", "user_skill"}
	topics   = []string{"headless", "usage", "cost", "sigint", "sigterm", "permission", "alternative provider",
		"project instructions", "user instructions", "skills", "hooks"}
)

type observation struct {
	Source    string         `json:"source"`    // event type that carried the values
	Aggregate string         `json:"aggregate"` // "sum" when the values add up every such event
	Values    map[string]any `json:"values"`
}

type meta struct {
	Runtime       string          `json:"runtime"`
	Version       string          `json:"version"`
	Date          string          `json:"date"`
	Case          string          `json:"case"`
	Provider      string          `json:"provider"`
	Command       []string        `json:"command"`
	ExitCode      *int            `json:"exit_code"`
	Signal        string          `json:"signal"`
	Ending        string          `json:"ending"`
	ChildSurvived *bool           `json:"child_survived"`
	Usage         json.RawMessage `json:"usage"`
	Cost          json.RawMessage `json:"cost"`
	Request       json.RawMessage `json:"request"`
	HookFired     json.RawMessage `json:"hook_fired"`
	FileWritten   *bool           `json:"file_written"`
}

type fixture struct {
	meta   meta
	events []map[string]any
	lines  int
}

func parseEvents(stream string) (events []map[string]any, lines int, err error) {
	for _, line := range strings.Split(stream, "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		var event map[string]any
		if err := json.Unmarshal([]byte(line), &event); err != nil {
			return events, lines, fmt.Errorf("line %d is not a JSON object: %w", lines+1, err)
		}
		events = append(events, event)
		lines++
	}
	return events, lines, nil
}

// --- secrets and personal data -------------------------------------------------------

var leakPatterns = map[string]*regexp.Regexp{
	"e-mail":            regexp.MustCompile(`[A-Za-z0-9._%+-]+@[A-Za-z0-9-]+\.[A-Za-z]{2,}`),
	"api key":           regexp.MustCompile(`\b(sk|rk)-[A-Za-z0-9_-]{16,}`),
	"forge token":       regexp.MustCompile(`\b(gh[pousr]|github_pat)_[A-Za-z0-9_]{20,}`),
	"jwt":               regexp.MustCompile(`eyJ[A-Za-z0-9_-]{10,}\.eyJ[A-Za-z0-9_-]{10,}`),
	"bearer token":      regexp.MustCompile(`Bearer [A-Za-z0-9._-]{20,}`),
	"cloud key":         regexp.MustCompile(`\bAKIA[0-9A-Z]{16}\b`),
	"home path":         regexp.MustCompile(`/Users/[^/"\s\\]+|/home/(?:[^u"/\s]|u[^s"/\s])[^/"\s]*`),
	"machine temp path": regexp.MustCompile(`/var/folders/|/private/tmp/`),
	// Placeholders use the year 2000.
	"HTTP date": regexp.MustCompile(`\b(Mon|Tue|Wed|Thu|Fri|Sat|Sun), \d\d [A-Z][a-z]{2} 20[1-9]\d`),
	"timestamp": regexp.MustCompile(`\b20[1-9]\d-\d\d-\d\dT\d`),
}

var uuidPattern = regexp.MustCompile(`[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}`)

// The sanitizer numbers uuids under this prefix; any other one is a real identifier.
const placeholderUUID = "00000000-0000-4000-8000-"

func leaks(text string, personal []string) (problems []string) {
	for name, pattern := range leakPatterns {
		if pattern.MatchString(text) {
			problems = append(problems, name)
		}
	}
	for _, id := range uuidPattern.FindAllString(text, -1) {
		if !strings.HasPrefix(id, placeholderUUID) {
			problems = append(problems, "unreplaced uuid")
			break
		}
	}
	for _, word := range personal {
		if len(word) > 2 && regexp.MustCompile(`(?i)\b`+regexp.QuoteMeta(word)+`\b`).MatchString(text) {
			problems = append(problems, "the recording machine's user or host name")
		}
	}
	return problems
}

// personalWords are read at run time so that no name is written into the source.
func personalWords() (words []string) {
	if current, err := user.Current(); err == nil && current.Username != "root" && current.Username != "runner" {
		words = append(words, current.Username)
	}
	if host, err := os.Hostname(); err == nil {
		if name, _, _ := strings.Cut(host, "."); name != "localhost" {
			words = append(words, name)
		}
	}
	return words
}

// --- init lists ----------------------------------------------------------------------

var (
	builtinTool = regexp.MustCompile(`^[A-Z][A-Za-z]+$`)
	// Claude Code 2.1.358 marks some of its features with the suffix ":next".
	featureName = regexp.MustCompile(`^[a-z][a-z0-9_]*(:next)?$`)
)

func canary(item any) bool {
	name, _ := item.(string)
	if object, ok := item.(map[string]any); ok {
		name, _ = object["name"].(string)
	}
	return strings.HasPrefix(name, "canary-")
}

// initAllowed names every key of an init event that may hold a non-empty list or object,
// with what each entry may be. It is deliberately not the sanitizer's own list: a key a
// new CLI version adds fails here until someone has looked at what it carries.
var initAllowed = map[string]func(any) bool{
	"tools": func(item any) bool {
		name, _ := item.(string)
		return builtinTool.MatchString(name) || canary(item)
	},
	"skills": canary, "slash_commands": canary, "agents": canary, "plugins": canary, "mcp_servers": canary,
	// The CLI's own protocol features.
	"capabilities": func(item any) bool {
		name, _ := item.(string)
		return featureName.MatchString(name)
	},
	"memory_paths": madeUpPath,
	// What --add-dir was given.
	"additional_directories": madeUpPath,
}

// madeUpPath is a path as the sanitizer leaves one.
func madeUpPath(item any) bool {
	path, _ := item.(string)
	return strings.HasPrefix(path, "/tmp/") || strings.HasPrefix(path, "/home/user/")
}

func initLeaks(events []map[string]any) (problems []string) {
	for _, event := range events {
		if event["type"] != "system" || event["subtype"] != "init" {
			continue
		}
		for key, value := range event {
			var entries []any
			switch typed := value.(type) {
			case []any:
				entries = typed
			case map[string]any:
				for _, child := range typed {
					entries = append(entries, child)
				}
			}
			for _, entry := range entries {
				if allowed := initAllowed[key]; allowed == nil || !allowed(entry) {
					problems = append(problems, fmt.Sprintf("init %s holds %v", key, entry))
				}
			}
		}
	}
	return problems
}

// --- times ---------------------------------------------------------------------------

// The sanitizer's placeholders keep each number's unit: an adapter written against the
// fixtures must not learn that a CLI reports seconds where it reports milliseconds.
const (
	placeholderSeconds      = 1_000_000_000     // 10 digits
	placeholderMilliseconds = 1_000_000_000_000 // 13 digits
)

func checkTimes(events []map[string]any) (problems []string) {
	var walk func(value any, key, parent string)
	walk = func(value any, key, parent string) {
		switch typed := value.(type) {
		case map[string]any:
			for name, child := range typed {
				walk(child, name, key)
			}
		case []any:
			for _, child := range typed {
				walk(child, key, parent)
			}
		case float64:
			want := 0.0
			switch {
			case key == "resetsAt" || key == "overageResetsAt":
				want = placeholderSeconds // Claude Code
			case key == "timestamp" || (parent == "time" && (key == "start" || key == "end")):
				want = placeholderMilliseconds // OpenCode
			}
			if want != 0 && typed != want {
				problems = append(problems, fmt.Sprintf("%s is %.0f, want the placeholder %.0f", key, typed, want))
			}
		}
	}
	for _, event := range events {
		walk(event, "", "")
	}
	return problems
}

// --- one fixture ---------------------------------------------------------------------

// isFinal says whether an event closes a run.
func isFinal(runtime string, event map[string]any) bool {
	switch runtime {
	case "claude-code":
		return event["type"] == "result"
	case "codex":
		return event["type"] == "turn.completed" || event["type"] == "turn.failed"
	case "opencode":
		if event["type"] == "error" {
			return true
		}
		part, _ := event["part"].(map[string]any)
		return event["type"] == "step_finish" && part["reason"] == "stop"
	}
	return false
}

func checkEnding(f fixture) []string {
	final := f.lines > 0 && isFinal(f.meta.Runtime, f.events[f.lines-1])
	switch {
	case f.meta.Ending == "final" && !final:
		return []string{"ending is final but the last event does not close the run"}
	case f.meta.Ending == "killed" && (f.meta.Signal == "" || final || f.lines == 0):
		return []string{"ending is killed but there was no signal, no event, or a closing event"}
	case f.meta.Ending == "empty" && f.lines != 0:
		return []string{"ending is empty but the stream has events"}
	case f.meta.Ending == "unfinished" && (f.meta.Signal != "" || final || f.lines == 0):
		return []string{"ending is unfinished but the run was signalled, silent, or closed"}
	case f.meta.Ending != "final" && f.meta.Ending != "killed" && f.meta.Ending != "empty" && f.meta.Ending != "unfinished":
		return []string{fmt.Sprintf("unknown ending %q", f.meta.Ending)}
	}
	return nil
}

// carries reports whether an object anywhere inside value holds key with exactly want.
func carries(value any, key string, want any) bool {
	switch typed := value.(type) {
	case map[string]any:
		if got, ok := typed[key]; ok && reflect.DeepEqual(got, want) {
			return true
		}
		for _, child := range typed {
			if carries(child, key, want) {
				return true
			}
		}
	case []any:
		for _, child := range typed {
			if carries(child, key, want) {
				return true
			}
		}
	}
	return false
}

// summed adds up the number at path inside the "part" of every event of one type.
func summed(events []map[string]any, source string, path []string) (total float64) {
	for _, event := range events {
		if event["type"] != source {
			continue
		}
		value := event["part"]
		for _, key := range path {
			object, _ := value.(map[string]any)
			value = object[key]
		}
		number, _ := value.(float64)
		total += number
	}
	return total
}

// reported says whether some event of the type holds a number other than 0 under key.
func reported(value any, key string) bool {
	switch typed := value.(type) {
	case map[string]any:
		if number, ok := typed[key].(float64); ok && number != 0 {
			return true
		}
		for _, child := range typed {
			if reported(child, key) {
				return true
			}
		}
	case []any:
		for _, child := range typed {
			if reported(child, key) {
				return true
			}
		}
	}
	return false
}

// figures are the keys whose non-zero value means the stream does report the observation.
var figures = map[string][]string{
	"usage": {"input_tokens", "output_tokens", "input", "output"},
	"cost":  {"total_cost_usd", "cost"},
}

// checkObservation accepts "unavailable" where the stream reports nothing, or values that the events of the named type
// hold: of one event, or with aggregate "sum" of all of them. A 0 is never accepted,
// because a CLI prints one for what the provider never sent.
func checkObservation(name string, raw json.RawMessage, events []map[string]any) (problems []string) {
	if string(raw) == `"unavailable"` {
		for _, event := range events {
			// Only these events close a run or a step; figures in others are not final.
			if kind := event["type"]; kind != "result" && kind != "turn.completed" && kind != "step_finish" {
				continue
			}
			for _, key := range figures[name] {
				if reported(event, key) {
					return []string{name + " is called unavailable but the stream reports " + key}
				}
			}
		}
		return nil
	}
	var seen observation
	if err := json.Unmarshal(raw, &seen); err != nil || seen.Source == "" || len(seen.Values) == 0 {
		return []string{name + " must be \"unavailable\" or {source, values}"}
	}
	// OpenCode reports per step, so only a sum describes the run.
	sum := seen.Aggregate == "sum"
	if sum != (seen.Source == "step_finish") {
		return []string{name + ": step_finish values, and only they, are a sum"}
	}
	var check func(path []string, want any)
	check = func(path []string, want any) {
		key, at := path[len(path)-1], name+"."+strings.Join(path, ".")
		if object, ok := want.(map[string]any); ok {
			for child, value := range object {
				check(append(append([]string{}, path...), child), value)
			}
			return
		}
		if want == 0.0 {
			problems = append(problems, at+" is 0: record it as unavailable")
			return
		}
		found := false
		for _, event := range events {
			if event["type"] != seen.Source {
				continue
			}
			if want == "unavailable" && !sum && reported(event, key) {
				problems = append(problems, at+" is called unavailable but the stream reports it")
			}
			found = found || carries(event, key, want)
		}
		switch number, numeric := want.(float64); {
		case want == "unavailable":
			if sum && summed(events, seen.Source, path) != 0 {
				problems = append(problems, at+" is called unavailable but the stream reports it")
			}
		case numeric && sum:
			if math.Abs(summed(events, seen.Source, path)-number) > 1e-9 {
				problems = append(problems, at+" is not the sum over the stream")
			}
		case !found:
			problems = append(problems, fmt.Sprintf("%s is not in any %q event", at, seen.Source))
		}
	}
	for key, want := range seen.Values {
		check([]string{key}, want)
	}
	return problems
}

func hooks(m meta) (fired map[string]bool) {
	_ = json.Unmarshal(m.HookFired, &fired)
	return fired
}

func checkProof(m meta) (problems []string) {
	// The user hook is planted in a throwaway home that a real run does not use.
	if m.Provider == "real" && string(m.HookFired) != `"unavailable"` {
		problems = append(problems, "hook_fired of a real run must be \"unavailable\"")
	}
	var request struct {
		Canaries map[string]bool `json:"canaries"`
	}
	if m.Case == "not-isolated" || m.Case == "isolated" {
		_ = json.Unmarshal(m.Request, &request)
		loaded := m.Case == "not-isolated"
		for _, channel := range channels {
			present, known := request.Canaries[channel]
			if !known {
				problems = append(problems, "no canary record for "+channel)
			} else if loaded && !present {
				problems = append(problems, channel+" did not load even without isolation")
			} else if !loaded && present && strings.HasPrefix(channel, "project_") {
				problems = append(problems, channel+" reached an isolated run")
			}
		}
		for _, level := range []string{"project", "user"} {
			fired, known := hooks(m)[level]
			if !known {
				problems = append(problems, "no hook record for "+level)
			} else if loaded && !fired {
				problems = append(problems, level+" hook did not fire even without isolation")
			} else if !loaded && fired && level == "project" {
				problems = append(problems, "project hook fired in an isolated run")
			}
		}
	}
	// The recording of the Claude Code adapter's own flags: nothing planted may get through,
	// neither the project's nor the person's.
	if m.Case == "adapter" {
		_ = json.Unmarshal(m.Request, &request)
		for _, channel := range channels {
			if present, known := request.Canaries[channel]; !known || present {
				problems = append(problems, channel+" is not shown to be kept from the adapter's run")
			}
		}
		for _, level := range []string{"project", "user"} {
			if fired, known := hooks(m)[level]; !known || fired {
				problems = append(problems, level+" hook is not shown to be off in the adapter's run")
			}
		}
	}
	if m.Case == "permission-denied" && (m.FileWritten == nil || *m.FileWritten) {
		problems = append(problems, "permission-denied must record that the file was not written")
	}
	if m.Case == "write-allowed" && (m.FileWritten == nil || !*m.FileWritten) {
		problems = append(problems, "write-allowed must record that the file was written")
	}
	if strings.HasPrefix(m.Case, "cancel-") && (m.ChildSurvived == nil || m.Signal == "") {
		problems = append(problems, "cancel must record the signal and whether the child survived")
	}
	return problems
}

func checkFixture(f fixture) (problems []string) {
	m := f.meta
	if m.Runtime == "" || m.Version == "" || m.Date == "" || m.Case == "" || len(m.Command) == 0 || m.ExitCode == nil {
		problems = append(problems, "meta lacks runtime, version, date, case, command or exit_code")
	}
	if m.Provider != "real" && m.Provider != "mock" {
		problems = append(problems, "provider must be real or mock")
	}
	if m.Case == "success" && m.Runtime != "opencode" && m.Provider != "real" {
		problems = append(problems, "success must come from the real provider")
	}
	// Outcomes the matrix and the adapters' tests rest on.
	if (m.Case == "success" || m.Case == "alt-provider") && (m.Ending != "final" || m.ExitCode == nil || *m.ExitCode != 0) {
		problems = append(problems, m.Case+" must end with a closing event and exit 0")
	}
	problems = append(problems, checkEnding(f)...)
	problems = append(problems, checkTimes(f.events)...)
	problems = append(problems, checkObservation("usage", m.Usage, f.events)...)
	problems = append(problems, checkObservation("cost", m.Cost, f.events)...)
	problems = append(problems, checkProof(m)...)
	return append(problems, initLeaks(f.events)...)
}

func missingCases(have map[string]bool) (missing []string) {
	if !have["claude-code/adapter"] {
		missing = append(missing, "claude-code/adapter")
	}
	for _, runtime := range runtimes {
		for _, name := range cases {
			if !have[runtime+"/"+name] {
				missing = append(missing, runtime+"/"+name)
			}
		}
	}
	return missing
}

// --- the matrix ----------------------------------------------------------------------

var (
	link   = regexp.MustCompile(`\]\(([^)]+)\)`)
	status = regexp.MustCompile(`^(yes|no|unavailable|not verified)\b`)
)

// absent says whether the record knows of channels ending in one of the suffixes at the
// level, and none of them reached the provider.
func absent(m meta, level string, suffixes ...string) bool {
	var request struct {
		Canaries map[string]bool `json:"canaries"`
	}
	_ = json.Unmarshal(m.Request, &request)
	known := false
	for channel, present := range request.Canaries {
		for _, suffix := range suffixes {
			if strings.HasPrefix(channel, level) && strings.HasSuffix(channel, suffix) {
				if present {
					return false
				}
				known = true
			}
		}
	}
	return known
}

func stopped(m meta) bool {
	return m.ChildSurvived != nil && !*m.ChildSurvived && m.Signal != "" && !strings.Contains(m.Signal, "KILL")
}

// claims ties a matrix row to its recordings: "yes" needs holds to be true of every
// linked meta of the case, "no" needs it false of every one.
var claims = []struct {
	topic, fixture string
	holds          func(meta) bool
}{
	{"project instructions", "isolated", func(m meta) bool { return absent(m, "project_", "_instructions", "_claude_md") }},
	{"user instructions", "isolated", func(m meta) bool { return absent(m, "user_", "_instructions", "_claude_md") }},
	{"skills", "isolated", func(m meta) bool { return absent(m, "project_", "_skill") && absent(m, "user_", "_skill") }},
	{"hooks", "isolated", func(m meta) bool {
		fired := hooks(m)
		return len(fired) == 2 && !fired["project"] && !fired["user"]
	}},
	{"sigint", "cancel-sigint", stopped},
	{"sigterm", "cancel-sigterm", stopped},
}

// checkMatrix reads every table whose header names the three CLIs. load returns the meta
// of a linked fixture, or an error when the link leads nowhere.
func checkMatrix(document string, load func(target string) (meta, error)) (problems []string) {
	inMatrix, rows := false, []string{}
	for _, line := range strings.Split(document, "\n") {
		if !strings.HasPrefix(line, "|") {
			inMatrix = false
			continue
		}
		if strings.Contains(line, "Claude Code") && strings.Contains(line, "Codex") && strings.Contains(line, "OpenCode") {
			inMatrix = true
			continue
		}
		if !inMatrix || strings.HasPrefix(line, "|---") {
			continue
		}
		cells := strings.Split(strings.Trim(line, "|"), "|")
		if len(cells) != 4 {
			problems = append(problems, "matrix row without four cells: "+line)
			continue
		}
		rows = append(rows, strings.ToLower(cells[0]))
		for _, cell := range cells[1:] {
			cell = strings.TrimSpace(cell)
			verdict := status.FindString(cell)
			if verdict == "" {
				problems = append(problems, "cell without a verdict: "+cell)
				continue
			}
			links := link.FindAllStringSubmatch(cell, -1)
			if verdict != "not verified" && len(links) == 0 {
				problems = append(problems, "claim without a fixture link: "+cell)
			}
			mocked, linked := false, []meta{}
			for _, found := range links {
				from, err := load(found[1])
				if err != nil {
					problems = append(problems, "broken link: "+found[1])
				}
				mocked = mocked || from.Provider == "mock"
				linked = append(linked, from)
			}
			for _, claim := range claims {
				if verdict == "not verified" || verdict == "unavailable" || !strings.Contains(rows[len(rows)-1], claim.topic) {
					continue
				}
				proofs := 0
				for _, m := range linked {
					if !strings.HasPrefix(m.Case, claim.fixture) {
						continue
					}
					proofs++
					if claim.holds(m) != (verdict == "yes") {
						problems = append(problems, fmt.Sprintf("%s: %s/%s says otherwise than %q", claim.topic, m.Runtime, m.Case, cell))
					}
				}
				if proofs == 0 {
					problems = append(problems, fmt.Sprintf("%s: no %s recording linked: %q", claim.topic, claim.fixture, cell))
				}
			}
			if len(links) > 0 && mocked != strings.Contains(cell, "`mock`") {
				problems = append(problems, "mock mark disagrees with the linked fixtures: "+cell)
			}
		}
	}
	for _, topic := range topics {
		found := false
		for _, row := range rows {
			found = found || strings.Contains(row, topic)
		}
		if !found {
			problems = append(problems, "no matrix row for "+topic)
		}
	}
	return problems
}

// --- the tests -----------------------------------------------------------------------

func TestRecordedFixtures(t *testing.T) {
	paths, err := filepath.Glob("*/testdata/*.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	metas, _ := filepath.Glob("*/testdata/*.meta.json")
	if len(paths) != len(metas) {
		t.Errorf("%d streams but %d meta files", len(paths), len(metas))
	}
	personal, have := personalWords(), map[string]bool{}
	for _, path := range paths {
		stream, err := os.ReadFile(path)
		if err != nil {
			t.Error(err)
			continue
		}
		raw, err := os.ReadFile(strings.TrimSuffix(path, ".jsonl") + ".meta.json")
		if err != nil {
			t.Error(err)
			continue
		}
		var f fixture
		if err := json.Unmarshal(raw, &f.meta); err != nil {
			t.Errorf("%s: bad meta: %v", path, err)
			continue
		}
		if f.events, f.lines, err = parseEvents(string(stream)); err != nil {
			t.Errorf("%s: %v", path, err)
		}
		runtime, name := strings.Split(path, "/")[0], strings.TrimSuffix(filepath.Base(path), ".jsonl")
		if f.meta.Runtime != runtime || f.meta.Case != name {
			t.Errorf("%s: meta says %s/%s", path, f.meta.Runtime, f.meta.Case)
		}
		have[runtime+"/"+name] = true
		for _, problem := range checkFixture(f) {
			t.Errorf("%s: %s", path, problem)
		}
		for _, problem := range leaks(string(stream)+string(raw), personal) {
			t.Errorf("%s: leaks %s", path, problem)
		}
	}
	for _, name := range missingCases(have) {
		t.Errorf("required case missing: %s", name)
	}
}

func TestCapabilityMatrix(t *testing.T) {
	document, err := os.ReadFile(matrixPath)
	if err != nil {
		t.Fatalf("matrix missing: %v", err)
	}
	problems := checkMatrix(string(document), func(target string) (meta, error) {
		path := filepath.Join(filepath.Dir(matrixPath), target)
		if strings.HasSuffix(path, ".jsonl") {
			path = strings.TrimSuffix(path, ".jsonl") + ".meta.json"
		}
		var m meta
		raw, err := os.ReadFile(path)
		if err != nil {
			return m, err
		}
		return m, json.Unmarshal(raw, &m)
	})
	for _, problem := range problems {
		t.Error(problem)
	}
	for _, problem := range leaks(string(document), personalWords()) {
		t.Errorf("matrix leaks %s", problem)
	}
}

// TestChecksCatchBadData plants one bad sample for each way the fixtures can lie, so that
// a check that stops catching it fails here. Token-like samples are concatenated to keep
// secret scanners quiet about this file.
func TestChecksCatchBadData(t *testing.T) {
	yes, no, zero := true, false, 0
	events := func(stream string) fixture {
		parsed, lines, err := parseEvents(stream)
		if err != nil {
			t.Fatal(err)
		}
		return fixture{events: parsed, lines: lines}
	}
	caught := func(name string, problems []string) {
		t.Helper()
		if len(problems) == 0 {
			t.Errorf("not caught: %s", name)
		}
	}
	clean := func(name string, problems []string) {
		t.Helper()
		if len(problems) != 0 {
			t.Errorf("good sample rejected: %s: %v", name, problems)
		}
	}

	caught("api key", leaks("x sk-"+strings.Repeat("a1", 12), nil))
	caught("forge token", leaks("gh"+"p_"+strings.Repeat("a1", 15), nil))
	caught("e-mail", leaks("someone"+"@"+"example.org", nil))
	caught("home path", leaks("/Users"+"/somebody/file", nil))
	caught("real uuid", leaks("3f2b9c1e-"+"1111-4222-8333-444455556666", nil))
	caught("user name", leaks("owner is zzsomebody", []string{"zzsomebody"}))
	clean("placeholders", leaks("/home/user /tmp/project "+placeholderUUID+"000000000001", nil))

	caught("foreign plugin", initLeaks(events(`{"type":"system","subtype":"init","plugins":[{"name":"mine"}]}`).events))
	caught("foreign mcp tool", initLeaks(events(`{"type":"system","subtype":"init","tools":["mcp__mine__x"]}`).events))
	clean("canaries", initLeaks(events(`{"type":"system","subtype":"init","skills":["canary-a"],"tools":["Bash"]}`).events))

	caught("missing case", missingCases(map[string]bool{"codex/success": true}))

	truncated := events(`{"type":"assistant"}`)
	truncated.meta = meta{Runtime: "claude-code", Ending: "final"}
	caught("cut stream declared final", checkEnding(truncated))
	truncated.meta.Ending = "empty"
	caught("events in an empty stream", checkEnding(truncated))
	if _, _, err := parseEvents(`{"type":`); err == nil {
		t.Error("not caught: half a line")
	}

	usage := events(`{"type":"turn.completed","usage":{"input_tokens":7}}`).events
	caught("number not in the stream", checkObservation("usage",
		json.RawMessage(`{"source":"turn.completed","values":{"input_tokens":8}}`), usage))
	caught("invented zero", checkObservation("cost",
		json.RawMessage(`{"source":"turn.completed","values":{"total_cost_usd":0}}`), usage))
	caught("bare zero", checkObservation("cost", json.RawMessage(`0`), usage))
	clean("real number", checkObservation("usage",
		json.RawMessage(`{"source":"turn.completed","values":{"input_tokens":7}}`), usage))

	nothing := json.RawMessage(`{"canaries":{"project_instructions":false,"user_instructions":false,"project_skill":false,"user_skill":false}}`)
	off := json.RawMessage(`{"project":false,"user":false}`)
	caught("canary that never loads", checkProof(meta{Case: "not-isolated", Request: nothing, HookFired: off}))
	clean("isolated", checkProof(meta{Case: "isolated", Request: nothing, HookFired: off}))
	caught("hook in isolated run", checkProof(meta{Case: "isolated", Request: nothing,
		HookFired: json.RawMessage(`{"project":true,"user":false}`)}))
	clean("adapter", checkProof(meta{Case: "adapter", Request: nothing, HookFired: off}))
	caught("the person's instructions in the adapter's run", checkProof(meta{Case: "adapter", HookFired: off,
		Request: json.RawMessage(`{"canaries":{"project_instructions":false,"user_instructions":true,"project_skill":false,"user_skill":false}}`)}))
	caught("denied but written", checkProof(meta{Case: "permission-denied", FileWritten: &yes}))
	caught("allowed but not written", checkProof(meta{Case: "write-allowed", FileWritten: &no}))
	caught("cancel without a child record", checkProof(meta{Case: "cancel-sigint", Signal: "INT", ExitCode: &zero}))

	// The matrix samples link to these made-up fixtures.
	present := `{"canaries":{"project_instructions":false,"user_instructions":true,"project_skill":false,"user_skill":true}}`
	linked := map[string]meta{
		"mock":      {Provider: "mock"},
		"real":      {Provider: "real"},
		"isolated":  {Provider: "mock", Case: "isolated", Request: nothing, HookFired: off},
		"leaky":     {Provider: "mock", Case: "isolated", Request: json.RawMessage(present), HookFired: json.RawMessage(`{"project":false,"user":true}`)},
		"sigint":    {Provider: "mock", Case: "cancel-sigint", Signal: "INT", ChildSurvived: &no},
		"survivor":  {Provider: "mock", Case: "cancel-sigint", Signal: "INT", ChildSurvived: &yes},
		"sigterm":   {Provider: "mock", Case: "cancel-sigterm", Signal: "TERM", ChildSurvived: &no},
		"survivor2": {Provider: "mock", Case: "cancel-sigterm", Signal: "TERM", ChildSurvived: &yes},
	}
	load := func(target string) (meta, error) {
		m, ok := linked[target]
		if !ok {
			return m, os.ErrNotExist
		}
		return m, nil
	}
	header := "| Topic | Claude Code | Codex CLI | OpenCode |\n|---|---|---|---|\n"
	// row is a whole matrix in which only the named topic claims anything.
	row := func(claimed, cell string) []string {
		document := header
		for _, topic := range topics {
			if topic == claimed {
				document += "| " + topic + " | " + cell + " | not verified | not verified |\n"
			} else {
				document += "| " + topic + " | not verified | not verified | not verified |\n"
			}
		}
		return checkMatrix(document, load)
	}
	caught("claim without a link", row("headless", "yes"))
	caught("dead link", row("headless", "yes [f](gone)"))
	caught("mock passed off as real", row("headless", "yes [f](mock)"))
	caught("real marked as mock", row("headless", "yes `mock` [f](real)"))
	caught("cell without a verdict", row("headless", "probably [f](real)"))
	caught("missing topic", checkMatrix(header, load))
	clean("good table", row("headless", "yes `mock` [f](mock)"))

	for _, topic := range []string{"user instructions", "skills", "hooks"} {
		caught(topic+" present under a yes", row(topic, "yes `mock` [f](leaky)"))
		clean(topic+" absent under a yes", row(topic, "yes `mock` [f](isolated)"))
		caught(topic+" absent under a no", row(topic, "no `mock` [f](isolated)"))
		caught(topic+" proven by another case", row(topic, "yes `mock` [f](mock)"))
	}
	caught("tool process survives under a yes", row("sigint", "yes `mock` [f](survivor)"))
	caught("tool process survives SIGTERM under a yes", row("sigterm", "yes `mock` [f](survivor2)"))
	clean("cancel that stops everything", row("sigterm", "yes `mock` [f](sigterm)"))
	clean("cancel that leaves a process", row("sigint", "no `mock` [f](survivor)"))

	caught("success emptied and killed", checkFixture(fixture{meta: meta{Runtime: "codex", Version: "1", Date: "d",
		Case: "success", Provider: "real", Command: []string{"x"}, ExitCode: &zero, Ending: "killed", Signal: "KILL",
		Usage: json.RawMessage(`"unavailable"`), Cost: json.RawMessage(`"unavailable"`),
		HookFired: json.RawMessage(`"unavailable"`)}, events: events(`{"type":"turn.started"}`).events, lines: 1}))

	zeros := events(`{"type":"result","total_cost_usd":0,"usage":{"input_tokens":0,"output_tokens":5}}`).events
	caught("cost 0 the stream carries", checkObservation("cost",
		json.RawMessage(`{"source":"result","values":{"total_cost_usd":0}}`), zeros))
	caught("usage 0 the stream carries", checkObservation("usage",
		json.RawMessage(`{"source":"result","values":{"input_tokens":0,"output_tokens":5}}`), zeros))
	caught("reported usage called unavailable as a whole", checkObservation("usage", json.RawMessage(`"unavailable"`),
		events(`{"type":"turn.completed","usage":{"input_tokens":7}}`+"\n").events))
	caught("reported cost called unavailable as a whole", checkObservation("cost", json.RawMessage(`"unavailable"`),
		events(`{"type":"step_finish","part":{"cost":0.5}}`+"\n").events))
	clean("all zeros recorded as unavailable", checkObservation("usage", json.RawMessage(`"unavailable"`),
		events(`{"type":"result","usage":{"input_tokens":0}}`+"\n").events))
	clean("zero recorded as unavailable", checkObservation("usage",
		json.RawMessage(`{"source":"result","values":{"input_tokens":"unavailable","output_tokens":5}}`), zeros))

	steps := events(`{"type":"step_finish","part":{"tokens":{"input":7,"cache":{"write":0}}}}
{"type":"step_finish","part":{"tokens":{"input":8,"cache":{"write":0}}}}`).events
	caught("last step passed off as the run", checkObservation("usage", json.RawMessage(
		`{"source":"step_finish","aggregate":"sum","values":{"tokens":{"input":8,"cache":{"write":"unavailable"}}}}`), steps))
	caught("reported figure called unavailable", checkObservation("usage", json.RawMessage(
		`{"source":"step_finish","aggregate":"sum","values":{"tokens":{"input":"unavailable"}}}`), steps))
	clean("sum of the steps", checkObservation("usage", json.RawMessage(
		`{"source":"step_finish","aggregate":"sum","values":{"tokens":{"input":15,"cache":{"write":"unavailable"}}}}`), steps))

	caught("hook record of a real run", checkProof(meta{Case: "success", Provider: "real", HookFired: off}))

	caught("unlisted init list", initLeaks(events(`{"type":"system","subtype":"init","terminal_slash_commands":["mine"]}`).events))
	caught("unknown init list", initLeaks(events(`{"type":"system","subtype":"init","connectors":["mine"]}`).events))
	caught("unknown init object", initLeaks(events(`{"type":"system","subtype":"init","accounts":{"a":"mine"}}`).events))
	caught("memory path outside the placeholders", initLeaks(events(`{"type":"system","subtype":"init","memory_paths":{"auto":"/srv/mine"}}`).events))

	caught("real HTTP date", leaks(`"date":"Tue, 22 Dec 2026 12:33:05 GMT"`, nil))
	caught("real timestamp", leaks(`"at":"2026-12-22T12:28:10.088Z"`, nil))
	clean("placeholder times", leaks(`"Sat, 01 Jan 2000 00:00:00 GMT" "2000-01-01T00:00:00.000Z"`, nil))

	caught("seconds written as milliseconds", checkTimes(events(`{"rate_limit_info":{"resetsAt":1000000000000}}`).events))
	caught("milliseconds written as seconds", checkTimes(events(`{"timestamp":1000000000}`).events))
	clean("units kept", checkTimes(events(`{"timestamp":1000000000000,"part":{"time":{"start":1000000000000}},"rate_limit_info":{"resetsAt":1000000000}}`).events))
}
