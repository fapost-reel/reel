//go:build ignore

// sanitize turns one raw capture of record.sh into the two files kept in the repository:
// <case>.jsonl, the event stream with identifiers, paths, signatures and timestamps
// replaced and init lists cut to an allow-list (keys and types stay), and
// <case>.meta.json, which holds only the fields written out below.
//
//	go run sanitize.go -raw RAW/<runtime>/<case> -out ../../<runtime>/testdata
package main

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

type object = map[string]any

var (
	raw = flag.String("raw", "", "raw capture of one case")
	out = flag.String("out", "", "testdata directory of the runtime")
)

func check(err error) {
	if err != nil {
		panic(err)
	}
}

func read(name string) []byte {
	data, err := os.ReadFile(filepath.Join(*raw, name))
	check(err)
	return data
}

func exists(name string) bool {
	_, err := os.Stat(filepath.Join(*raw, name))
	return err == nil
}

// --- replacing what identifies a machine, an account or a run ------------------------

var (
	uuid      = regexp.MustCompile(`[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}`)
	ids       = regexp.MustCompile(`\b(msg|toolu|call|ses|prt|resp|req|chatcmpl|fc|rs)_[A-Za-z0-9]{8,}\b`)
	hashes    = regexp.MustCompile(`\b[0-9a-f]{40}\b`)
	socket    = regexp.MustCompile(`/tmp/cc-socks/\d+\.sock`)
	leftovers = regexp.MustCompile(`(/private)?/var/folders/[^"\s']*|/private/tmp/[^"\s']*`)
	replaced  = map[string]string{}
	seen      = map[string]int{}
	paths     *strings.Replacer
	port      string
)

// placeholder numbers each distinct identifier, so that equal ones stay equal.
func placeholder(kind, value string, format func(int) string) string {
	if known, ok := replaced[value]; ok {
		return known
	}
	seen[kind]++
	replaced[value] = format(seen[kind])
	return replaced[value]
}

func clean(text string) string {
	if strings.HasPrefix(text, "The user doesn't want to proceed") {
		text = "The user doesn't want to proceed [vendor text removed]"
	}
	text = paths.Replace(text)
	if port != "" && port != "0" {
		text = strings.ReplaceAll(text, "127.0.0.1:"+port, "127.0.0.1:PORT")
	}
	text = socket.ReplaceAllString(text, "/tmp/agent.sock")
	text = leftovers.ReplaceAllString(text, "/tmp/other")
	text = uuid.ReplaceAllStringFunc(text, func(found string) string {
		return placeholder("uuid", found, func(n int) string { return fmt.Sprintf("00000000-0000-4000-8000-%012d", n) })
	})
	text = ids.ReplaceAllStringFunc(text, func(found string) string {
		prefix, _, _ := strings.Cut(found, "_")
		return placeholder(prefix, found, func(n int) string { return fmt.Sprintf("%s_%d", prefix, n) })
	})
	return hashes.ReplaceAllString(text, strings.Repeat("0", 40))
}

var timeKeys = map[string]bool{"timestamp": true, "written_at": true, "resetsAt": true, "overageResetsAt": true, "credential_expires_at": true}

// State of the person's subscription: keys and types stay, the values are made up.
var accountKeys = map[string]any{"utilization": json.Number("0.5"), "overageDisabledReason": "reason-placeholder",
	"overageStatus": "status-placeholder"}

func walk(value any, key string, inTime bool) any {
	switch typed := value.(type) {
	case object:
		for name, child := range typed {
			// The provider's HTTP response headers travel inside an OpenCode error.
			if name == "date" && key == "responseHeaders" {
				typed[name] = "Sat, 01 Jan 2000 00:00:00 GMT"
				continue
			}
			if made, ok := accountKeys[name]; ok {
				typed[name] = made
				continue
			}
			typed[name] = walk(child, name, key == "time")
		}
		return typed
	case []any:
		for i, child := range typed {
			typed[i] = walk(child, key, false)
		}
		return typed
	case string:
		switch {
		case timeKeys[key]:
			return "2000-01-01T00:00:00.000Z"
		case key == "signature" && typed != "":
			return "signature-placeholder"
		}
		return clean(typed)
	case json.Number:
		if timeKeys[key] || (inTime && (key == "start" || key == "end")) {
			// Keep the unit: Claude Code's resetsAt is in seconds (10 digits), OpenCode's
			// times are in milliseconds (13).
			if len(typed.String()) <= 10 {
				return json.Number("1000000000")
			}
			return json.Number("1000000000000")
		}
	}
	return value
}

var builtinTool = regexp.MustCompile(`^[A-Z][A-Za-z]+$`)

// reduceInit keeps the canaries and the built-in tool names of an init event's lists and
// reports how long each list was.
func reduceInit(event object) map[string]int {
	counts := map[string]int{}
	for _, key := range []string{"plugins", "skills", "slash_commands", "mcp_servers", "agents", "tools"} {
		list, ok := event[key].([]any)
		if !ok {
			continue
		}
		counts[key] = len(list)
		kept := []any{}
		for _, item := range list {
			name, _ := item.(string)
			if entry, ok := item.(object); ok {
				name, _ = entry["name"].(string)
			}
			if strings.HasPrefix(name, "canary-") || (key == "tools" && builtinTool.MatchString(name)) {
				kept = append(kept, item)
			}
		}
		event[key] = kept
	}
	for _, key := range []string{"terminal_slash_commands"} {
		if _, ok := event[key]; ok {
			event[key] = []any{}
		}
	}
	return counts
}

func encode(value any, indent string) []byte {
	var buffer bytes.Buffer
	encoder := json.NewEncoder(&buffer)
	encoder.SetEscapeHTML(false)
	encoder.SetIndent("", indent)
	check(encoder.Encode(value))
	return buffer.Bytes()
}

func decode(data []byte) (value object, err error) {
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber()
	err = decoder.Decode(&value)
	return value, err
}

// --- what the meta file says ---------------------------------------------------------

func final(runtime string, event object) bool {
	switch runtime {
	case "claude-code":
		return event["type"] == "result"
	case "codex":
		return event["type"] == "turn.completed" || event["type"] == "turn.failed"
	}
	part, _ := event["part"].(object)
	return event["type"] == "error" || (event["type"] == "step_finish" && part["reason"] == "stop")
}

// zeros replaces every 0 with "unavailable": a CLI prints 0 for what the provider never
// sent, so a 0 cannot be told from nothing. It reports whether any number is left.
func zeros(value any) (any, bool) {
	switch typed := value.(type) {
	case object:
		left := false
		for name, child := range typed {
			replaced, some := zeros(child)
			typed[name], left = replaced, left || some
		}
		return typed, left
	case json.Number:
		if n, err := strconv.ParseFloat(typed.String(), 64); err == nil && n == 0 {
			return "unavailable", false
		}
		return typed, true
	}
	return value, false
}

func observation(source, aggregate string, values object) any {
	if _, left := zeros(values); !left {
		return "unavailable"
	}
	seen := object{"source": source, "values": values}
	if aggregate != "" {
		seen["aggregate"] = aggregate
	}
	return seen
}

// observe copies numbers from the last event of a type.
func observe(events []object, source string, pick func(object) object) any {
	for i := len(events) - 1; i >= 0; i-- {
		if events[i]["type"] == source {
			return observation(source, "", pick(events[i]))
		}
	}
	return "unavailable"
}

// add sums two trees of numbers of the same shape.
func add(total, more any) any {
	switch typed := more.(type) {
	case object:
		into, ok := total.(object)
		if !ok {
			into = object{}
		}
		for name, child := range typed {
			into[name] = add(into[name], child)
		}
		return into
	case json.Number:
		sum, _ := strconv.ParseFloat(typed.String(), 64)
		if before, ok := total.(json.Number); ok {
			n, _ := strconv.ParseFloat(before.String(), 64)
			sum += n
		}
		return json.Number(strconv.FormatFloat(sum, 'f', -1, 64))
	}
	return total
}

// steps sums one field of OpenCode's step_finish events, which each report one step.
func steps(events []object, field string) any {
	var total any
	for _, event := range events {
		if part, ok := event["part"].(object); ok && event["type"] == "step_finish" {
			total = add(total, object{field: part[field]})
		}
	}
	values, _ := total.(object)
	return observation("step_finish", "sum", values)
}

func only(from any, keys ...string) object {
	source, _ := from.(object)
	picked := object{}
	for _, key := range keys {
		if value, ok := source[key]; ok {
			picked[key] = value
		}
	}
	return picked
}

func usageAndCost(runtime string, events []object) (usage, cost any) {
	usage, cost = "unavailable", "unavailable"
	switch runtime {
	case "claude-code":
		usage = observe(events, "result", func(e object) object {
			return only(e["usage"], "input_tokens", "output_tokens", "cache_creation_input_tokens", "cache_read_input_tokens")
		})
		cost = observe(events, "result", func(e object) object {
			picked := only(e, "total_cost_usd")
			models, _ := e["modelUsage"].(object)
			for _, model := range models {
				if basis, ok := model.(object)["costBasis"]; ok {
					picked["costBasis"] = basis
				}
			}
			return picked
		})
	case "codex":
		usage = observe(events, "turn.completed", func(e object) object {
			// A copy: the zeros are replaced in meta, never in the stream.
			copied, _ := add(nil, e["usage"]).(object)
			return copied
		})
	case "opencode":
		usage, cost = steps(events, "tokens"), steps(events, "cost")
	}
	return usage, cost
}

// canaries reports which planted texts reached the provider, and the tools offered.
func canaries(runtime string) any {
	files, _ := filepath.Glob(filepath.Join(*raw, "requests", "request-*.json"))
	channels := map[string]string{
		"project_instructions": "CANARY-PROJECT-INSTRUCTIONS", "user_instructions": "CANARY-USER-INSTRUCTIONS",
		"project_skill": "CANARY-PROJECT-SKILL", "user_skill": "CANARY-USER-SKILL",
	}
	if runtime == "opencode" {
		channels["project_claude_skill"] = "CANARY-PROJECT-CLAUDE-SKILL"
		channels["user_claude_skill"] = "CANARY-USER-CLAUDE-SKILL"
		channels["project_claude_md"] = "CANARY-PROJECT-CLAUDE-MD"
		channels["user_claude_md"] = "CANARY-USER-CLAUDE-MD"
	}
	found, tools, models := map[string]bool{}, []string{}, 0
	// Whether a tool result went back to the model, and whether it was a refusal by
	// the operating system: a stream may say nothing about either.
	returned, refused := false, false
	for channel := range channels {
		found[channel] = false
	}
	for _, file := range files {
		data, err := os.ReadFile(file)
		check(err)
		body, err := decode(data)
		if err != nil {
			continue
		}
		models++
		for _, key := range []string{"input", "messages"} {
			items, _ := body[key].([]any)
			for _, item := range items {
				entry, _ := item.(object)
				text := string(encode(entry, ""))
				if entry["type"] == "function_call_output" || entry["role"] == "tool" || strings.Contains(text, `"type":"tool_result"`) {
					returned = true
					refused = refused || strings.Contains(text, "operation not permitted")
				}
			}
		}
		for channel, text := range channels {
			found[channel] = found[channel] || bytes.Contains(data, []byte(text))
		}
		offered, _ := body["tools"].([]any)
		if len(offered) <= len(tools) {
			continue
		}
		tools = []string{}
		for _, tool := range offered {
			entry, _ := tool.(object)
			if function, nested := entry["function"].(object); nested {
				entry = function
			}
			name, _ := entry["name"].(string)
			if name == "" {
				name, _ = entry["type"].(string)
			}
			if strings.HasPrefix(name, "mcp__") {
				name = "mcp__other"
			}
			tools = append(tools, name)
		}
	}
	if models == 0 {
		return "unavailable"
	}
	return object{"canaries": found, "tools": tools, "tool_result_sent": returned, "tool_result_not_permitted": refused}
}

func main() {
	flag.Parse()
	info := map[string]string{}
	for _, line := range strings.Split(string(read("info")), "\n") {
		key, value, _ := strings.Cut(line, "=")
		info[key] = value
	}
	project, home := info["project"], info["home"]
	port = info["port"]
	pairs := []string{}
	for _, pair := range [][2]string{{project, "/tmp/project"}, {home, "/tmp/config-home"}} {
		plain := strings.TrimPrefix(pair[0], "/private")
		// Claude Code also names a directory after the project path with "/" and "." as "-".
		encoded := strings.NewReplacer("/", "-", ".", "-", "_", "-").Replace(pair[0])
		pairs = append(pairs, pair[0], pair[1], plain, pair[1], encoded, strings.ReplaceAll(pair[1], "/", "-"))
	}
	pairs = append(pairs, os.Getenv("HOME"), "/home/user")
	paths = strings.NewReplacer(pairs...)

	events, kept, counts := []object{}, []byte{}, map[string]int{}
	for n, line := range bytes.Split(read("events.jsonl"), []byte("\n")) {
		if len(bytes.TrimSpace(line)) == 0 {
			continue
		}
		event, err := decode(line)
		if err != nil {
			// Never copy an unreadable line: it has not been sanitized.
			check(fmt.Errorf("event line %d is not a JSON object", n+1))
		}
		if event["type"] == "system" && event["subtype"] == "init" {
			counts = reduceInit(event)
		}
		event = walk(event, "", false).(object)
		events = append(events, event)
		kept = append(kept, encode(event, "")...)
	}

	runtime := info["runtime"]
	ending := "unfinished"
	switch {
	case len(events) == 0:
		ending = "empty"
	case final(runtime, events[len(events)-1]):
		ending = "final"
	case info["signal"] != "":
		ending = "killed"
	}
	command := []string{}
	for _, file := range []string{"env", "argv"} {
		for _, word := range strings.Split(strings.TrimSuffix(string(read(file)), "\x00"), "\x00") {
			command = append(command, clean(word))
		}
	}
	stderr := clean(string(read("stderr")))
	if len(stderr) > 600 {
		stderr = stderr[:600]
	}
	number := func(key string) any { return json.Number(info[key]) }
	flagValue := func(key string) any {
		if value, err := strconv.ParseBool(info[key]); err == nil {
			return value
		}
		return nil
	}
	usage, cost := usageAndCost(runtime, events)
	// The user hook is planted in the throwaway home, which a real run does not use.
	var hookFired any = object{"project": exists("hooks/project"), "user": exists("hooks/user")}
	if info["provider"] == "real" {
		hookFired = "unavailable"
	}
	meta := object{
		"runtime": runtime, "version": info["version"], "date": info["date"], "case": info["case"],
		"provider": info["provider"], "model": info["model"], "command": command,
		"exit_code": number("exit_code"), "signal": info["signal"], "ending": ending,
		"child_survived": flagValue("child_survived"), "file_written": flagValue("file_written"),
		"stderr": stderr, "usage": usage, "cost": cost,
		// A real provider's requests are not captured.
		"request":    canaries(runtime),
		"hook_fired": hookFired,
	}
	if log, err := os.ReadFile(filepath.Join(*raw, "requests", "log")); err == nil {
		meta["provider_requests"] = strings.Count(string(log), " POST ")
	}
	// With the person's own config home and no isolation flags, --bare counts their plugins.
	if len(counts) > 0 && info["case"] != "bare-no-key" {
		meta["init_counts"] = counts
	}
	check(os.MkdirAll(*out, 0o755))
	check(os.WriteFile(filepath.Join(*out, info["case"]+".jsonl"), kept, 0o644))
	check(os.WriteFile(filepath.Join(*out, info["case"]+".meta.json"), encode(meta, "  "), 0o644))
}
