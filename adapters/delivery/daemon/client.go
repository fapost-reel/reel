package daemon

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net"
	"net/http"
	"net/url"
	"strings"
	"syscall"
)

// ErrNotRunning says that no daemon answers on the data directory.
var ErrNotRunning = errors.New("daemon: no Reel daemon runs")

// ToolPath is where a tool is called on the tools socket, its name after it.
const ToolPath = "/tool/"

// ToolClient calls the tools of the daemon of a data directory.
type ToolClient struct {
	dir  string
	http *http.Client
}

// ConnectTools makes a client of the tools socket. Nothing is opened until the first call.
func ConnectTools(dir string) *ToolClient {
	return &ToolClient{dir, client(dir, toolsSocketName)}
}

// ConnectToolSocket makes a client of a socket of tools at a path, as a conversation on the page
// has one of its own. The data directory is neither computed nor read.
func ConnectToolSocket(path string) *ToolClient {
	dial := func(ctx context.Context, _, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, "unix", path)
	}
	return &ToolClient{path, &http.Client{Transport: &http.Transport{DialContext: dial, DisableKeepAlives: true}}}
}

// maxAnswer bounds what a tool answers.
const maxAnswer = 4 << 20

// Call calls a tool with what the header says of the caller.
func (c *ToolClient) Call(ctx context.Context, name string, header http.Header, args []byte) (status int, body []byte, err error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "http://reel"+ToolPath+url.PathEscape(name), bytes.NewReader(args))
	if err != nil {
		return 0, nil, err
	}
	maps.Copy(req.Header, header)
	res, err := c.http.Do(req)
	if err != nil {
		return 0, nil, notRunning(c.dir, err)
	}
	defer res.Body.Close()
	body, err = io.ReadAll(io.LimitReader(res.Body, maxAnswer))
	return res.StatusCode, body, err
}

// notRunning says that no daemon answers, for no socket or one a daemon that crashed left behind.
func notRunning(dir string, err error) error {
	if errors.Is(err, syscall.ENOENT) || errors.Is(err, syscall.ECONNREFUSED) {
		return fmt.Errorf("%w on %s; start it with `reel serve`", ErrNotRunning, dir)
	}
	return err
}

// client speaks HTTP over a socket of a data directory.
func client(dir, name string) *http.Client {
	dial := func(ctx context.Context, _, _ string) (net.Conn, error) {
		path, err := pathOf(dir, name)
		if err != nil {
			return nil, err
		}
		return (&net.Dialer{}).DialContext(ctx, "unix", path)
	}
	return &http.Client{Transport: &http.Transport{DialContext: dial, DisableKeepAlives: true}}
}

// errUnknownCommand is the answer of a daemon that has no such command.
var errUnknownCommand = errors.New("daemon: no such command:")

// ErrNoStop says that the daemon does not know the follower's question.
var ErrNoStop = errors.New("daemon: this Reel does not answer to stop")

// ErrNoBack says that the daemon does not know "reel back".
var ErrNoBack = errors.New("daemon: this Reel does not answer to back")

// Client gives commands to the daemon of a data directory.
type Client struct {
	dir  string
	http *http.Client
}

// Connect makes a client. Nothing is opened until the first command.
func Connect(dir string) *Client { return &Client{dir, client(dir, socketName)} }

// Open asks for a link that lets a browser in once.
func (c *Client) Open(ctx context.Context) (link string, err error) {
	var out opened
	err = c.post(ctx, openPath, nil, &out)
	return out.Link, err
}

// post sends one command. in is sent as JSON unless it is nil; the answer is read into out unless
// that is nil. A command the daemon refused comes back as its words.
func (c *Client) post(ctx context.Context, path string, in, out any) error {
	var body io.Reader
	if in != nil {
		b, err := json.Marshal(in)
		if err != nil {
			return err
		}
		body = bytes.NewReader(b)
	}
	// The host is never looked up: the socket is the address.
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "http://reel"+path, body)
	if err != nil {
		return err
	}
	if in != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	res, err := c.http.Do(req)
	if err != nil {
		return notRunning(c.dir, err)
	}
	defer res.Body.Close()
	// No route answers so; a command says why it failed with another status.
	if res.StatusCode == http.StatusNotFound {
		return fmt.Errorf("%w %s", errUnknownCommand, path)
	}
	if res.StatusCode >= http.StatusBadRequest {
		text, _ := io.ReadAll(io.LimitReader(res.Body, 64<<10))
		var said failure
		if json.Unmarshal(text, &said) == nil && said.Error != "" {
			return errors.New(said.Error)
		}
		return fmt.Errorf("daemon: %s answered %s: %s", path, res.Status, strings.TrimSpace(string(text)))
	}
	if out == nil {
		return nil
	}
	return json.NewDecoder(res.Body).Decode(out)
}

// StopIfIdle asks a followed Reel to stop: it names what is under way and goes on, or names nothing
// and ends.
func (c *Client) StopIfIdle(ctx context.Context) (underWay []string, err error) {
	var out stopped
	if err = c.post(ctx, stopPath, nil, &out); errors.Is(err, errUnknownCommand) {
		err = ErrNoStop
	}
	return out.UnderWay, err
}

// Back asks a Reel that a parent runs to go back to the build before.
func (c *Client) Back(ctx context.Context) error {
	err := c.post(ctx, backPath, nil, nil)
	if errors.Is(err, errUnknownCommand) {
		return ErrNoBack
	}
	return err
}
