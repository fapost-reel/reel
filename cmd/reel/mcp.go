package main

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"os"

	"github.com/fapost-reel/reel/adapters/delivery/daemon"
	"github.com/fapost-reel/reel/adapters/delivery/tools"
	"github.com/fapost-reel/reel/adapters/delivery/tools/mcp"
	"github.com/fapost-reel/reel/internal/buildinfo"
)

// stdin is what an agent's client writes to `reel mcp`.
var stdin io.Reader = os.Stdin

// notRunning is what every tool says while no daemon answers. The daemon is not started from here:
// a process that outlives the client is nothing the person asked for.
const notRunning = "Reel is not running. Start it with `reel serve` (or open the Reel app), then ask again."

// serveTools is the tool server of one session of an agent's client: it serves until the client
// closes standard input, and the daemon of the data directory carries out each call.
func serveTools(ctx context.Context, data string, stdout io.Writer) error {
	dir, err := os.Getwd()
	if err != nil {
		return err
	}
	// The client starts one server a session, so this process is the conversation.
	conversation := rand.Text()
	daemonTools := daemon.ConnectTools(data)
	var list []mcp.Tool
	for _, t := range tools.All() {
		list = append(list, mcp.Tool{Name: t.Name, Description: t.Description, InputSchema: t.InputSchema})
	}
	server := &mcp.Server{Name: "reel", Version: buildinfo.Version(), Instructions: tools.Instructions, Tools: list,
		Call: func(ctx context.Context, client, name string, args json.RawMessage) (string, bool) {
			header := http.Header{}
			header.Set(tools.HeaderConversation, conversation)
			header.Set(tools.HeaderClient, clientName(client))
			header.Set(tools.HeaderDir, url.PathEscape(dir))
			status, body, err := daemonTools.Call(ctx, name, header, args)
			var reply tools.Reply
			switch {
			case errors.Is(err, daemon.ErrNotRunning):
				return notRunning, true
			case err != nil:
				return "Reel did not answer: " + err.Error(), true
			case status == http.StatusServiceUnavailable:
				return "Reel is starting. Ask again in a moment.", true
			case status != http.StatusOK || json.Unmarshal(body, &reply) != nil:
				return "Reel did not answer: it may be another version than this `reel mcp`. Start the session again.", true
			}
			return reply.Text, reply.Error
		}}
	return server.Serve(ctx, stdin, stdout)
}

// clientName keeps what a client says of itself to what a header and the journal take.
func clientName(client string) string {
	out := make([]rune, 0, len(client))
	for _, r := range client {
		if r > ' ' && r < 0x7f && len(out) < 64 {
			out = append(out, r)
		}
	}
	return string(out)
}
