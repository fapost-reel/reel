package daemon

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"syscall"
)

// ErrNotRunning says that no daemon answers on the data directory.
var ErrNotRunning = errors.New("daemon: no Reel daemon runs")

// Client gives commands to the daemon of a data directory.
type Client struct {
	dir  string
	http *http.Client
}

// Connect makes a client. Nothing is opened until the first command.
func Connect(dir string) *Client {
	dial := func(ctx context.Context, _, _ string) (net.Conn, error) {
		path, err := socketPath(dir)
		if err != nil {
			return nil, err
		}
		return (&net.Dialer{}).DialContext(ctx, "unix", path)
	}
	return &Client{dir, &http.Client{Transport: &http.Transport{DialContext: dial, DisableKeepAlives: true}}}
}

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
	// No socket, or one a daemon that crashed left behind.
	if errors.Is(err, syscall.ENOENT) || errors.Is(err, syscall.ECONNREFUSED) {
		return fmt.Errorf("%w on %s; start it with `reel serve`", ErrNotRunning, c.dir)
	}
	if err != nil {
		return err
	}
	defer res.Body.Close()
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
