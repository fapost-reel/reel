package external_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"math/rand/v2"
	"net/url"
	"slices"
	"strings"
	"testing"

	"github.com/fapost-reel/reel/domain/external"
	"github.com/fapost-reel/reel/domain/journal"
)

func declared() external.DeclaredBoard {
	d := external.DeclaredBoard{
		Server:  external.BoardServer{Command: []string{"tracker-mcp", "--login", "~/.config/tracker/board.json"}, Hosts: []string{"tracker.example.com"}, Reads: []string{"~/.config/tracker/board.json"}},
		Columns: []string{"Open", "In Progress", "In Review", "QA", "Done"},
		Policy:  "forward",
		Moves: external.BoardMoves{Started: "In Progress", Opened: "In Review", Merged: "Done",
			Stages: map[string]external.StageMoves{"qa": {Waiting: "QA"}}},
	}
	d.Read.Tool, d.Read.Arguments, d.Read.Column = "get_issue", map[string]any{"issueId": "{issue}"}, "customFields[name=State].value.name"
	d.Move.Tool, d.Move.Arguments = "update_issue", map[string]any{"issueId": "{issue}", "customFields": map[string]any{"State": "{column}"}}
	return d
}

func built(t *testing.T, change func(*external.DeclaredBoard)) external.Setup {
	t.Helper()
	d := declared()
	if change != nil {
		change(&d)
	}
	s, err := external.BuildBoard(d, []string{"qa"})
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestABoardThatCannotBeFollowedIsRefusedWithWhatToDo(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		change func(*external.DeclaredBoard)
		says   string
	}{
		"no columns":              {func(d *external.DeclaredBoard) { d.Columns = nil }, "columns"},
		"one column":              {func(d *external.DeclaredBoard) { d.Columns = []string{"Done"} }, "columns"},
		"a column twice":          {func(d *external.DeclaredBoard) { d.Columns = append(d.Columns, "Open") }, "twice"},
		"an empty column":         {func(d *external.DeclaredBoard) { d.Columns[1] = "" }, "columns"},
		"a column too long":       {func(d *external.DeclaredBoard) { d.Columns[0] = strings.Repeat("x", 101) }, "100"},
		"a move past the list":    {func(d *external.DeclaredBoard) { d.Moves.Opened = "Review" }, "Review"},
		"a stage's column":        {func(d *external.DeclaredBoard) { d.Moves.Stages["qa"] = external.StageMoves{Ended: "Tested"} }, "Tested"},
		"a stage with no column":  {func(d *external.DeclaredBoard) { d.Moves.Stages["qa"] = external.StageMoves{} }, "qa"},
		"a stage of no route":     {func(d *external.DeclaredBoard) { d.Moves.Stages["uat"] = external.StageMoves{Waiting: "QA"} }, "uat"},
		"no move at all":          {func(d *external.DeclaredBoard) { d.Moves = external.BoardMoves{} }, "moves"},
		"no policy":               {func(d *external.DeclaredBoard) { d.Policy = "" }, "policy"},
		"another policy":          {func(d *external.DeclaredBoard) { d.Policy = "back" }, "forward, ask or free"},
		"no command":              {func(d *external.DeclaredBoard) { d.Server.Command = nil }, "command"},
		"a script of the project": {func(d *external.DeclaredBoard) { d.Server.Command = []string{"./mcp.sh"} }, "command"},
		"a host with a port":      {func(d *external.DeclaredBoard) { d.Server.Hosts = []string{"tracker.example.com:443"} }, "hosts"},
		"a path with ..":          {func(d *external.DeclaredBoard) { d.Server.Reads = []string{"~/../x"} }, "reads"},
		"no reading tool":         {func(d *external.DeclaredBoard) { d.Read.Tool = "" }, "read"},
		"a tool with a *":         {func(d *external.DeclaredBoard) { d.Move.Tool = "update_*" }, "move"},
		"a reading of no issue":   {func(d *external.DeclaredBoard) { d.Read.Arguments = map[string]any{"id": "FP-1"} }, "{issue}"},
		"an issue without quotes": {func(d *external.DeclaredBoard) { d.Read.Arguments = map[string]any{"id": map[string]any{"issue": nil}} }, `"{issue}"`},
		"a move of no issue":      {func(d *external.DeclaredBoard) { d.Move.Arguments = map[string]any{"state": "{column}"} }, "{issue}"},
		"a move to no column":     {func(d *external.DeclaredBoard) { d.Move.Arguments = map[string]any{"id": "{issue}"} }, "{column}"},
		"a reading of a column":   {func(d *external.DeclaredBoard) { d.Read.Arguments["state"] = "{column}" }, "{column}"},
		"no place of the column":  {func(d *external.DeclaredBoard) { d.Read.Column = "" }, "column"},
		"a broken place":          {func(d *external.DeclaredBoard) { d.Read.Column = "fields[name" }, "column"},
		"a hidden order":          {func(d *external.DeclaredBoard) { d.Columns[0] = "Op\u202een" }, "character"},
		"a secret":                {func(d *external.DeclaredBoard) { d.Move.Arguments["token"] = "ghp_" + strings.Repeat("a1B2", 9) }, "secret"},
	} {
		d := declared()
		c.change(&d)
		if _, err := external.BuildBoard(d, []string{"qa"}); !errors.Is(err, external.ErrBoard) || !strings.Contains(err.Error(), c.says) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// A yes is kept as a digest: whatever a person was shown and that changes what is run, reached or moved asks again.
func TestTheDigestCoversAllAPersonWasShown(t *testing.T) {
	t.Parallel()
	allowed := built(t, nil)
	if again := built(t, nil); again.Digest != allowed.Digest || allowed.Digest == "" {
		t.Fatal("the same text has two digests")
	}
	for name, change := range map[string]func(*external.DeclaredBoard){
		"an argument of the command": func(d *external.DeclaredBoard) { d.Server.Command[1] = "--log" },
		"the login":                  func(d *external.DeclaredBoard) { d.Server.Reads = []string{"~/.config/tracker/other.json"} },
		"a host":                     func(d *external.DeclaredBoard) { d.Server.Hosts = []string{"example.org"} },
		"no host":                    func(d *external.DeclaredBoard) { d.Server.Hosts = nil },
		"the order of the columns":   func(d *external.DeclaredBoard) { d.Columns[0], d.Columns[1] = d.Columns[1], d.Columns[0] },
		"the policy":                 func(d *external.DeclaredBoard) { d.Policy = "free" },
		"a move":                     func(d *external.DeclaredBoard) { d.Moves.Started = "" },
		"a stage":                    func(d *external.DeclaredBoard) { d.Moves.Stages["qa"] = external.StageMoves{Ended: "QA"} },
		"the reading tool":           func(d *external.DeclaredBoard) { d.Read.Tool = "issue" },
		"an argument of the reading": func(d *external.DeclaredBoard) { d.Read.Arguments["full"] = true },
		"the place of the column":    func(d *external.DeclaredBoard) { d.Read.Column = "state" },
		"the moving tool":            func(d *external.DeclaredBoard) { d.Move.Tool = "delete_issue" },
		"an argument of the move":    func(d *external.DeclaredBoard) { d.Move.Arguments["notify"] = false },
		"a kind of an argument":      func(d *external.DeclaredBoard) { d.Move.Arguments["notify"] = "false" },
		"a word moved between lists": func(d *external.DeclaredBoard) {
			d.Server.Hosts, d.Server.Reads = nil, []string{"~/.config/tracker/board.json", "/tracker.example.com"}
		},
	} {
		if other := built(t, change); other.Digest == allowed.Digest {
			t.Errorf("%s does not change the digest", name)
		}
	}
}

// overHTTP is a board of YouTrack, read and moved by requests.
func overHTTP() external.DeclaredBoard {
	d := declared()
	d.Server = external.BoardServer{}
	d.HTTP = &external.BoardHTTP{Address: "https://team.youtrack.cloud", Auth: external.BoardAuth{Header: "Authorization", Prefix: "Bearer "},
		Who: external.Whose{Call: external.Call{Get: "/api/users/me?fields=login"}, Name: "login"}}
	d.Read = external.Reading{Call: external.Call{Get: "/api/issues/{issue}?fields=customFields(name,value(name))"}, Column: "customFields[name=State].value.name"}
	d.Move = external.Call{Post: "/api/issues/{issue}", Body: map[string]any{"customFields": []any{map[string]any{"name": "State", "value": map[string]any{"name": "{column}"}}}}}
	return d
}

// AC-02: a yes that was given before a board could be reached over HTTP still stands.
func TestADescriptionWithAServerKeepsItsDigest(t *testing.T) {
	t.Parallel()
	if got := built(t, nil).Digest; got != "5639e53317c82d1027713a6d620999a54782657bd7a88b4bddf32c491031681e" {
		t.Errorf("every yes that stands would be asked for again: %s", got)
	}
}

// AC-14: nor is one asked for again that was given before a tracker could move something else than the issue. What only
// looks like the new mark stays the text it was.
func TestADescriptionOverHTTPKeepsItsDigestAndItsText(t *testing.T) {
	t.Parallel()
	s, err := external.BuildBoard(overHTTP(), []string{"qa"})
	if err != nil || s.Digest != "934a79386bde30473fd36f6bbcf7f9b722905bda50cf137334c62407445a0716" {
		t.Errorf("every yes that stands would be asked for again: %s %v", s.Digest, err)
	}
	d := overHTTP()
	d.Move.Body["query"] = `mutation{move(id:"{issue}"){item}}`
	if s, err = external.BuildBoard(d, []string{"qa"}); err != nil {
		t.Fatal(err)
	}
	if got, err := s.MoveRequest("FP-1", external.Standing{Item: "I_1"}, "Done"); err != nil || !strings.Contains(string(got.Body), `mutation{move(id:\"FP-1\"){item}}`) {
		t.Errorf("%s %v", got.Body, err)
	}
	d.Move.Body["query"] = `mutation{move(id:"{issue}",at:"{from_id}"){id}}`
	if s, err = external.BuildBoard(d, []string{"qa"}); err != nil {
		t.Fatal(err)
	}
	if got, err := s.MoveRequest("FP-1", external.Standing{From: "43"}, "Done"); err != nil || !strings.Contains(string(got.Body), `at:\"{from_id}\"`) {
		t.Errorf("%s %v", got.Body, err)
	}
	// A key with a dot is found as it was, before anything inside.
	place, err := external.ParsePlace("fields[a.b=x].v")
	if err != nil {
		t.Fatal(err)
	}
	if got, err := place.In(map[string]any{"fields": []any{map[string]any{"a.b": "x", "v": "old"}}}); err != nil || got != "old" {
		t.Errorf("%q %v", got, err)
	}
}

// AC-01: a description that would send the token or a card elsewhere is refused, with what to do.
func TestARequestThatCannotBeTrustedIsRefusedWithWhatToDo(t *testing.T) {
	t.Parallel()
	if _, err := external.BuildBoard(overHTTP(), []string{"qa"}); err != nil {
		t.Fatal(err)
	}
	ids := map[string]string{"Open": "1", "In Progress": "2", "In Review": "3", "QA": "4", "Done": "5"}
	byID := func(d *external.DeclaredBoard) {
		d.IDs, d.Move.Body = maps.Clone(ids), map[string]any{"stateId": "{column_id}"}
	}
	for name, c := range map[string]struct {
		change func(*external.DeclaredBoard)
		says   string
	}{
		"a server too":                {func(d *external.DeclaredBoard) { d.Server.Command = []string{"tracker-mcp"} }, "server or http"},
		"neither":                     {func(d *external.DeclaredBoard) { d.HTTP = nil }, "server or http"},
		"http in the clear":           {func(d *external.DeclaredBoard) { d.HTTP.Address = "http://team.youtrack.cloud" }, "https://"},
		"a login in the address":      {func(d *external.DeclaredBoard) { d.HTTP.Address = "https://olena:x@team.youtrack.cloud" }, "address"},
		"a host without a dot":        {func(d *external.DeclaredBoard) { d.HTTP.Address = "https://localhost" }, "address"},
		"an address of numbers":       {func(d *external.DeclaredBoard) { d.HTTP.Address = "https://127.0.0.1" }, "address"},
		"capital letters":             {func(d *external.DeclaredBoard) { d.HTTP.Address = "https://Team.youtrack.cloud" }, "address"},
		"a second spelling, the port": {func(d *external.DeclaredBoard) { d.HTTP.Address += ":443" }, "address"},
		"a second spelling, a slash":  {func(d *external.DeclaredBoard) { d.HTTP.Address += "/" }, "address"},
		"no port":                     {func(d *external.DeclaredBoard) { d.HTTP.Address += ":70000" }, "address"},
		"a way up in the address":     {func(d *external.DeclaredBoard) { d.HTTP.Address += "/a/../b" }, "address"},
		"a question in the address":   {func(d *external.DeclaredBoard) { d.HTTP.Address += "/a?b=c" }, "address"},
		"no header":                   {func(d *external.DeclaredBoard) { d.HTTP.Auth.Header = "" }, "auth.header"},
		"a header of the client":      {func(d *external.DeclaredBoard) { d.HTTP.Auth.Header = "content-length" }, "auth.header"},
		"a cookie":                    {func(d *external.DeclaredBoard) { d.HTTP.Auth.Header = "Cookie" }, "auth.header"},
		"two headers":                 {func(d *external.DeclaredBoard) { d.HTTP.Auth.Header = "A: b\r\nX" }, "auth.header"},
		"a prefix without a blank":    {func(d *external.DeclaredBoard) { d.HTTP.Auth.Prefix = "Bearer" }, "auth.prefix"},
		"nobody is asked who":         {func(d *external.DeclaredBoard) { d.HTTP.Who = external.Whose{} }, "http.who"},
		"who with an issue":           {func(d *external.DeclaredBoard) { d.HTTP.Who.Get = "/api/{issue}" }, "{issue}"},
		"who with a change":           {func(d *external.DeclaredBoard) { d.HTTP.Who.Call = external.Call{Put: "/api/users/me"} }, "http.who"},
		"no place of the name":        {func(d *external.DeclaredBoard) { d.HTTP.Who.Name = "" }, "http.who.name"},
		"a reading that changes":      {func(d *external.DeclaredBoard) { d.Read.Call = external.Call{Patch: "/api/{issue}"} }, "read"},
		"two methods":                 {func(d *external.DeclaredBoard) { d.Read.Post = "/api/{issue}" }, "read"},
		"a move by get":               {func(d *external.DeclaredBoard) { d.Move = external.Call{Get: "/api/{issue}/{column}"} }, "move"},
		"get with a body":             {func(d *external.DeclaredBoard) { d.Read.Body = map[string]any{"a": "b"} }, "read"},
		"a tool":                      {func(d *external.DeclaredBoard) { d.Read.Tool = "get_issue" }, "tool"},
		"a method for a server":       {func(d *external.DeclaredBoard) { *d = declared(); d.Read.Get = "/x" }, "read"},
		"a body for a server":         {func(d *external.DeclaredBoard) { *d = declared(); d.Move.Body = map[string]any{"a": "b"} }, "move"},
		"another host by the path":    {func(d *external.DeclaredBoard) { d.Read.Get = ".evil.example/{issue}" }, "begins with /"},
		"a way up":                    {func(d *external.DeclaredBoard) { d.Read.Get = "/api/../{issue}" }, ".."},
		"a way up that is written so": {func(d *external.DeclaredBoard) { d.Read.Get = "/api/%2e%2E/{issue}" }, ".."},
		"a way up behind a slash":     {func(d *external.DeclaredBoard) { d.Read.Get = "/api/a%2F..%2Fb/{issue}" }, ".."},
		"a broken escape":             {func(d *external.DeclaredBoard) { d.Read.Get = "/api/%zz/{issue}" }, "%"},
		"a blank":                     {func(d *external.DeclaredBoard) { d.Read.Get = "/api/a b/{issue}" }, "read"},
		"a fragment":                  {func(d *external.DeclaredBoard) { d.Read.Get = "/api/{issue}#x" }, "read"},
		"a mark that is none":         {func(d *external.DeclaredBoard) { d.Read.Get = "/api/{project}/{issue}" }, "{project}"},
		"a reading of no issue":       {func(d *external.DeclaredBoard) { d.Read.Get = "/api/issues" }, "{issue}"},
		"a reading of a column":       {func(d *external.DeclaredBoard) { d.Read.Get = "/api/{issue}?c={column}" }, "{column}"},
		"a move of no issue":          {func(d *external.DeclaredBoard) { d.Move.Post = "/api/issues" }, "{issue}"},
		"a move to no column":         {func(d *external.DeclaredBoard) { d.Move.Body = nil }, "{column}"},
		"a column without quotes":     {func(d *external.DeclaredBoard) { d.Move.Body = map[string]any{"a": map[string]any{"column": nil}} }, `"{column}" in quotes`},
		"a column that is a way up": {func(d *external.DeclaredBoard) {
			d.Columns[0], d.Moves.Started, d.Move = "..", "..", external.Call{Post: "/api/{issue}/{column}"}
		}, ".."},
		"an id for no column":    {func(d *external.DeclaredBoard) { byID(d); d.IDs["Review"] = "6" }, "Review"},
		"a column without an id": {func(d *external.DeclaredBoard) { byID(d); delete(d.IDs, "QA") }, "QA"},
		"an id twice":            {func(d *external.DeclaredBoard) { byID(d); d.IDs["QA"] = "5" }, "ids"},
		"ids for nothing":        {func(d *external.DeclaredBoard) { d.IDs = maps.Clone(ids) }, "{column_id}"},
		"an id without ids":      {func(d *external.DeclaredBoard) { d.Move.Body = map[string]any{"s": "{column_id}"} }, "ids"},
		"a token of the tracker": {func(d *external.DeclaredBoard) {
			d.Move.Body["t"] = "pk_" + "12345678_" + strings.Repeat("A1B2C3D4", 4)
		}, "secret"},
		"an item that is not read":    {func(d *external.DeclaredBoard) { d.Move.Body["id"] = "{item}" }, "read.item"},
		"an item in a list, not read": {func(d *external.DeclaredBoard) { d.Move.Body["ids"] = []any{"{item}"} }, "read.item"},
		"an item in the path, unread": {func(d *external.DeclaredBoard) { d.Move.Post = "/api/items/{item}" }, "{item}"},
		"an item that is not moved":   {func(d *external.DeclaredBoard) { byItem(d); d.Move.Body = map[string]any{"to": "{column}"} }, `"{item}"`},
		"an item without quotes":      {func(d *external.DeclaredBoard) { byItem(d); d.Move.Body["id"] = map[string]any{"item": nil} }, `"{item}" in quotes`},
		"a reading of an item":        {func(d *external.DeclaredBoard) { byItem(d); d.Read.Get += "&i={item}" }, "{item}"},
		"a broken place of an item":   {func(d *external.DeclaredBoard) { byItem(d); d.Read.Item = "items[id" }, "read.item"},
		"a column for no value alone": {func(d *external.DeclaredBoard) { d.Read.None = "Open" }, "read.none"},
		"no value in no column":       {func(d *external.DeclaredBoard) { byItem(d); d.Read.None = "Backlog" }, "Backlog"},
		"an item for a server":        {func(d *external.DeclaredBoard) { *d = declared(); d.Read.Item = "id" }, "read.item"},
		"no value for a server":       {func(d *external.DeclaredBoard) { *d = declared(); d.Read.None = "Open" }, "read.none"},
		"a program that is a path":    {func(d *external.DeclaredBoard) { d.HTTP.Auth.From = "../gh" }, "auth.from"},
		"a page in the clear":         {func(d *external.DeclaredBoard) { d.HTTP.Page = "http://github.com/orgs/acme/projects/3" }, "http.page"},
		"a page that is a script":     {func(d *external.DeclaredBoard) { d.HTTP.Page = "javascript:alert(1)" }, "http.page"},
		"a page behind a login":       {func(d *external.DeclaredBoard) { d.HTTP.Page = "https://github.com@evil.example/orgs" }, "http.page"},
		"a column's id for a server":  {func(d *external.DeclaredBoard) { *d = declared(); d.Read.ColumnID = "nodes[n=1].id" }, "read.column_id"},
		"a column's id without ids":   {func(d *external.DeclaredBoard) { d.Read.ColumnID = "nodes[n=1].id" }, "ids"},
		"a column's id of no choice":  {func(d *external.DeclaredBoard) { byList(d); d.Read.ColumnID = "nodes.id" }, "[key=value]"},
		"a broken place of its id":    {func(d *external.DeclaredBoard) { byList(d); d.Read.ColumnID = "nodes[n" }, "read.column_id"},
		"a column left, not read":     {func(d *external.DeclaredBoard) { d.Move.Body["from"] = "{from_id}" }, "read.column_id"},
		"a column left, in the path":  {func(d *external.DeclaredBoard) { d.Move.Post += "/{from_id}" }, "{from_id}"},
		"a column left in a reading":  {func(d *external.DeclaredBoard) { byList(d); d.Read.Get += "&f={from_id}" }, "{from_id}"},
		"one left without quotes":     {func(d *external.DeclaredBoard) { byList(d); d.Move.Body["from"] = map[string]any{"from_id": nil} }, `"{from_id}" in quotes`},
		"a page at port 0":            {func(d *external.DeclaredBoard) { d.HTTP.Page = "https://gitlab.example.com:0/acme" }, "http.page"},
		"a page with a hidden order":  {func(d *external.DeclaredBoard) { d.HTTP.Page = "https://github.com/\u202eacme" }, "http.page"},
	} {
		d := overHTTP()
		c.change(&d)
		if _, err := external.BuildBoard(d, []string{"qa"}); !errors.Is(err, external.ErrBoard) || !strings.Contains(fmt.Sprint(err), c.says) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// Everything the person was shown of the requests is under the yes.
func TestTheDigestCoversTheRequests(t *testing.T) {
	t.Parallel()
	build := func(change func(*external.DeclaredBoard)) string {
		d := overHTTP()
		d.IDs = map[string]string{"Open": "1", "In Progress": "2", "In Review": "3", "QA": "4", "Done": "5"}
		d.Move.Body["id"] = "{column_id}"
		if change != nil {
			change(&d)
		}
		s, err := external.BuildBoard(d, []string{"qa"})
		if err != nil {
			t.Fatal(err)
		}
		return s.Digest
	}
	allowed := build(nil)
	for name, change := range map[string]func(*external.DeclaredBoard){
		"the address": func(d *external.DeclaredBoard) { d.HTTP.Address = "https://other.youtrack.cloud" },
		"the header":  func(d *external.DeclaredBoard) { d.HTTP.Auth.Header = "X-Token" },
		"the prefix":  func(d *external.DeclaredBoard) { d.HTTP.Auth.Prefix = "" },
		"who":         func(d *external.DeclaredBoard) { d.HTTP.Who.Get = "/api/me" },
		"the name":    func(d *external.DeclaredBoard) { d.HTTP.Who.Name = "name" },
		"the reading": func(d *external.DeclaredBoard) { d.Read.Get = "/api/issues/{issue}" },
		"the method":  func(d *external.DeclaredBoard) { d.Move.Put, d.Move.Post = d.Move.Post, "" },
		"the body":    func(d *external.DeclaredBoard) { d.Move.Body["more"] = 1 },
		"an id":       func(d *external.DeclaredBoard) { d.IDs["QA"] = "6" },
		"the page":    func(d *external.DeclaredBoard) { d.HTTP.Page = "https://team.youtrack.cloud/projects/FP" },
		"the program": func(d *external.DeclaredBoard) { d.HTTP.Auth.From = "gh" },
		"the item":    func(d *external.DeclaredBoard) { byItem(d) },
		"no value":    func(d *external.DeclaredBoard) { byItem(d); d.Read.None = "Open" },
		"the id read": func(d *external.DeclaredBoard) { d.Read.ColumnID = "nodes[n=1].id" },
	} {
		if build(change) == allowed {
			t.Errorf("%s does not change the digest", name)
		}
	}
}

// byItem is a board that moves its own item and not the issue, as GitHub Projects does.
func byItem(d *external.DeclaredBoard) {
	d.Read.Item = "nodes[project.id=P_1].id"
	d.Read.Column = "nodes[project.id=P_1].fields.nodes[field.id=F_1].name"
	d.Move.Body["itemId"], d.Move.Post = "{item}", "/api/move"
}

// AC-10, AC-11: a card without a value stands where the section says. One that is not on the board, or an answer that
// says less than it should, stands nowhere.
func TestACardWithoutAValueIsToldFromNoCard(t *testing.T) {
	t.Parallel()
	d := overHTTP()
	byItem(&d)
	d.Read.None = "Open"
	s, err := external.BuildBoard(d, []string{"qa"})
	if err != nil {
		t.Fatal(err)
	}
	d.Read.None = ""
	strict, err := external.BuildBoard(d, []string{"qa"})
	if err != nil {
		t.Fatal(err)
	}
	on := func(fields string) string {
		return `{"nodes":[{"id":"I_0","project":{"id":"P_0"},"fields":{"nodes":[{"name":"Done","field":{"id":"F_1"}}]}},{"id":"I_1","project":{"id":"P_1"},"fields":` + fields + `}]}`
	}
	for name, c := range map[string]struct{ answer, item, column, says string }{
		"in a column":              {on(`{"nodes":[{},{"name":"Low","field":{"id":"F_2"}},{"name":"QA","field":{"id":"F_1"}}]}`), "I_1", "QA", ""},
		"no value":                 {on(`{"nodes":[{},{"name":"Low","field":{"id":"F_2"}}]}`), "I_1", "Open", ""},
		"a value that is null":     {on(`{"nodes":[{"name":null,"field":{"id":"F_1"}}]}`), "I_1", "Open", ""},
		"a value that is empty":    {on(`{"nodes":[{"name":"","field":{"id":"F_1"}}]}`), "", "", "no text"},
		"a value without its name": {on(`{"nodes":[{"field":{"id":"F_1"}}]}`), "", "", "nothing at"},
		"no list of values":        {on(`{"nodes":null}`), "", "", "nothing at"},
		"no values":                {on(`null`), "", "", "nothing at"},
		"on another board alone":   {`{"nodes":[{"id":"I_0","project":{"id":"P_0"},"fields":{"nodes":[]}}]}`, "", "", "no card"},
		"on no board":              {`{"nodes":[]}`, "", "", "no card"},
		"no list of boards":        {`{"nodes":null}`, "", "", "nothing at"},
		"a card without an id":     {`{"nodes":[{"id":null,"project":{"id":"P_1"},"fields":{"nodes":[]}}]}`, "", "", "no card"},
		"a title for its id":       {`{"nodes":[{"id":"Pay <b>now</b>","project":{"id":"P_1"},"fields":{"nodes":[]}}]}`, "", "", "no id"},
		"nothing":                  {`null`, "", "", "nothing at"},
	} {
		var answer any
		if err := json.Unmarshal([]byte(c.answer), &answer); err != nil {
			t.Fatal(err)
		}
		at, err := s.Card(answer)
		if at != (external.Standing{Item: c.item, Column: c.column}) || (err == nil) != (c.says == "") || err != nil && !strings.Contains(err.Error(), c.says) {
			t.Errorf("%s: %+v %v", name, at, err)
		}
		if _, err := strict.Card(answer); c.column == "Open" && err == nil {
			t.Errorf("%s: read as a column that the section does not name", name)
		}
	}
	got, err := s.MoveRequest("7", external.Standing{Item: `I_1"},{"x":"`}, "QA")
	var body map[string]any
	if err != nil || json.Unmarshal(got.Body, &body) != nil || body["itemId"] != `I_1"},{"x":"` || len(body) != 2 {
		t.Errorf("%s %v", got.Body, err)
	}
}

// byList is a board that says of each of its columns whether the card is in it, as one of GitLab does.
func byList(d *external.DeclaredBoard) {
	d.HTTP.Page = "https://gitlab.example.com:8443/acme/web/-/boards/12"
	d.IDs = map[string]string{"Open": "41", "In Progress": "43", "In Review": "44", "QA": "gid://gitlab/List/45", "Done": "42"}
	d.Read.Column, d.Read.ColumnID = "lists.nodes[issuesCount=1].title", "lists.nodes[issuesCount=1].id"
	d.Move = external.Call{Post: "/api/graphql", Body: map[string]any{"iid": "{issue}", "from": "{from_id}", "to": "{column_id}"}}
}

func listed(t *testing.T) external.Setup {
	t.Helper()
	d := overHTTP()
	byList(&d)
	s, err := external.BuildBoard(d, []string{"qa"})
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// lists are the columns of that board in an answer, each as "id title count".
func lists(t *testing.T, columns ...string) any {
	t.Helper()
	nodes := []any{}
	for _, column := range columns {
		parts := strings.Split(column, " ")
		node := map[string]any{"id": "gid://gitlab/List/" + parts[0], "title": parts[1]}
		if err := json.Unmarshal([]byte(`{"issuesCount":`+parts[2]+`}`), &node); err != nil {
			t.Fatal(err)
		}
		nodes = append(nodes, node)
	}
	return map[string]any{"lists": map[string]any{"nodes": nodes}}
}

// AC-10: neither a new name nor another language makes a column another one, and a new column of an old name is not it.
func TestAColumnIsKnownByItsIdWhateverItIsCalled(t *testing.T) {
	t.Parallel()
	s := listed(t)
	for name, c := range map[string]struct {
		answer             any
		from, column, says string
	}{
		"as it was":               {lists(t, "41 Open 0", "43 Doing 1", "44 Review 0", "45 QA 0", "42 Closed 0"), "43", "In Progress", ""},
		"in another language":     {lists(t, "41 Відкриті 1", "43 Doing 0", "44 Review 0", "45 QA 0", "42 Closed 0"), "41", "Open", ""},
		"by its whole id":         {lists(t, "41 Open 0", "43 Doing 0", "44 Review 0", "45 Tests 1", "42 Closed 0"), "45", "QA", ""},
		"one the section has not": {lists(t, "41 Open 0", "43 Doing 0", "44 Review 0", "45 QA 0", "46 Frozen 1", "42 Closed 0"), "46", "Frozen", ""},
		"another of an old name":  {lists(t, "41 Open 0", "43 Doing 0", "44 Review 0", "45 Tests 0", "46 QA 1", "42 Closed 0"), "", "", "another column called QA"},
	} {
		at, err := s.Card(c.answer)
		if at != (external.Standing{From: c.from, Column: c.column}) || (err == nil) != (c.says == "") || err != nil && !strings.Contains(err.Error(), c.says) {
			t.Errorf("%s: %+v %v", name, at, err)
		}
	}
	got, err := s.MoveRequest("7", external.Standing{From: "46", Column: "Frozen"}, "QA")
	if err != nil || string(got.Body) != `{"from":"46","iid":"7","to":"gid://gitlab/List/45"}` {
		t.Errorf("%s %v", got.Body, err)
	}
	bad := lists(t, "41 Open 0", "43 Doing 0", "44 Review 0", "45 QA 0", "42 Closed 0", "46 x 1").(map[string]any)
	bad["lists"].(map[string]any)["nodes"].([]any)[5].(map[string]any)["id"] = "Pay <b>now</b>"
	if at, err := s.Card(bad); err == nil || strings.Contains(err.Error(), "Pay") {
		t.Errorf("a title for its id: %+v %v", at, err)
	}
}

// AC-11, AC-12
func TestACardInSeveralColumnsIsNotRead(t *testing.T) {
	t.Parallel()
	s := listed(t)
	var unclear external.Unclear
	if at, err := s.Card(lists(t, "41 Open 0", "43 Doing 1", "44 Review 1", "45 QA 0", "42 Closed 0")); !errors.As(err, &unclear) || unclear.Board || !strings.Contains(err.Error(), "several columns") || at != (external.Standing{}) {
		t.Errorf("%+v %v", at, err)
	}
	if at, err := s.Card(lists(t, "41 Open 0", "43 Doing 0", "44 Review 0", "45 QA 0", "42 Closed 0")); err == nil || errors.As(err, &unclear) || !strings.Contains(err.Error(), "no card on this board") || at != (external.Standing{}) {
		t.Errorf("%+v %v", at, err)
	}
	// Where no id is read, the first is taken, as it was.
	d := overHTTP()
	d.Read.Column = "nodes[id=1].title"
	first, err := external.BuildBoard(d, []string{"qa"})
	if err != nil {
		t.Fatal(err)
	}
	if at, err := first.Card(map[string]any{"nodes": []any{map[string]any{"id": "1", "title": "QA"}, map[string]any{"id": "1", "title": "Done"}}}); err != nil || at.Column != "QA" {
		t.Errorf("%+v %v", at, err)
	}
}

// AC-13: the card may stand in one that is there, and be led to the one that is not.
func TestABoardWithoutAColumnOfTheSectionIsNotRead(t *testing.T) {
	t.Parallel()
	s := listed(t)
	var unclear external.Unclear
	for name, answer := range map[string]any{
		"where it is led": lists(t, "41 Open 0", "43 Doing 1", "45 QA 0", "42 Closed 0"),
		"replaced":        lists(t, "41 Open 0", "43 Doing 0", "47 In_Review 1", "45 QA 0", "42 Closed 0"),
	} {
		if at, err := s.Card(answer); !errors.As(err, &unclear) || !unclear.Board || !strings.Contains(err.Error(), "no column In Review under the id") || at != (external.Standing{}) {
			t.Errorf("%s: %+v %v", name, at, err)
		}
	}
	for name, answer := range map[string]any{
		"no lists": map[string]any{"lists": map[string]any{"nodes": nil}}, "no board": map[string]any{"lists": nil}, "nothing": nil,
		"a list without an id": map[string]any{"lists": map[string]any{"nodes": []any{map[string]any{"title": "Open", "issuesCount": 1.0}}}},
	} {
		if at, err := s.Card(answer); err == nil || errors.As(err, &unclear) || at != (external.Standing{}) {
			t.Errorf("%s: an answer that is not whole says that a column is gone: %+v %v", name, at, err)
		}
	}
}

// AC-18: what was not counted is no zero, in whichever column.
func TestAListThatWasNotCountedLeavesTheCardUnread(t *testing.T) {
	t.Parallel()
	s := listed(t)
	var unclear external.Unclear
	for _, answer := range []any{
		lists(t, "41 Open 0", "43 Doing 1", "44 Review null", "45 QA 0", "42 Closed 0"),
		lists(t, "41 Open 0", "43 Doing 0", "44 Review null", "45 QA 0", "42 Closed 0"),
	} {
		if at, err := s.Card(answer); err == nil || errors.As(err, &unclear) || strings.Contains(err.Error(), "no card") || at != (external.Standing{}) {
			t.Errorf("%+v %v", at, err)
		}
	}
}

// What is put in stays what it is: no issue and no column leads the request elsewhere.
func TestARequestHoldsTheIssueAndTheColumnAsText(t *testing.T) {
	t.Parallel()
	d := overHTTP()
	d.Columns[1], d.Moves.Started = `Do/ing & "more"?#%2e`, `Do/ing & "more"?#%2e`
	d.IDs = map[string]string{"Open": "1", d.Columns[1]: "a/b", "In Review": "3", "QA": "4", "Done": "5"}
	d.Move = external.Call{Put: "/api/issues/{issue}/to/{column}?id={column_id}&to={column}", Body: map[string]any{"to": "{column}", "n": 1}}
	s, err := external.BuildBoard(d, []string{"qa"})
	if err != nil {
		t.Fatal(err)
	}
	got, err := s.MoveRequest("FP/1", external.Standing{}, d.Columns[1])
	if err != nil {
		t.Fatal(err)
	}
	at, err := url.Parse(got.URL)
	if err != nil {
		t.Fatal(err)
	}
	if q := at.Query(); got.Method != "PUT" || at.Host != "team.youtrack.cloud" || at.EscapedPath() != "/api/issues/FP%2F1/to/Do%2Fing%20&%20%22more%22%3F%23%252e" ||
		at.Fragment != "" || len(q) != 2 || q.Get("to") != d.Columns[1] || q.Get("id") != "a/b" {
		t.Errorf("%s", got.URL)
	}
	var body map[string]any
	if err := json.Unmarshal(got.Body, &body); err != nil || body["to"] != d.Columns[1] || body["n"] != 1.0 {
		t.Errorf("%s %v", got.Body, err)
	}
	if got, err := s.ReadRequest("FP-1"); err != nil || got.Method != "GET" || got.URL != "https://team.youtrack.cloud/api/issues/FP-1?fields=customFields(name,value(name))" || got.Body != nil {
		t.Errorf("%+v %v", got, err)
	}
	if got := s.WhoRequest(); got.Method != "GET" || got.URL != "https://team.youtrack.cloud/api/users/me?fields=login" {
		t.Errorf("%+v", got)
	}
	// An issue is a word of the task's folder: one that is a way up makes no request.
	if got, err := s.ReadRequest(".."); err == nil {
		t.Errorf("%+v", got)
	}
}

// The ids serve a server of the tracker's as well.
func TestAServerIsGivenTheIdOfAColumn(t *testing.T) {
	t.Parallel()
	s := built(t, func(d *external.DeclaredBoard) {
		d.IDs = map[string]string{"Open": "1", "In Progress": "2", "In Review": "3", "QA": "4", "Done": "5"}
		d.Move.Arguments = map[string]any{"id": "{issue}", "state": "{column_id}"}
	})
	if got := s.MoveArguments("FP-1", "QA"); got["state"] != "4" || got["id"] != "FP-1" {
		t.Errorf("%v", got)
	}
}

// The name of the token's owner is anybody's text.
func TestTheNameOfTheTokensOwnerIsCleaned(t *testing.T) {
	t.Parallel()
	s, err := external.BuildBoard(overHTTP(), []string{"qa"})
	if err != nil {
		t.Fatal(err)
	}
	name, err := s.WhoIn(map[string]any{"login": "ole\u202ena " + strings.Repeat("x", 200)})
	if name = external.Shown(name); err != nil || strings.ContainsRune(name, '\u202e') || len([]rune(name)) != 100 {
		t.Errorf("%q %v", name, err)
	}
	if _, err := s.WhoIn(map[string]any{"error": "no"}); err == nil {
		t.Error("an answer without a name names somebody")
	}
}

func TestTheCallsHoldTheIssueAndTheColumnAsText(t *testing.T) {
	t.Parallel()
	s := built(t, func(d *external.DeclaredBoard) {
		d.Move.Arguments = map[string]any{"query": "issue {issue} state {column}", "list": []any{"{issue}", 1, true}, "{issue}": "kept"}
	})
	issue := `FP-1","x":"{column}`
	content, err := json.Marshal(s.MoveArguments(issue, "In Review"))
	if err != nil {
		t.Fatal(err)
	}
	var back map[string]any
	if err := json.Unmarshal(content, &back); err != nil {
		t.Fatal(err)
	}
	// What was put in is not looked at again, and no key is changed.
	if len(back) != 3 || back["query"] != "issue "+issue+" state In Review" || back["list"].([]any)[0] != issue || back["{issue}"] != "kept" {
		t.Errorf("%s", content)
	}
	if s.Move.Arguments["query"] != "issue {issue} state {column}" {
		t.Error("the setup was changed")
	}
}

func TestTheColumnIsFoundWhereTheProjectSays(t *testing.T) {
	t.Parallel()
	answer := `{"id":"FP-1","customFields":[{"name":"Priority","value":{"name":"High"}},{"name":"State","value":{"name":"In Review"}},{"name":"Fix 1.2","value":7}],"state":"Open"}`
	for place, want := range map[string]string{
		"state":                                "Open",
		"customFields[name=State].value.name":  "In Review",
		"customFields[name=Fix 1.2].value":     "!text",
		"customFields[name=Nobody].value.name": "!customFields[name=Nobody]",
		"customFields[name=State].value":       "!text",
		"customFields.name":                    "!name",
		"fields.state":                         "!fields",
		"state[name=x]":                        "!state",
	} {
		p, err := external.ParsePlace(place)
		if err != nil {
			t.Errorf("%s: %v", place, err)
			continue
		}
		var v any
		if err := json.Unmarshal([]byte(answer), &v); err != nil {
			t.Fatal(err)
		}
		got, err := p.In(v)
		if fault, bad := strings.CutPrefix(want, "!"); bad && (err == nil || !strings.Contains(err.Error(), fault)) || !bad && (err != nil || got != want) {
			t.Errorf("%s: %q, %v", place, got, err)
		}
		if err != nil && (strings.Contains(err.Error(), "In Review") || strings.Contains(err.Error(), "High")) {
			t.Errorf("%s: the error quotes the answer: %v", place, err)
		}
	}
	for _, place := range []string{"", ".", "a.", ".a", "a..b", "a[", "a[b]", "a[=b]", "a[b=c", "a]b", "a[b=c]d"} {
		if _, err := external.ParsePlace(place); err == nil {
			t.Errorf("%q is taken", place)
		}
	}
	if p, err := external.ParsePlace("[n=2].state"); err != nil {
		t.Error(err)
	} else if got, err := p.In([]any{map[string]any{"n": 12.0}, map[string]any{"n": 2.0, "state": "QA"}}); err != nil || got != "QA" {
		t.Errorf("a number: %q, %v", got, err)
	}
	if p, err := external.ParsePlace("[id=2].state"); err != nil {
		t.Error(err)
	} else if got, err := p.In([]any{map[string]any{"id": "1"}, map[string]any{"id": "2", "state": "QA"}}); err != nil || got != "QA" {
		t.Errorf("a list at the top: %q, %v", got, err)
	}
}

// told is a card's story: each entry is written as the engine would, and numbered from 100 on.
type told struct {
	t      *testing.T
	setup  external.Setup
	events []journal.Event
}

func (s *told) say(kind string, r external.CardRecord) int64 {
	s.t.Helper()
	reason, err := r.Reason()
	if err != nil {
		s.t.Fatal(err)
	}
	seq := int64(100 + len(s.events))
	s.events = append(s.events, journal.Event{Seq: seq, Type: kind, Reason: reason})
	return seq
}

func (s *told) card() external.Card {
	s.t.Helper()
	c, err := external.CardOf(s.events, 0)
	if err != nil {
		s.t.Fatal(err)
	}
	return c
}

// read has the card be read in a column and writes what is decided, as often as it takes, with every move
// landing. It gives the moves, the questions and where the card is then.
func (s *told) read(column string, want external.Want) (moves, asks []string, at string) {
	s.t.Helper()
	at = column
	for range 6 {
		d := external.Decide(s.setup, s.card(), at, want)
		if d.Event != "" {
			s.say(d.Event, d.Record)
		}
		if d.Event == external.CardAsks {
			asks = append(asks, d.Record.Why)
		}
		if d.Event == external.CardMoving {
			moves = append(moves, d.Record.To)
			at = d.Record.To
			continue
		}
		if d.Event == "" || !d.Again {
			return moves, asks, at
		}
	}
	s.t.Fatal("the card does not come to rest")
	return nil, nil, ""
}

func (s *told) expect(what, column string, want external.Want, moves, asks string) {
	s.t.Helper()
	m, a, _ := s.read(column, want)
	if strings.Join(m, ",") != moves || strings.Join(a, ",") != asks {
		s.t.Errorf("%s: moved to %q and asked %q, not %q and %q", what, m, a, moves, asks)
	}
}

func (s *told) answer(leave bool) {
	s.t.Helper()
	ask := s.card().Ask
	if ask == nil {
		s.t.Fatal("nothing is asked")
	}
	s.say(external.CardAnswered, ask.Answer(leave))
}

func want(column string, event int64) external.Want {
	return external.Want{Column: column, Event: event}
}

func story(t *testing.T, policy string) *told {
	return &told{t: t, setup: built(t, func(d *external.DeclaredBoard) { d.Policy = external.Policy(policy) })}
}

var policies = []string{"forward", "ask", "free"}

func TestEveryPolicyMovesForwardByItself(t *testing.T) {
	t.Parallel()
	for _, policy := range policies {
		s := story(t, policy)
		s.expect(policy+": the first reading", "Open", want("In Progress", 1), "In Progress", "")
		if c := s.card(); c.Column != "In Progress" || !c.ByReel || c.Moving != nil {
			t.Errorf("%s: %+v", policy, c)
		}
		s.expect(policy+": again", "In Progress", want("In Progress", 1), "", "")
		s.expect(policy+": the next event", "In Progress", want("In Review", 2), "In Review", "")
		s.expect(policy+": the first reading further on", "Done", want("Done", 3), "", "")
	}
}

// A card somebody took back is theirs, whatever the policy and however often it is read.
func TestACardSomebodyTookBackIsAskedAboutUnderEveryPolicy(t *testing.T) {
	t.Parallel()
	for _, policy := range policies {
		s := story(t, policy)
		s.read("Open", want("In Review", 1))
		s.expect(policy, "Open", want("In Review", 1), "", "back")
		s.expect(policy+": the same reading", "Open", want("In Review", 1), "", "")
		// Another column meanwhile is another question, and a new event changes where it would go.
		s.expect(policy+": elsewhere", "In Progress", want("In Review", 1), "", "back")
		s.expect(policy+": a new event", "In Progress", want("Done", 2), "", "back")
		if c := s.card(); c.Ask.To != "Done" || c.Ask.Column != "In Progress" {
			t.Errorf("%s: %+v", policy, c.Ask)
		}
	}
}

func TestLeaveHoldsUntilANewEvent(t *testing.T) {
	t.Parallel()
	for _, policy := range policies {
		s := story(t, policy)
		s.read("Open", want("In Review", 5))
		s.read("Open", want("In Review", 5))
		s.answer(true)
		s.expect(policy+": left", "Open", want("In Review", 5), "", "")
		// Another task gave way, and an older event of the same column leads again.
		s.expect(policy+": an older event", "Open", want("In Review", 3), "", "")
		s.expect(policy+": a new event", "Open", want("Done", 9), "Done", "")
	}
}

func TestMoveIsCarriedOutOnceAndOnlyFromWhereItWasSeen(t *testing.T) {
	t.Parallel()
	for _, policy := range policies {
		s := story(t, policy)
		s.read("Open", want("In Review", 5))
		s.read("Open", want("In Review", 5))
		s.answer(false)
		s.expect(policy, "Open", want("In Review", 5), "In Review", "")
		s.expect(policy+": taken back again", "Open", want("In Review", 5), "", "back")
		s.answer(false)
		// Somebody was quicker: what was pressed is dropped, and does not wait for the card to come back.
		s.expect(policy+": it is there already", "In Review", want("In Review", 5), "", "")
		s.expect(policy+": and is taken back", "Open", want("In Review", 5), "", "back")
		s.answer(false)
		s.expect(policy+": it is elsewhere", "In Progress", want("In Review", 5), "", "back")
		s.expect(policy+": where it was", "Open", want("In Review", 5), "", "back")
	}
}

func TestOnlyWhatReelPutThereGoesBack(t *testing.T) {
	t.Parallel()
	for policy, c := range map[string]struct{ moves, asks string }{"forward": {}, "ask": {asks: "behind"}, "free": {moves: "In Progress"}} {
		s := story(t, policy)
		s.read("Open", want("In Review", 1))
		s.expect(policy+": put by Reel", "In Review", want("In Progress", 2), c.moves, c.asks)

		s = story(t, policy)
		s.read("Open", want("In Progress", 1))
		s.expect(policy+": put further by somebody", "QA", want("In Progress", 2), "", "")
		s.expect(policy+": still", "QA", want("In Review", 3), "", "")
		s.expect(policy+": an event further still", "QA", want("Done", 4), "Done", "")

		s = story(t, policy)
		s.expect(policy+": found there at first", "QA", want("In Progress", 1), "", "")
	}
}

// A card that is let be where it is says where the event led, and why it stays: once for an event.
func TestACardThatIsLetBeSaysWhereItWasExpected(t *testing.T) {
	t.Parallel()
	is := func(s *told, what, instead string, reel, left bool) {
		t.Helper()
		if c := s.card(); c.Instead != instead || c.ByReel != reel || c.Left != left || c.Ask != nil {
			t.Errorf("%s: %+v", what, c)
		}
	}
	s := story(t, "forward")
	s.read("Open", want("In Review", 1))
	is(s, "where it was led", "", true, false)
	s.expect("an event leads back", "In Review", want("In Progress", 2), "", "")
	is(s, "led back", "In Progress", true, false)
	wrote := len(s.events)
	s.expect("again", "In Review", want("In Progress", 2), "", "")
	if len(s.events) != wrote {
		t.Error("written again")
	}
	s.expect("on", "In Review", want("Done", 3), "Done", "")
	is(s, "led on", "", true, false)

	s = story(t, "free")
	s.expect("further at first", "QA", want("In Progress", 1), "", "")
	is(s, "further at first", "In Progress", false, false)
	s.expect("and an event after", "QA", want("In Review", 2), "", "")
	is(s, "an event after", "In Review", false, false)

	s = story(t, "forward")
	s.read("Open", want("In Review", 5))
	s.read("Open", want("In Review", 5))
	s.answer(true)
	is(s, "left by the person", "In Review", false, true)
}

// Under free a newer event led the card back; an older one of another column has not acted yet.
func TestAnOlderEventOfAnotherColumnStillActs(t *testing.T) {
	t.Parallel()
	s := story(t, "free")
	s.read("Open", want("In Review", 10))
	s.expect("a second task began", "In Review", want("In Progress", 22), "In Progress", "")
	s.expect("it was given up", "In Progress", want("Done", 20), "Done", "")
}

// A person moved the card themselves to where an event would lead, or past it: that event has nothing left
// to do, also after they take it back.
func TestAnEventThatAPersonDidIsDone(t *testing.T) {
	t.Parallel()
	for _, policy := range policies {
		for _, column := range []string{"In Review", "QA"} {
			s := story(t, policy)
			s.read("Open", want("In Progress", 1))
			s.expect(policy, column, want("In Review", 2), "", "")
			s.expect(policy+": taken back", "In Progress", want("In Review", 2), "", "back")
		}
	}
}

func TestAMoveThatWasCutOffIsAskedAbout(t *testing.T) {
	t.Parallel()
	for _, policy := range policies {
		begin := func() *told {
			s := story(t, policy)
			s.read("Open", want("In Progress", 1))
			d := external.Decide(s.setup, s.card(), "In Progress", want("In Review", 2))
			if d.Event != external.CardMoving {
				t.Fatalf("%s: %+v", policy, d)
			}
			s.say(d.Event, d.Record)
			return s
		}
		s := begin()
		s.expect(policy+": it may have been taken back", "In Progress", want("In Review", 2), "", "lost")
		s.expect(policy+": once", "In Progress", want("In Review", 2), "", "")
		s = begin()
		s.expect(policy+": it arrived", "In Review", want("In Review", 2), "", "")
		if c := s.card(); !c.ByReel || c.Column != "In Review" {
			t.Errorf("%s: %+v", policy, c)
		}
		// It arrived, and meanwhile another event came.
		s = begin()
		s.expect(policy+": it arrived late", "In Review", want("Done", 3), "Done", "")
		s = begin()
		s.expect(policy+": somebody took it further back", "Open", want("In Review", 2), "", "lost")
		s = begin()
		s.expect(policy+": somebody took it on", "QA", want("In Review", 2), "", "")
		if c := s.card(); c.ByReel || c.Moving != nil {
			t.Errorf("%s: %+v", policy, c)
		}
	}
}

func TestAMoveThatDidNothingIsNotRepeated(t *testing.T) {
	t.Parallel()
	for _, policy := range policies {
		s := story(t, policy)
		d := external.Decide(s.setup, external.Card{Column: "Open"}, "Open", want("In Review", 2))
		s.say(external.CardFound, external.CardRecord{Column: "Open"})
		s.say(d.Event, d.Record)
		s.say(external.CardFailed, s.card().Moving.Failed())
		if c := s.card(); c.Ask == nil || c.Ask.Why != external.AskFailed || c.Moving != nil {
			t.Fatalf("%s: %+v", policy, c)
		}
		s.expect(policy, "Open", want("In Review", 2), "", "")
		s.answer(false)
		s.expect(policy+": a person says so", "Open", want("In Review", 2), "In Review", "")
	}
}

func TestAColumnOutsideTheListIsAskedAboutOncePerEvent(t *testing.T) {
	t.Parallel()
	for _, policy := range policies {
		s := story(t, policy)
		s.read("Open", want("In Progress", 1))
		s.expect(policy, "Blocked", want("In Progress", 1), "", "unknown")
		s.expect(policy+": the same", "Blocked", want("In Progress", 1), "", "")
		s.expect(policy+": another one", "Frozen", want("In Progress", 1), "", "unknown")
		s.answer(true)
		for range 3 {
			s.expect(policy+": answered", "Frozen", want("In Progress", 1), "", "")
		}
		s.expect(policy+": a new event", "Frozen", want("In Review", 2), "", "unknown")
		s.answer(false)
		s.expect(policy+": moved on", "Frozen", want("In Review", 2), "In Review", "")
		// Its name is anybody's text: it is kept short.
		s.expect(policy+": a long name", strings.Repeat("ї", 300), want("Done", 3), "", "unknown")
		if n := len([]rune(s.card().Ask.Column)); n != 100 {
			t.Errorf("%s: %d letters are kept", policy, n)
		}
		s.expect(policy+": the same long name", strings.Repeat("ї", 300), want("Done", 3), "", "")
	}
}

// What was asked or pressed before the person took their yes back counts no more; where the card is does.
func TestAYesThatWasTakenBackEndsQuestionsAndOrders(t *testing.T) {
	t.Parallel()
	s := story(t, "forward")
	s.read("Open", want("In Review", 1))
	s.read("Open", want("In Review", 1))
	asked, err := external.CardOf(s.events, 1000)
	if err != nil || asked.Ask != nil || asked.Column != "In Review" {
		t.Errorf("%+v, %v", asked, err)
	}
	s.answer(false)
	pressed, err := external.CardOf(s.events, 1000)
	if err != nil || pressed.Order != nil {
		t.Errorf("%+v, %v", pressed, err)
	}
	// The text changed, and the column a person chose is in it no more.
	s.setup = built(t, func(d *external.DeclaredBoard) {
		d.Columns, d.Moves.Opened = []string{"Open", "In Progress", "Review", "QA", "Done"}, "Review"
	})
	if d := external.Decide(s.setup, s.card(), "Open", want("Review", 1)); d.Event == external.CardMoving && d.Record.To == "In Review" {
		t.Errorf("%+v", d)
	}
}

// After a day of silence the first reading says that the board is read again, and closes no question.
func TestAReadingAfterADayOfSilenceIsWritten(t *testing.T) {
	t.Parallel()
	s := story(t, "forward")
	s.read("Open", want("In Review", 1))
	s.read("Open", want("In Review", 1))
	s.say(external.CardUnread, external.CardRecord{Why: "no answer"})
	if c := s.card(); c.Unread != "no answer" || c.Ask == nil {
		t.Fatalf("%+v", c)
	}
	s.expect("read again", "Open", want("In Review", 1), "", "")
	if c := s.card(); c.Unread != "" || c.Ask == nil || c.Ask.Why != external.AskBack {
		t.Errorf("%+v", c)
	}
}

func TestARecordOfANewerFormIsRefused(t *testing.T) {
	t.Parallel()
	for _, reason := range []string{`{"schema":2}`, `{}`, `moved`} {
		if _, err := external.CardOf([]journal.Event{{Seq: 1, Type: external.CardMoved, Reason: reason}}, 0); err == nil {
			t.Errorf("%s is read", reason)
		}
	}
}

// begun is a card in Open whose move to In Review for the event 2 has no known end.
func begun(t *testing.T, policy string) *told {
	s := story(t, policy)
	s.say(external.CardFound, external.CardRecord{Column: "Open"})
	d := external.Decide(s.setup, s.card(), "Open", want("In Review", 2))
	if d.Event != external.CardMoving {
		t.Fatalf("%s: %+v", policy, d)
	}
	s.say(d.Event, d.Record)
	return s
}

// Such a move may have landed, and somebody taken the card back a part of the way.
func TestAMoveIsMadeOnceForAnEventWhereverTheCardIsThen(t *testing.T) {
	t.Parallel()
	for _, policy := range policies {
		s := begun(t, policy)
		s.expect(policy+": part of the way", "In Progress", want("In Review", 2), "", "lost")
		s.expect(policy+": once", "In Progress", want("In Review", 2), "", "")
		s.expect(policy+": a new event does not answer it", "In Progress", want("Done", 3), "", "lost")
		s.expect(policy+": where it was led, and on", "In Review", want("Done", 3), "Done", "")

		s = begun(t, policy)
		s.expect(policy+": a new event at once", "In Progress", want("Done", 3), "", "lost")
		s.answer(true)
		s.expect(policy+": left", "In Progress", want("Done", 3), "", "")
		s.expect(policy+": the event after", "In Progress", want("Done", 4), "Done", "")

		s = begun(t, policy)
		s.expect(policy+": a column not listed", "Blocked", want("In Review", 2), "", "lost")
		s.expect(policy+": and part of the way", "In Progress", want("In Review", 2), "", "lost")
		s.answer(false)
		s.expect(policy+": a person says so", "In Progress", want("In Review", 2), "In Review", "")

		// A move that did nothing has a known end, and is a person's to repeat all the same.
		s = begun(t, policy)
		s.say(external.CardFailed, s.card().Moving.Failed())
		s.expect(policy+": failed, then moved a part by somebody", "In Progress", want("In Review", 2), "", "failed")
		s.expect(policy+": failed: once", "In Progress", want("In Review", 2), "", "")
		s.answer(false)
		s.expect(policy+": failed: elsewhere when it was pressed", "Open", want("In Review", 2), "", "back")
		s.expect(policy+": failed: a new event", "In Progress", want("Done", 3), "Done", "")
	}
}

// A move back that was cut off and landed after all is no question any more.
func TestAMoveBackIsSettledByItsGoalAlone(t *testing.T) {
	t.Parallel()
	for _, late := range []string{"In Progress", "In Review"} {
		s := story(t, "free")
		s.read("Open", want("In Review", 1))
		d := external.Decide(s.setup, s.card(), "In Review", want("In Progress", 2))
		s.say(d.Event, d.Record)
		s.expect("cut off", "In Review", want("In Progress", 2), "", "lost")
		if late == "In Progress" {
			s.expect("landed late", late, want("Done", 3), "Done", "")
		} else {
			s.expect("where it was", late, want("Done", 3), "", "lost")
		}
	}
}

// What became of a move is asked also when nothing leads the card any more.
func TestAMoveThatWasCutOffIsAskedAboutWhenNothingLeadsTheCard(t *testing.T) {
	t.Parallel()
	for _, policy := range policies {
		s := begun(t, policy)
		s.expect(policy, "Open", external.Want{}, "", "lost")
		if q := s.card().Ask; q == nil || q.To != "In Review" || q.For != 2 {
			t.Errorf("%s: %+v", policy, q)
		}
		s.expect(policy+": once", "Open", external.Want{}, "", "")
		s = begun(t, policy)
		s.expect(policy+": it arrived", "In Review", external.Want{}, "", "")
		if c := s.card(); c.Moving != nil || !c.ByReel {
			t.Errorf("%s: %+v", policy, c)
		}
		s = begun(t, policy)
		s.expect(policy+": somebody took it on", "QA", external.Want{}, "", "")
		if c := s.card(); c.Moving != nil || c.ByReel || c.Column != "QA" {
			t.Errorf("%s: %+v", policy, c)
		}
	}
}

// Once Reel itself took the card back, what led it further before may lead it there again.
func TestACardThatReelTookBackGoesOnAgain(t *testing.T) {
	t.Parallel()
	for _, policy := range []string{"ask", "free"} {
		s := story(t, policy)
		s.read("Open", want("Done", 20))
		if policy == "ask" {
			s.expect("asked first", "Done", want("In Progress", 22), "", "behind")
			s.answer(false)
		}
		s.expect(policy+": another task began", "Done", want("In Progress", 22), "In Progress", "")
		s.expect(policy+": and is where it is led", "In Progress", want("In Progress", 22), "", "")
		s.expect(policy+": it was given up", "In Progress", want("Done", 20), "Done", "")
		// That the event acts again is owed to Reel's own move, not to a person's.
		s.expect(policy+": a person takes it back", "In Progress", want("Done", 20), "", "back")
		s.answer(true)
		s.expect(policy+": left", "In Progress", want("Done", 20), "", "")
	}
}

// An event that acted is spent, whatever its column is called or wherever it leads by a new text.
func TestAChangedTextDoesNotLetAnEventActAgain(t *testing.T) {
	t.Parallel()
	for _, policy := range policies {
		s := story(t, policy)
		s.read("Open", want("Done", 2))
		s.setup = built(t, func(d *external.DeclaredBoard) {
			d.Policy, d.Columns, d.Moves.Merged = external.Policy(policy), append(d.Columns, "Released"), "Released"
		})
		if !s.card().Done(want("Released", 2)) {
			t.Errorf("%s: the merge is to act again", policy)
		}
		s.expect(policy+": the old merge", "Done", want("Released", 2), "", "")
		s.expect(policy+": a new one", "Done", want("Released", 3), "Released", "")

		// The column where Reel put it has another name now.
		renamed := func() *told {
			s := story(t, policy)
			s.read("Open", want("In Review", 2))
			s.setup = built(t, func(d *external.DeclaredBoard) {
				d.Policy, d.Columns[2], d.Moves.Opened = external.Policy(policy), "Review", "Review"
			})
			return s
		}
		s = renamed()
		s.expect(policy+": renamed on the board too", "Review", want("Review", 2), "", "")
		s = renamed()
		s.expect(policy+": taken back meanwhile", "Open", want("Review", 2), "", "gone")
		s.expect(policy+": once", "Open", want("Review", 2), "", "")
		s.expect(policy+": and a new event", "Open", want("Done", 3), "", "gone")
		s.answer(true)
		s.expect(policy+": left", "Open", want("Done", 3), "", "")
		s.expect(policy+": the event after", "Open", want("Done", 4), "Done", "")
	}
}

// A person said to move a card out of a column that is not listed. Their word is not lost there.
func TestAnOrderOutOfAColumnNotListedIsNotLost(t *testing.T) {
	t.Parallel()
	for _, policy := range policies {
		ordered := func() *told {
			s := story(t, policy)
			s.expect(policy, "Blocked", want("In Review", 2), "", "unknown")
			s.answer(false)
			return s
		}
		s := ordered()
		d := external.Decide(s.setup, s.card(), "Blocked", want("In Review", 2))
		if d.Event != external.CardMoving {
			t.Fatalf("%s: %+v", policy, d)
		}
		s.say(d.Event, d.Record)
		s.expect(policy+": cut off", "Blocked", want("In Review", 2), "", "lost")
		s.expect(policy+": once", "Blocked", want("In Review", 2), "", "")
		s.answer(true)
		s.expect(policy+": left", "Blocked", want("In Review", 2), "", "")
		s.expect(policy+": a new event", "Blocked", want("Done", 3), "", "unknown")
		s = ordered()
		s.expect(policy+": elsewhere before it was carried out", "Frozen", want("In Review", 2), "", "unknown")
	}
}

// Reel's own move back lets an event act again, but not one a person said to leave.
func TestALeaveOutlivesAMoveBackByReel(t *testing.T) {
	t.Parallel()
	s := story(t, "free")
	s.read("Open", want("In Review", 5))
	s.expect("taken back", "Open", want("In Review", 5), "", "back")
	s.answer(true)
	s.expect("a second task begins", "Open", want("In Progress", 7), "In Progress", "")
	s.expect("opens its own", "In Progress", want("In Review", 8), "In Review", "")
	s.expect("and is begun anew", "In Review", want("In Progress", 9), "In Progress", "")
	s.expect("it is given up", "In Progress", want("In Review", 5), "", "")
}

// Whatever happens to a card in whatever order: no event moves it twice and nothing moves it after an unknown
// end unless a person says so, and it never stands short of where it is led with nobody asked.
func TestNoStoryOfACardMovesItUnaskedOrLosesIt(t *testing.T) {
	t.Parallel()
	columns := []string{"Open", "In Progress", "In Review", "QA", "Done", "Blocked", "Frozen"}
	for seed := range uint64(20000) {
		r := rand.New(rand.NewPCG(seed, 7))
		s := story(t, policies[r.IntN(len(policies))])
		place := func(name string) int { return slices.Index(s.setup.Columns, name) }
		var lines []string
		note := func(format string, args ...any) { lines = append(lines, fmt.Sprintf(format, args...)) }
		wrong := func(what string) {
			t.Fatalf("story %d, %s: %s\n%s", seed, s.setup.Policy, what, strings.Join(lines, "\n"))
		}
		at, led := "Open", []external.Want{want("In Progress", 1)}
		w := led[0]
		// begun are the events a move was made for, unknown the goal of a move with no known end. The card settles it
		// at that goal, where the newest event wants it, or further, when it was a move forward.
		begun, unknown, back := map[int64]bool{}, "", false
		for range 9 {
			switch r.IntN(6) {
			case 0:
				w = want(columns[1+r.IntN(4)], int64(len(led)+1))
				led = append(led, w)
			case 1:
				w = led[r.IntN(len(led))]
			case 2:
				at = columns[r.IntN(len(columns))]
			case 3:
				if s.card().Ask != nil {
					leave := r.IntN(2) == 0
					note("answered, leave %v", leave)
					s.answer(leave)
					unknown = ""
				}
			case 4:
				w = external.Want{}
			}
			note("in %s, led to %+v", at, w)
			for turn := 0; ; turn++ {
				c := s.card()
				d := external.Decide(s.setup, c, at, w)
				if turn > 8 {
					wrong("it does not come to rest")
				}
				if d.Event == "" {
					if c.Moving != nil {
						wrong("a move under way, and nobody is asked")
					}
					if w.Column != "" && place(at) < place(w.Column) && c.Ask == nil && !c.Done(w) {
						wrong("short of where it is led, and nobody is asked")
					}
					break
				}
				note("  %s %+v", d.Event, d.Record)
				s.say(d.Event, d.Record)
				if at == w.Column || at == unknown || !back && place(at) > place(unknown) {
					unknown = ""
				}
				if d.Event != external.CardMoving {
					if d.Event == external.CardMoved && c.Moving.Back {
						begun = map[int64]bool{d.Record.For: true}
					}
					continue
				}
				if c.Order == nil && (unknown != "" || begun[d.Record.For]) {
					wrong("moved with no word")
				}
				begun[d.Record.For], unknown, back = true, "", d.Record.Back
				end := r.IntN(4)
				if end == 0 {
					s.say(external.CardFailed, s.card().Moving.Failed())
				} else if end != 1 {
					at = d.Record.To
				}
				if end == 1 || end == 2 {
					unknown = d.Record.To
				}
				if end != 3 {
					break
				}
			}
		}
	}
}

// What a service counts is passed over, and nothing else: a name may end in a digit, and the code says what went wrong.
func TestTwoReasonsAreTheSameButForWhatAServiceCounts(t *testing.T) {
	t.Parallel()
	refusal := func(id string) string {
		return `o1 is not allowed this on o/r: 403 {"message":"Too fast. Include the request ID ` + id + `.","documentation_url":"https://docs.example.com/rest`
	}
	for name, c := range map[string]struct {
		a, b string
		same bool
	}{
		"nothing":                 {"", "", true},
		"a reason and none":       {"429", "", false},
		"the number of a request": {"GitHub failed: 502 request 8F2A:01AB:3C", "GitHub failed: 502 request 77C0:5D:9E", true},
		"one inside an answer":    {refusal("8F2A:01") + `"}`, refusal("77C0:5DE9") + `"}`, true},
		"one with a name":         {"failed, request_id=550e8400-e29b-41d4-a716-446655440000", "failed, request_id=6ba7b810-9dad-11d1-80b4-00c04fd430c8", true},
		"one of one piece":        {"failed (01HXYZ5N8K2Q4R6T8V0W2Y4A6C)", "failed (01HXYZ7P9M3S5U7W9X1Z3B5D7F)", true},
		"a port":                  {"read tcp 10.0.0.5:52341->140.82.1.6:443: reset by peer", "read tcp 10.0.0.5:52977->140.82.1.6:443: reset by peer", true},
		"a port of IPv6":          {"read tcp [2a00:14::1]:52341->[2606:50c0::153]:443: reset", "read tcp [2a00:14::1]:52977->[2606:50c0::153]:443: reset", true},
		"a time":                  {"until 2026-12-29T10:05:03Z", "until 2026-12-29T11:06:04Z", true},
		"a date and a time":       {"at 2026-12-29 10:05:03 UTC", "at 2026-12-30 11:06:04 UTC", true},
		"how long":                {"gave up after 1m30s, 75002ms", "gave up after 9.5s, 12ms", true},
		"another code":            {"the tracker says HTTP 503", "the tracker says HTTP 429", false},
		"the code of an answer":   {`GitHub failed: 502 {"status":"502"}`, `GitHub failed: 500 {"status":"500"}`, false},
		"a code of a proxy":       {"the tracker says HTTP 521", "the tracker says HTTP 526", false},
		"a folder of Reel's own":  {"mkdir /var/T/reel-check-3436862372: no space left", "mkdir /var/T/reel-check-81250734: no space left", true},
		"a name of Reel's own":    {"open /r/board-GQ3TKNRYGU2DCMZVHA4TSNJWGI/a: denied", "open /r/board-MFRGGZDFMZTWQ2LKNNWG23TPOB/a: denied", true},
		"another account":         {"olena1 does not see o/r", "olena2 does not see o/r", false},
		"one of letters of a hex": {"ada1: it is refused", "ada2: it is refused", false},
		"one with a dash":         {"olena-1 does not see o/r", "olena-2 does not see o/r", false},
		"another server":          {"https://team1.example.com is not read", "https://team2.example.com is not read", false},
		"cut elsewhere":           {refusal("8F2A:01") + `/ove…`, refusal("77C0:5DE9:12") + "…", true},
		"cut in another text":     {"the first of two answers that are lo…", "the other of two answers that are long…", false},
		"one word is another":     {"it is archived", "it is locked", false},
		"one goes on":             {"it is archived", "it is archived by olena", false},
	} {
		if got := external.SameWhy(c.a, c.b); got != c.same || external.SameWhy(c.b, c.a) != c.same {
			t.Errorf("%s: %v for\n%s\n%s", name, got, c.a, c.b)
		}
	}
}
