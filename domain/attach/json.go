package attach

import (
	"bytes"
	"crypto/sha1"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
)

// The files of the runtimes are the person's: a group or a server is cut out of the text or put into it,
// and no other byte moves (core/install/runtime-config.ts of Jig 1.5.0). What came out is read again
// and has to be the old value with that one change.

// jigScript is what a command of Jig's in a runtime's file contains.
const jigScript = ".ai/scripts/jig"

var bom = []byte("\ufeff")

// value is a value of a JSON text by its place there.
type value struct {
	kind       byte // '{', '[' or 0
	start, end int
	// keys are those of an object, of the children in their order; from is where a child begins, its key
	// included.
	keys     []string
	children []value
	from     []int
}

// scan finds the places of all values of a text json.Valid accepts.
func scan(s []byte) value {
	i := 0
	skip := func() {
		for i < len(s) && strings.IndexByte(" \t\r\n,:", s[i]) >= 0 {
			i++
		}
	}
	quoted := func() string {
		from := i
		for i++; s[i] != '"'; i++ {
			if s[i] == '\\' {
				i++
			}
		}
		i++
		var out string
		_ = json.Unmarshal(s[from:i], &out)
		return out
	}
	var read func() value
	read = func() value {
		skip()
		v := value{start: i}
		switch c := s[i]; c {
		case '{', '[':
			v.kind = c
			i++
			for skip(); s[i] != '}' && s[i] != ']'; skip() {
				v.from = append(v.from, i)
				if c == '{' {
					v.keys = append(v.keys, quoted())
				}
				v.children = append(v.children, read())
			}
			i++
		case '"':
			quoted()
		default:
			for i < len(s) && strings.IndexByte(",]} \t\r\n", s[i]) < 0 {
				i++
			}
		}
		v.end = i
		return v
	}
	return read()
}

// child is the value of a key: found is false where there is none, and a key twice is an error, since two
// readers may take different ones.
func (v value) child(key string) (at int, found bool, err error) {
	at = slices.Index(v.keys, key)
	if at >= 0 && slices.Contains(v.keys[at+1:], key) {
		return 0, false, fmt.Errorf("%q appears twice", key)
	}
	return at, at >= 0, nil
}

// document is a JSON object as its text, its places and its value.
type document struct {
	text []byte
	mark []byte
	root value
}

func parse(file []byte) (document, error) {
	d := document{text: bytes.TrimPrefix(file, bom)}
	if len(d.text) != len(file) {
		d.mark = bom
	}
	if !json.Valid(d.text) {
		return d, errors.New("it is not plain JSON")
	}
	if d.root = scan(d.text); d.root.kind != '{' {
		return d, errors.New("its top level is not an object")
	}
	return d, nil
}

func (d document) file() []byte { return slices.Concat(d.mark, d.text) }

// without is the document with a child of a container taken out.
func (d document) without(in value, at int) document {
	from, to := in.start+1, in.end-1
	switch {
	case at > 0:
		from, to = in.children[at-1].end, in.children[at].end
	case len(in.children) > 1:
		from, to = in.from[0], in.from[1]
	}
	d.text = slices.Concat(d.text[:from], d.text[to:])
	d.root = scan(d.text)
	return d
}

// with is the document with a child put at the end of a container, in the shape the file has. key is
// "" in a list.
func (d document) with(in value, key string, child []byte) document {
	raw := []byte(compact(child))
	if key != "" {
		name, _ := json.Marshal(key)
		raw = slices.Concat(name, []byte(":"), raw)
	}
	line := d.text[bytes.LastIndexByte(d.text[:in.start], '\n')+1 : in.start]
	base := line[:len(line)-len(bytes.TrimLeft(line, " \t"))]
	at, before, after := in.start+1, "", ""
	broken := bytes.ContainsRune(bytes.TrimSpace(d.text), '\n')
	if n := len(in.children); n > 0 {
		at, before = in.children[n-1].end, ","
		broken = bytes.ContainsRune(d.text[in.start:in.from[0]], '\n')
	}
	if broken {
		unit := "  "
		if bytes.Contains(d.text, []byte("\n\t")) {
			unit = "\t"
		}
		indent := string(base) + unit
		if len(in.children) == 0 && !bytes.ContainsRune(d.text[in.start:in.end], '\n') {
			after = "\n" + string(base)
		}
		var out bytes.Buffer
		if key != "" {
			// A member alone is no JSON: it is laid out in an object of its own, whose braces go.
			_ = json.Indent(&out, slices.Concat([]byte("{"), raw, []byte("}")), string(base), unit)
			raw = bytes.TrimSpace(out.Bytes()[1 : out.Len()-1])
		} else {
			_ = json.Indent(&out, raw, indent, unit)
			raw = out.Bytes()
		}
		before += "\n" + indent
		if bytes.Contains(d.text, []byte("\r\n")) {
			raw = bytes.ReplaceAll(raw, []byte("\n"), []byte("\r\n"))
			before, after = strings.ReplaceAll(before, "\n", "\r\n"), strings.ReplaceAll(after, "\n", "\r\n")
		}
	}
	d.text = slices.Concat(d.text[:at], []byte(before), raw, []byte(after), d.text[at:])
	if json.Valid(d.text) {
		d.root = scan(d.text)
	}
	return d
}

// decoded is the value of a text, with its numbers as they are written.
func decoded(text []byte) (out map[string]any, err error) {
	d := json.NewDecoder(bytes.NewReader(text))
	d.UseNumber()
	err = d.Decode(&out)
	return out, err
}

// checked gives the file when it holds the old value with the change made, and nothing else.
func (d document) checked(old document, change func(map[string]any)) ([]byte, error) {
	want, err := decoded(old.text)
	if err != nil {
		return nil, err
	}
	change(want)
	if got, err := decoded(d.text); err != nil || !reflect.DeepEqual(got, want) {
		return nil, errors.New("the edit does not read back as the file with that one change")
	}
	return d.file(), nil
}

func compact(raw []byte) string {
	var out bytes.Buffer
	if json.Compact(&out, raw) != nil {
		return ""
	}
	return out.String()
}

// groupHash is what Jig records of a hook's group: its canonical JSON.
func groupHash(group []byte) string { return fmt.Sprintf("%x", sha1.Sum([]byte(compact(group)))) }

// hook is a group in the list of an event.
type hook struct {
	event string
	group []byte
}

// callsJig reports a group one of whose commands runs a script of Jig's.
func callsJig(raw []byte) bool {
	var group struct {
		Hooks []map[string]any `json:"hooks"`
	}
	if json.Unmarshal(raw, &group) != nil {
		return false
	}
	return slices.ContainsFunc(group.Hooks, func(h map[string]any) bool {
		one, _ := h["command"].(string)
		two, _ := h["commandWindows"].(string)
		return strings.Contains(one, jigScript) || strings.Contains(two, jigScript)
	})
}

// namesJig reports whether a JSON file names Jig's scripts, however its strings are escaped.
func namesJig(file []byte) bool {
	var all any
	if json.Unmarshal(bytes.TrimPrefix(file, bom), &all) == nil {
		plain, _ := json.Marshal(all)
		return bytes.Contains(plain, []byte(jigScript))
	}
	return bytes.Contains(bytes.ReplaceAll(file, []byte(`\/`), []byte("/")), []byte(jigScript))
}

// cutHooks takes every group that calls Jig out of a runtime's file, with the lists it leaves empty. A
// file that names Jig where no group is found is refused: what it does with Jig is not known.
func cutHooks(file []byte) ([]byte, []hook, error) {
	if !namesJig(file) {
		return file, nil, nil
	}
	old, err := parse(file)
	if err != nil {
		return nil, nil, err
	}
	d, cut := old, []hook(nil)
	for {
		next, one, err := cutHook(d)
		if err != nil {
			return nil, nil, err
		}
		if one == nil {
			break
		}
		d, cut = next, append(cut, *one)
	}
	if len(cut) == 0 || namesJig(d.text) {
		return nil, nil, errors.New("it names Jig's scripts outside a hook")
	}
	out, err := d.checked(old, func(root map[string]any) {
		hooks := root["hooks"].(map[string]any)
		for _, h := range cut {
			list, _ := hooks[h.event].([]any)
			list = slices.DeleteFunc(slices.Clone(list), func(g any) bool {
				raw, _ := json.Marshal(g)
				return callsJig(raw)
			})
			if hooks[h.event] = list; len(list) == 0 {
				delete(hooks, h.event)
			}
		}
		if len(hooks) == 0 {
			delete(root, "hooks")
		}
	})
	return out, cut, err
}

// cutHook takes out the first group that calls Jig; nil says that there is none.
func cutHook(d document) (document, *hook, error) {
	at, found, err := d.root.child("hooks")
	if err != nil || !found {
		return d, nil, err
	}
	hooks := d.root.children[at]
	for i, event := range hooks.keys {
		if _, _, err := hooks.child(event); err != nil {
			return d, nil, err
		}
		list := hooks.children[i]
		if list.kind != '[' {
			continue
		}
		for j, g := range list.children {
			raw := d.text[g.start:g.end]
			if !callsJig(raw) {
				continue
			}
			one := &hook{event, slices.Clone(raw)}
			switch {
			case len(list.children) > 1:
				return d.without(list, j), one, nil
			case len(hooks.children) > 1:
				return d.without(hooks, i), one, nil
			}
			return d.without(d.root, at), one, nil
		}
	}
	return d, nil, nil
}

// putHook puts a group at the end of its event, whose list is made where there is none.
func putHook(file []byte, h hook) ([]byte, error) {
	old, err := parse(file)
	if err != nil {
		return nil, err
	}
	d := old
	at, found, err := d.root.child("hooks")
	switch {
	case err != nil:
		return nil, err
	case !found:
		d = d.with(d.root, "hooks", fmt.Appendf(nil, "{%q:[%s]}", h.event, h.group))
	default:
		hooks := d.root.children[at]
		i, found, err := hooks.child(h.event)
		switch {
		case err != nil:
			return nil, err
		case hooks.kind != '{' || found && hooks.children[i].kind != '[':
			return nil, errors.New("its hooks are in a form that is not known")
		case !found:
			d = d.with(hooks, h.event, fmt.Appendf(nil, "[%s]", h.group))
		default:
			d = d.with(hooks.children[i], "", h.group)
		}
	}
	return d.checked(old, func(root map[string]any) {
		hooks, _ := root["hooks"].(map[string]any)
		if hooks == nil {
			hooks = map[string]any{}
			root["hooks"] = hooks
		}
		list, _ := hooks[h.event].([]any)
		group, _ := decoded(h.group)
		hooks[h.event] = append(list, group)
	})
}

// serverJSON is how Claude Code starts Reel's tools; the name is the key above it.
const serverJSON = `{"command":"reel","args":["mcp"]}`

const servers = "mcpServers"

// server finds the entry named reel of a file of MCP servers.
func server(d document) (list value, listed bool, at int, found bool, err error) {
	i, listed, err := d.root.child(servers)
	if err != nil || !listed {
		return list, false, 0, false, err
	}
	if list = d.root.children[i]; list.kind != '{' {
		return list, true, 0, false, fmt.Errorf("its %s are in a form that is not known", servers)
	}
	at, found, err = list.child("reel")
	return list, true, at, found, err
}

// putServer adds Reel's tools to a file of MCP servers. A server of that name that starts something
// else is the person's.
func putServer(file []byte) ([]byte, error) {
	old, err := parse(file)
	if err != nil {
		return nil, err
	}
	list, listed, at, found, err := server(old)
	d := old
	switch {
	case err != nil:
		return nil, err
	case found && compact(old.text[list.children[at].start:list.children[at].end]) == serverJSON:
		return file, nil
	case found:
		return nil, errors.New("it has a server named reel already; take it out first")
	case listed:
		d = d.with(list, "reel", []byte(serverJSON))
	default:
		d = d.with(d.root, servers, []byte(`{"reel":`+serverJSON+`}`))
	}
	return d.checked(old, func(root map[string]any) {
		all, _ := root[servers].(map[string]any)
		if all == nil {
			all = map[string]any{}
			root[servers] = all
		}
		all["reel"], _ = decoded([]byte(serverJSON))
	})
}

// cutServer takes the server named reel out; now is what it was, nil for none.
func cutServer(file []byte) (out, now []byte, err error) {
	old, err := parse(file)
	if err != nil {
		if !bytes.Contains(file, []byte("reel")) {
			return file, nil, nil
		}
		return nil, nil, err
	}
	list, _, at, found, err := server(old)
	if err != nil || !found {
		return file, nil, err
	}
	now = slices.Clone(old.text[list.children[at].start:list.children[at].end])
	out, err = old.without(list, at).checked(old, func(root map[string]any) { delete(root[servers].(map[string]any), "reel") })
	return out, now, err
}
