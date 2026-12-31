package external

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"

	"github.com/fapost-reel/reel/domain/tracker"
)

// BoardHTTP is a tracker that is asked over its own HTTP API. Page is where a person opens the board: Reel sends
// nothing there.
type BoardHTTP struct {
	Address string    `yaml:"address,omitempty" json:"address"`
	Page    string    `yaml:"page,omitempty" json:"page,omitempty"`
	Auth    BoardAuth `yaml:"auth,omitempty" json:"auth"`
	Who     Whose     `yaml:"who,omitempty" json:"who"`
}

// BoardAuth is the header the token goes in, after the Prefix. From is the program of the person's that holds the
// token, "" for one they type on the page.
type BoardAuth struct {
	From   string `yaml:"from,omitempty" json:"from,omitempty"`
	Header string `yaml:"header,omitempty" json:"header"`
	Prefix string `yaml:"prefix,omitempty" json:"prefix"`
}

// Whose is the request that says whose the token is, and the Place of the name in the answer.
type Whose struct {
	Call `yaml:",inline"`
	Name string `yaml:"name,omitempty" json:"name"`
}

// Request is one request to a tracker, without the token. Body is nil for none.
type Request struct {
	Method, URL string
	Body        []byte
}

var (
	authHeader = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9-]{0,63}$`)
	authPrefix = regexp.MustCompile(`^([A-Za-z][A-Za-z0-9_-]{0,30} )?$`)
	authFrom   = regexp.MustCompile(`^([a-z][a-z0-9-]{0,30})?$`)
	// boardPage is no more than a link needs, so that what a person is shown is where it leads.
	boardPage = regexp.MustCompile(`^(https://[a-z0-9.-]+(:[1-9][0-9]{0,4})?(/[A-Za-z0-9._~-]+)*)?$`)
	// clientsOwn are headers that the client writes itself, or that say how a request is carried.
	clientsOwn = regexp.MustCompile(`(?i)^(host|cookie|connection|transfer-encoding|user-agent|accept|te|trailer|upgrade|expect|(content|proxy|accept)-.*)$`)
	// inPath are the characters a request may hold after the address.
	inPath   = regexp.MustCompile(`^/[A-Za-z0-9._~!$&'()*+,;=:@/?%\[\]-]*$`)
	inBraces = regexp.MustCompile(`\{[^{}]*\}`)
	allMarks = []string{issueMark, columnMark, idMark}
)

// method is the one method a call names, with its path.
func (c Call) method() (method, path string, err error) {
	for _, m := range []struct{ method, path string }{
		{http.MethodGet, c.Get}, {http.MethodPost, c.Post}, {http.MethodPut, c.Put}, {http.MethodPatch, c.Patch},
	} {
		switch {
		case m.path == "":
		case method != "":
			return "", "", errors.New("name one method, not two")
		default:
			method, path = m.method, m.path
		}
	}
	return method, path, nil
}

// Line is the call as the first line of a request, with its marks: "GET /api/issues/{issue}".
func (c Call) Line() string {
	method, path, _ := c.method()
	return method + " " + path
}

// checkHTTP says what of the requests cannot be taken.
func (d DeclaredBoard) checkHTTP() error {
	h := d.HTTP
	if err := tracker.CheckAddress(h.Address); err != nil {
		return fmt.Errorf("http.address: %w", err)
	}
	if !boardPage.MatchString(h.Page) {
		return fmt.Errorf("http.page: %q: write the address a person opens the board at: https://, a host in lower case, a port where there is one, and a path", h.Page)
	}
	if !authFrom.MatchString(h.Auth.From) {
		return fmt.Errorf("http.auth.from: %q: name the program that holds the token, or leave it out", h.Auth.From)
	}
	if !authHeader.MatchString(h.Auth.Header) || clientsOwn.MatchString(h.Auth.Header) {
		return fmt.Errorf("http.auth.header: %q: name the header the token goes in, such as Authorization", h.Auth.Header)
	}
	if !authPrefix.MatchString(h.Auth.Prefix) {
		return fmt.Errorf(`http.auth.prefix: %q: write one word and a blank, such as "Bearer ", or leave it out`, h.Auth.Prefix)
	}
	asks, changes := []string{http.MethodGet, http.MethodPost}, []string{http.MethodPost, http.MethodPut, http.MethodPatch}
	moved := slices.Clone(allMarks)
	if d.Read.Item != "" {
		moved = append(moved, itemMark)
	}
	if d.Read.ColumnID != "" {
		moved = append(moved, fromMark)
	}
	for _, c := range []struct {
		name  string
		call  Call
		takes []string
		marks []string
	}{{"http.who", h.Who.Call, asks, nil}, {"read", d.Read.Call, asks, []string{issueMark}}, {"move", d.Move, changes, moved}} {
		if err := c.call.checkRequest(c.name, c.takes, c.marks); err != nil {
			return err
		}
	}
	return nil
}

func (c Call) checkRequest(name string, takes, marks []string) error {
	method, path, err := c.method()
	switch {
	case c.Tool != "" || c.Arguments != nil:
		return fmt.Errorf("%s: tool and arguments are those of a server; over http name a method with its path, and a body", name)
	case err != nil:
		return fmt.Errorf("%s: %w", name, err)
	case !slices.Contains(takes, method):
		return fmt.Errorf("%s: name one of %s with its path", name, strings.ToLower(strings.Join(takes, ", ")))
	case method == http.MethodGet && c.Body != nil:
		return fmt.Errorf("%s: get has no body", name)
	}
	bare := path
	for _, mark := range slices.Concat(allMarks, marks) {
		bare = strings.ReplaceAll(bare, mark, "x")
	}
	if other := inBraces.FindString(bare); other != "" {
		return fmt.Errorf("%s: %s is no mark: those there are: %s", name, other, strings.Join(allMarks, ", "))
	}
	if !strings.HasPrefix(path, "/") {
		return fmt.Errorf("%s: %q: a path begins with /", name, path)
	}
	if !inPath.MatchString(bare) {
		return fmt.Errorf("%s: %q holds a character that no path holds: write it as %%XX", name, path)
	}
	if err := noWayUp(bare); err != nil {
		return fmt.Errorf("%s: %w", name, err)
	}
	if c.Body != nil {
		if err := plainArguments(c.Body, name+".body"); err != nil {
			return err
		}
	}
	return c.checkMarks(name, marks)
}

// checkMarks refuses a call that would not say which card or which column, and a mark with no meaning in it.
func (c Call) checkMarks(name string, marks []string) error {
	_, path, _ := c.method()
	has := func(mark string) bool {
		return strings.Contains(path, mark) || holds(c.Arguments, mark) || holds(c.Body, mark)
	}
	for _, mark := range allMarks {
		if has(mark) && !slices.Contains(marks, mark) {
			return fmt.Errorf("%s: %s has no meaning here", name, mark)
		}
	}
	card := issueMark
	if slices.Contains(marks, itemMark) {
		card = itemMark
	}
	if slices.Contains(marks, card) && !has(card) {
		return fmt.Errorf("%s: nothing holds %q, so it would not say which card", name, card)
	}
	if slices.Contains(marks, columnMark) && !has(columnMark) && !has(idMark) {
		return fmt.Errorf("%s: nothing holds %q or %q, so it would not say which column", name, columnMark, idMark)
	}
	return nil
}

// noWayUp refuses a path that a server would read as another one.
func noWayUp(path string) error {
	path, query, _ := strings.Cut(path, "?")
	plain, err := url.PathUnescape(path)
	if err == nil {
		_, err = url.QueryUnescape(query)
	}
	if err != nil {
		return fmt.Errorf("%q: a %% stands before two digits of 0-9 and A-F", path)
	}
	for _, part := range strings.Split(plain, "/") {
		if part == "." || part == ".." {
			return fmt.Errorf("%q: a path has no part that is . or ..", path)
		}
	}
	return nil
}

// checkIDs refuses a list that does not name each column once.
func (d DeclaredBoard) checkIDs() error {
	uses := strings.Contains(d.Move.Post+d.Move.Put+d.Move.Patch, idMark) || holds(d.Move.Arguments, idMark) || holds(d.Move.Body, idMark)
	if len(d.IDs) == 0 {
		if uses {
			return fmt.Errorf("ids: move holds %q: write the id of each column under ids", idMark)
		}
		return nil
	}
	if !uses {
		return fmt.Errorf("ids: nothing in move holds %q: put it where the id belongs, or leave ids out", idMark)
	}
	seen := map[string]string{}
	for _, column := range slices.Sorted(maps.Keys(d.IDs)) {
		id := d.IDs[column]
		switch {
		case !slices.Contains(d.Columns, column):
			return fmt.Errorf("ids: %q is not in columns", column)
		case strings.TrimSpace(id) == "":
			return fmt.Errorf("ids: %q has no id", column)
		case seen[id] != "":
			return fmt.Errorf("ids: %q and %q have one id", seen[id], column)
		}
		seen[id] = column
	}
	for _, column := range d.Columns {
		if d.IDs[column] == "" {
			return fmt.Errorf("ids: %q has no id", column)
		}
	}
	return nil
}

// WhoRequest asks whose the token is.
func (s Setup) WhoRequest() Request {
	// It holds no mark, and its path was checked.
	r, _ := s.request(s.HTTP.Who.Call, nil)
	return r
}

// WhoIn is the name in the answer to it: anybody's text, which is Shown before a person sees it.
func (s Setup) WhoIn(answer any) (string, error) { return s.who.In(answer) }

// ReadRequest reads the card of an issue.
func (s Setup) ReadRequest(issue string) (Request, error) {
	return s.request(s.Read.Call, []string{issueMark, issue})
}

// MoveRequest moves it from where Card read it to the column.
func (s Setup) MoveRequest(issue string, from Standing, column string) (Request, error) {
	values := []string{issueMark, issue, columnMark, column, idMark, s.IDs[column]}
	if s.item != nil {
		values = append(values, itemMark, from.Item)
	}
	if s.columnID != nil {
		values = append(values, fromMark, from.From)
	}
	return s.request(s.Move, values)
}

// request puts the values in place of their marks, once: escaped in the path and in the query, as text in the body.
func (s Setup) request(c Call, values []string) (Request, error) {
	method, path, err := c.method()
	if err != nil {
		return Request{}, err
	}
	as := func(escape func(string) string) *strings.Replacer {
		out := slices.Clone(values)
		for i := 1; i < len(out); i += 2 {
			out[i] = escape(out[i])
		}
		return strings.NewReplacer(out...)
	}
	path, query, asks := strings.Cut(path, "?")
	path = as(url.PathEscape).Replace(path)
	if err := noWayUp(path); err != nil {
		return Request{}, err
	}
	if asks {
		path += "?" + as(url.QueryEscape).Replace(query)
	}
	out := Request{Method: method, URL: s.HTTP.Address + path}
	if c.Body != nil {
		out.Body, err = json.Marshal(filled(c.Body, strings.NewReplacer(values...)))
	}
	return out, err
}
