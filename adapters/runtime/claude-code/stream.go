package claudecode

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/fapost-reel/reel/domain/artifacts"
)

// transcript reads the CLI's stream: every line is cleared of secrets, kept, then understood.
type transcript struct {
	emit func(kind, message string)
	// room is what is left of the size of the kept file.
	file *os.File
	room int
	cut  bool

	// model is the one the answers name, "" while none did: the first line only repeats the name that
	// was asked for. unoffered says that the CLI has no such model for the person.
	model, version string
	// resets is when the limit that refuses requests is lifted, by the newest word of the provider.
	resets    time.Time
	unoffered bool
	end       *ending
	// junk says that some line could not be read.
	junk bool
}

// ending is the line that closes a run.
type ending struct {
	IsError        bool              `json:"is_error"`
	APIErrorStatus *int              `json:"api_error_status"`
	APIError       string            `json:"api_error"`
	TerminalReason string            `json:"terminal_reason"`
	Result         string            `json:"result"`
	Denials        []json.RawMessage `json:"permission_denials"`
	DurationMS     *float64          `json:"duration_ms"`
	CostUSD        *float64          `json:"total_cost_usd"`
	Usage          struct {
		Input      *float64 `json:"input_tokens"`
		Output     *float64 `json:"output_tokens"`
		CacheRead  *float64 `json:"cache_read_input_tokens"`
		CacheWrite *float64 `json:"cache_creation_input_tokens"`
	} `json:"usage"`
}

// eachLine drains a stream to its end whatever its lines are: a CLI whose output nobody takes
// stands still. A line is cleared of secrets before anything sees it; one over the limit is only
// reported.
func eachLine(from io.Reader, see func(clean []byte, long bool)) {
	lines := bufio.NewReaderSize(from, 64<<10)
	for {
		line, long, err := nextLine(lines)
		switch {
		case long:
			see(nil, true)
		case len(bytes.TrimSpace(line)) > 0:
			see(artifacts.Redact(line), false)
		}
		if err != nil {
			return
		}
	}
}

func (t *transcript) read(from io.Reader) {
	eachLine(from, func(line []byte, long bool) {
		if long {
			t.junk = true
			t.keep([]byte(longLine))
			return
		}
		t.keep(line)
		t.understand(line)
	})
}

// nextLine reads one line. One over the limit is passed over and only reported.
func nextLine(from *bufio.Reader) (line []byte, long bool, err error) {
	for {
		part, err := from.ReadSlice('\n')
		if long = long || len(line)+len(part) > lineLimit; long {
			line = nil
		} else {
			line = append(line, part...)
		}
		if err != bufio.ErrBufferFull {
			return line, long, err
		}
	}
}

func (t *transcript) keep(line []byte) {
	switch {
	case t.cut:
	case len(line) > t.room:
		t.cut = true
		_, _ = t.file.WriteString(cutLine)
	default:
		t.room -= len(line)
		_, _ = t.file.Write(line)
	}
}

func (t *transcript) understand(line []byte) {
	var event struct {
		Type, Subtype string
		Model         string `json:"model"`
		Version       string `json:"claude_code_version"`
	}
	if json.Unmarshal(line, &event) != nil {
		t.junk = true
		return
	}
	// Each shape is read on its own: a field of the same name means other things elsewhere.
	switch {
	case event.Type == "system" && event.Subtype == "init":
		t.version = event.Version
		t.emit("started", short(event.Model+", Claude Code "+event.Version))
	case event.Type == "system" && event.Subtype == "api_retry":
		var retry struct {
			Attempt int    `json:"attempt"`
			Status  int    `json:"error_status"`
			Error   string `json:"error"`
		}
		_ = json.Unmarshal(line, &retry)
		t.emit("retry", short(fmt.Sprintf("retry %d after %d %s", retry.Attempt, retry.Status, retry.Error)))
	case event.Type == "system" && event.Subtype == "permission_denied":
		var refusal struct {
			Tool string `json:"tool_name"`
		}
		_ = json.Unmarshal(line, &refusal)
		t.emit("permission", short(refusal.Tool+" was refused"))
	case event.Type == "rate_limit_event":
		var limit struct {
			Info struct {
				Status string `json:"status"`
				Type   string `json:"rateLimitType"`
				// ResetsAt is in seconds since the epoch.
				ResetsAt int64 `json:"resetsAt"`
				// Overage is the status of the paid use past the limit.
				Overage string `json:"overageStatus"`
			} `json:"rate_limit_info"`
		}
		_ = json.Unmarshal(line, &limit)
		// The status of the whole says whether requests are refused; one window's "rejected" does not.
		// Where paid use goes on past the limit they are not.
		switch status := limit.Info.Status; {
		case status == "rejected" && limit.Info.ResetsAt > 0 && !strings.HasPrefix(limit.Info.Overage, "allowed"):
			t.resets = time.Unix(limit.Info.ResetsAt, 0)
		case status != "":
			t.resets = time.Time{}
		}
		if status := limit.Info.Status; status != "" && status != "allowed" {
			t.emit("limit", short(limit.Info.Type+" "+status))
		}
	case event.Type == "assistant":
		t.answer(line)
		t.tools(line)
	case event.Type == "result":
		var end ending
		if json.Unmarshal(line, &end) != nil {
			t.junk = true
			return
		}
		t.end = &end
	}
}

// synthetic is the model the CLI names on a message it wrote itself, such as an error.
const synthetic = "<synthetic>"

// unoffered is how the CLI marks its answer about a model the person cannot use.
const unoffered = "model_not_found"

// unofferedMessage sends a person to the page where the model is chosen.
func unofferedMessage(model, then string) string {
	return fmt.Sprintf("Claude does not offer you the model %q: choose another on the page Flow, then %s", model, then)
}

// answer notes which model answered. A helper's message is not the stage's.
func (t *transcript) answer(line []byte) {
	var said struct {
		Error   string `json:"error"`
		Parent  string `json:"parent_tool_use_id"`
		Message struct {
			Model string `json:"model"`
		} `json:"message"`
	}
	_ = json.Unmarshal(line, &said)
	t.unoffered = t.unoffered || said.Error == unoffered
	if model := said.Message.Model; model != "" && model != synthetic && said.Parent == "" {
		t.model = model
	}
}

func (t *transcript) tools(line []byte) {
	var said struct {
		Message struct {
			Content []struct {
				Type, Name string
				Input      struct {
					Command string `json:"command"`
					File    string `json:"file_path"`
					Pattern string `json:"pattern"`
				}
			}
		}
	}
	_ = json.Unmarshal(line, &said)
	for _, use := range said.Message.Content {
		if use.Type == "tool_use" {
			t.emit("tool", short(strings.TrimSpace(use.Name+" "+use.Input.Command+use.Input.File+use.Input.Pattern)))
		}
	}
}

// short is a message fit for the journal: one line, without secrets, of a bounded length.
func short(s string) string {
	s = strings.Join(strings.Fields(string(artifacts.Redact([]byte(s)))), " ")
	if runes := []rune(s); len(runes) > 300 {
		return string(runes[:300]) + "…"
	}
	return s
}
