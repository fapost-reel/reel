//go:build ignore

// mock is a provider on 127.0.0.1 that speaks Anthropic Messages, OpenAI Responses and
// OpenAI Chat Completions with scripted answers, so a real CLI can be recorded without a
// key. It saves each request body (never a header, so no credential reaches disk) for
// sanitize.go to look for canaries in.
//
//	go run mock.go -dir DIR -scenario text|tool|401|429 [-cmd 'shell command']
//
// It listens on a free port and writes the number to DIR/port.
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"sync/atomic"
)

// Deliberately odd numbers: finding them in a CLI's output proves it passes the
// provider's usage through instead of estimating. The OpenAI protocols count
// cached tokens inside the input, Anthropic's beside it; each answer keeps its own rule.
const (
	inputTokens      = 1237
	outputTokens     = 89
	cacheReadTokens  = 4211
	cacheWriteTokens = 317
	reasoningTokens  = 53
)

var (
	dir      = flag.String("dir", ".", "where requests and the port are written")
	scenario = flag.String("scenario", "text", "text, tool, 401 or 429")
	command  = flag.String("cmd", "true", "shell command of the scripted tool call")
	counter  atomic.Int64
)

type object = map[string]any

func main() {
	flag.Parse()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	check(err)
	check(os.MkdirAll(*dir, 0o700))
	port := fmt.Sprint(listener.Addr().(*net.TCPAddr).Port)
	check(os.WriteFile(filepath.Join(*dir, "port"), []byte(port), 0o600))
	check(http.Serve(listener, http.HandlerFunc(serve)))
}

func check(err error) {
	if err != nil {
		panic(err)
	}
}

func serve(w http.ResponseWriter, r *http.Request) {
	raw, _ := io.ReadAll(r.Body)
	n := counter.Add(1)
	check(os.WriteFile(filepath.Join(*dir, fmt.Sprintf("request-%03d.json", n)), raw, 0o600))
	log, err := os.OpenFile(filepath.Join(*dir, "log"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	check(err)
	fmt.Fprintln(log, n, r.Method, r.URL.Path)
	log.Close()

	var body object
	_ = json.Unmarshal(raw, &body)
	if r.Method != http.MethodPost {
		// Health checks and model lists.
		reply(w, 200, object{"object": "list", "data": []any{}, "models": []any{}})
		return
	}
	switch *scenario {
	case "401":
		reply(w, 401, object{"type": "error", "error": object{"type": "authentication_error", "code": "invalid_api_key", "message": "mock: invalid api key"}})
		return
	case "429":
		w.Header().Set("retry-after", "1")
		reply(w, 429, object{"type": "error", "error": object{"type": "rate_limit_error", "code": "rate_limit_exceeded", "message": "mock: rate limit reached"}})
		return
	}
	switch r.URL.Path {
	case "/v1/messages":
		messages(w, body)
	case "/v1/responses":
		responses(w, body)
	case "/v1/chat/completions":
		chat(w, body)
	case "/v1/messages/count_tokens":
		reply(w, 200, object{"input_tokens": inputTokens})
	default:
		reply(w, 404, object{"error": object{"message": "mock: no such path"}})
	}
}

func reply(w http.ResponseWriter, status int, body object) {
	w.Header().Set("content-type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}

func stream(w http.ResponseWriter) func(event string, data object) {
	w.Header().Set("content-type", "text/event-stream")
	return func(event string, data object) {
		encoded, _ := json.Marshal(data)
		if event != "" {
			fmt.Fprintf(w, "event: %s\n", event)
		}
		fmt.Fprintf(w, "data: %s\n\n", encoded)
		w.(http.Flusher).Flush()
	}
}

// wantsTool decides from the request, not from a counter, because title and other side
// requests reach the same path: they offer no shell tool, and the turn after the call
// carries its result.
func wantsTool(body object, history string) (name string, ok bool) {
	if *scenario != "tool" {
		return "", false
	}
	items, _ := body[history].([]any)
	for _, item := range items {
		entry, _ := item.(object)
		if entry["type"] == "function_call_output" || entry["role"] == "tool" {
			return "", false
		}
		content, _ := entry["content"].([]any)
		for _, block := range content {
			if part, _ := block.(object); part["type"] == "tool_result" {
				return "", false
			}
		}
	}
	tools, _ := body["tools"].([]any)
	for _, tool := range tools {
		entry, _ := tool.(object)
		if function, nested := entry["function"].(object); nested {
			entry = function
		}
		switch entry["name"] {
		case "Bash", "bash", "shell", "exec_command", "shell_command":
			return entry["name"].(string), true
		}
	}
	// A denied tool may be left out of the list; call it anyway to record what happens.
	if len(tools) > 1 {
		switch history {
		case "input":
			return "exec_command", true
		case "messages":
			return "bash", true
		}
	}
	return "", false
}

func arguments(tool string) string {
	args := object{"command": *command, "description": "scripted step"}
	switch tool {
	case "exec_command":
		args = object{"cmd": *command}
	case "shell":
		args = object{"command": []string{"bash", "-lc", *command}}
	case "shell_command":
		args = object{"command": *command}
	}
	encoded, _ := json.Marshal(args)
	return string(encoded)
}

func messages(w http.ResponseWriter, body object) {
	send := stream(w)
	emit := func(kind string, data object) { data["type"] = kind; send(kind, data) }
	emit("message_start", object{"message": object{
		"id": fmt.Sprintf("msg_mock%d", counter.Load()), "type": "message", "role": "assistant", "model": body["model"],
		"content": []any{}, "stop_reason": nil,
		"usage": object{"input_tokens": inputTokens, "output_tokens": 1,
			"cache_read_input_tokens": cacheReadTokens, "cache_creation_input_tokens": cacheWriteTokens},
	}})
	stop := "end_turn"
	if tool, ok := wantsTool(body, "messages"); ok {
		if tool == "bash" {
			tool = "Bash"
		}
		stop = "tool_use"
		emit("content_block_start", object{"index": 0, "content_block": object{"type": "tool_use", "id": "toolu_mock1", "name": tool, "input": object{}}})
		emit("content_block_delta", object{"index": 0, "delta": object{"type": "input_json_delta", "partial_json": arguments(tool)}})
	} else {
		emit("content_block_start", object{"index": 0, "content_block": object{"type": "text", "text": ""}})
		emit("content_block_delta", object{"index": 0, "delta": object{"type": "text_delta", "text": "mock answer"}})
	}
	emit("content_block_stop", object{"index": 0})
	emit("message_delta", object{"delta": object{"stop_reason": stop}, "usage": object{"output_tokens": outputTokens}})
	emit("message_stop", object{})
}

func responses(w http.ResponseWriter, body object) {
	send := stream(w)
	emit := func(kind string, data object) { data["type"] = kind; send(kind, data) }
	id := fmt.Sprintf("resp_mock%d", counter.Load())
	emit("response.created", object{"response": object{"id": id}})
	item := object{"type": "message", "id": "msg_mock1", "role": "assistant",
		"content": []any{object{"type": "output_text", "text": "mock answer"}}}
	if tool, ok := wantsTool(body, "input"); ok {
		item = object{"type": "function_call", "id": "fc_mock1", "call_id": "call_mock1", "name": tool, "arguments": arguments(tool)}
	}
	emit("response.output_item.done", object{"output_index": 0, "item": item})
	emit("response.completed", object{"response": object{"id": id, "usage": object{
		"input_tokens": inputTokens + cacheReadTokens, "input_tokens_details": object{"cached_tokens": cacheReadTokens},
		"output_tokens": outputTokens, "output_tokens_details": object{"reasoning_tokens": reasoningTokens},
		"total_tokens": inputTokens + cacheReadTokens + outputTokens,
	}}})
}

func chat(w http.ResponseWriter, body object) {
	send := stream(w)
	chunk := func(choices []any, usage object) {
		data := object{"id": "chatcmpl-mock", "object": "chat.completion.chunk", "created": 1, "model": body["model"], "choices": choices}
		if usage != nil {
			data["usage"] = usage
		}
		send("", data)
	}
	delta := object{"role": "assistant", "content": "mock answer"}
	finish := "stop"
	if tool, ok := wantsTool(body, "messages"); ok {
		finish = "tool_calls"
		delta = object{"role": "assistant", "tool_calls": []any{object{"index": 0, "id": "call_mock1", "type": "function",
			"function": object{"name": tool, "arguments": arguments(tool)}}}}
	}
	chunk([]any{object{"index": 0, "delta": delta, "finish_reason": nil}}, nil)
	chunk([]any{object{"index": 0, "delta": object{}, "finish_reason": finish}}, nil)
	chunk([]any{}, object{"prompt_tokens": inputTokens + cacheReadTokens, "completion_tokens": outputTokens,
		"total_tokens":              inputTokens + cacheReadTokens + outputTokens,
		"prompt_tokens_details":     object{"cached_tokens": cacheReadTokens},
		"completion_tokens_details": object{"reasoning_tokens": reasoningTokens}})
	fmt.Fprint(w, "data: [DONE]\n\n")
}
