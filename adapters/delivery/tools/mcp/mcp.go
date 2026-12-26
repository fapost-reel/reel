// Package mcp is the little of the Model Context Protocol Reel serves to an agent's client: tools
// over JSON-RPC 2.0, one message a line on standard input and output. There are no resources, prompts
// or notifications of the server's.
package mcp

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"slices"
)

// Versions of the protocol the server speaks, the newest first: those Claude Code and Codex ask for.
var versions = []string{"2025-11-25", "2025-06-18"}

// The codes of JSON-RPC.
const (
	parseError     = -32700
	invalidRequest = -32600
	methodNotFound = -32601
	invalidParams  = -32602
)

// Tool is a tool as the client is told of it.
type Tool struct {
	Name        string          `json:"name"`
	Description string          `json:"description"`
	InputSchema json.RawMessage `json:"inputSchema"`
}

// Server serves tools to one client.
type Server struct {
	Name, Version, Instructions string
	Tools                       []Tool
	// Call carries out a tool. client is the name the client gave of itself.
	Call func(ctx context.Context, client, name string, args json.RawMessage) (text string, failed bool)

	client string
}

type request struct {
	ID     json.RawMessage `json:"id"`
	Method string          `json:"method"`
	Params json.RawMessage `json:"params"`
}

type response struct {
	Version string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Result  any             `json:"result,omitempty"`
	Error   *failure        `json:"error,omitempty"`
}

type failure struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

// maxLine bounds one message; a batch of briefs is long.
const maxLine = 16 << 20

// Serve answers the lines of in on out, one at a time, until in ends.
func (s *Server) Serve(ctx context.Context, in io.Reader, out io.Writer) error {
	lines := bufio.NewScanner(in)
	lines.Buffer(make([]byte, 64<<10), maxLine)
	encoder := json.NewEncoder(out)
	encoder.SetEscapeHTML(false)
	for lines.Scan() {
		line := bytes.TrimSpace(lines.Bytes())
		if len(line) == 0 {
			continue
		}
		answer := s.answer(ctx, line)
		if answer == nil {
			continue
		}
		answer.Version = "2.0"
		if err := encoder.Encode(answer); err != nil {
			return err
		}
	}
	if err := lines.Err(); err != nil && !errors.Is(err, io.ErrClosedPipe) {
		return err
	}
	return nil
}

// answer is what a message is answered with, nil for a notification.
func (s *Server) answer(ctx context.Context, line []byte) *response {
	var r request
	if err := json.Unmarshal(line, &r); err != nil {
		return &response{ID: json.RawMessage("null"), Error: &failure{parseError, "not JSON"}}
	}
	if r.ID == nil {
		return nil
	}
	out := &response{ID: r.ID}
	switch r.Method {
	case "initialize":
		var p struct {
			ProtocolVersion string `json:"protocolVersion"`
			ClientInfo      struct {
				Name string `json:"name"`
			} `json:"clientInfo"`
		}
		if err := json.Unmarshal(r.Params, &p); err != nil {
			out.Error = &failure{invalidParams, "the parameters cannot be read"}
			return out
		}
		s.client = p.ClientInfo.Name
		version := versions[0]
		if slices.Contains(versions, p.ProtocolVersion) {
			version = p.ProtocolVersion
		}
		out.Result = map[string]any{
			"protocolVersion": version,
			"capabilities":    map[string]any{"tools": map[string]any{}},
			"serverInfo":      map[string]any{"name": s.Name, "version": s.Version},
			"instructions":    s.Instructions,
		}
	case "ping":
		out.Result = map[string]any{}
	case "tools/list":
		out.Result = map[string]any{"tools": s.Tools}
	case "tools/call":
		var p struct {
			Name      string          `json:"name"`
			Arguments json.RawMessage `json:"arguments"`
		}
		if err := json.Unmarshal(r.Params, &p); err != nil || !slices.ContainsFunc(s.Tools, func(t Tool) bool { return t.Name == p.Name }) {
			out.Error = &failure{invalidParams, "there is no such tool"}
			return out
		}
		if len(p.Arguments) == 0 {
			p.Arguments = json.RawMessage("{}")
		}
		text, failed := s.Call(ctx, s.client, p.Name, p.Arguments)
		out.Result = map[string]any{"content": []map[string]any{{"type": "text", "text": text}}, "isError": failed}
	case "":
		out.Error = &failure{invalidRequest, "no method"}
	default:
		// A client that asks first for a newer protocol goes on to initialize.
		out.Error = &failure{methodNotFound, "Method not found"}
	}
	return out
}
