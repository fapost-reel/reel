// Package graphqltest is the little of GraphQL that the trackers of the tests need: a request is read, held to an excerpt
// of the public schema as the tracker would hold it, and answered with what it asks for and nothing else.
package graphqltest

import (
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strings"
)

type (
	argument struct {
		name, kind string
		// free says that it may be left out.
		free bool
	}
	declared struct {
		kind string
		args []argument
	}
	// Schema is what an excerpt says of the types.
	Schema struct {
		// fields are those of a type, an interface or an input; members the types an interface or a union stands for.
		fields  map[string]map[string]declared
		members map[string][]string
		inputs  map[string]bool
		enums   map[string][]string
	}
	// selection is a field, or the fields of on where that is given.
	selection struct {
		name, on string
		args     map[string]any
		of       []selection
	}
	variable string
	name     string
	// Document is a request that the schema takes. Root is Query or Mutation.
	Document struct {
		Root      string
		schema    Schema
		variables map[string]string
		of        []selection
		fragments map[string]selection
	}
	reader struct {
		tokens []string
		at     int
	}
)

var token = regexp.MustCompile(`#[^\n]*|\.\.\.|"[^"]*"|-?[0-9]+|[_A-Za-z][_0-9A-Za-z]*|[^\s,]`)

func read(text string) *reader {
	tokens := token.FindAllString(text, -1)
	return &reader{tokens: slices.DeleteFunc(tokens, func(t string) bool { return t[0] == '#' })}
}

func (r *reader) peek() string {
	if r.at >= len(r.tokens) {
		return ""
	}
	return r.tokens[r.at]
}

func (r *reader) next() string {
	t := r.peek()
	r.at++
	return t
}

func (r *reader) took(t string) bool {
	if r.peek() != t {
		return false
	}
	r.at++
	return true
}

func (r *reader) must(t string) {
	if got := r.next(); got != t {
		panic(fmt.Sprintf("%q stands where %q belongs", got, t))
	}
}

func (r *reader) kind() string {
	out := ""
	if r.took("[") {
		out = "[" + r.kind()
		r.must("]")
		out += "]"
	} else {
		out = r.next()
	}
	if r.took("!") {
		out += "!"
	}
	return out
}

// Read takes an excerpt of a schema: its types, interfaces, unions, inputs and enums. A default stands there as one word.
func Read(excerpt string) Schema {
	s := Schema{map[string]map[string]declared{}, map[string][]string{}, map[string]bool{}, map[string][]string{}}
	for r := read(excerpt); r.peek() != ""; {
		what, of := r.next(), r.next()
		switch what {
		case "union":
			for more := r.took("="); more; more = r.took("|") {
				s.members[of] = append(s.members[of], r.next())
			}
			continue
		case "enum":
			for r.must("{"); !r.took("}"); {
				s.enums[of] = append(s.enums[of], r.next())
			}
			continue
		}
		s.inputs[of], s.fields[of] = what == "input", map[string]declared{}
		if what == "type" {
			s.members[of] = []string{of}
		}
		for more := r.took("implements"); more; more = r.took("&") {
			i := r.next()
			s.members[i] = append(s.members[i], of)
		}
		for r.must("{"); !r.took("}"); {
			f, d := r.next(), declared{}
			if r.took("(") {
				for !r.took(")") {
					a := argument{name: r.next()}
					r.must(":")
					a.kind = r.kind()
					a.free = !strings.HasSuffix(a.kind, "!")
					if r.took("=") {
						r.next()
						a.free = true
					}
					d.args = append(d.args, a)
				}
			}
			r.must(":")
			d.kind = r.kind()
			s.fields[of][f] = d
		}
	}
	return s
}

func (r *reader) value() any {
	switch t := r.next(); {
	case t == "$":
		return variable(r.next())
	case t == "{":
		return r.values("}")
	case t == "[":
		list := []any{}
		for !r.took("]") {
			list = append(list, r.value())
		}
		return list
	case t[0] == '"' || t[0] == '-' || t[0] >= '0' && t[0] <= '9' || t == "true" || t == "false":
		var v any
		_ = json.Unmarshal([]byte(t), &v)
		return v
	default:
		return name(t)
	}
}

func (r *reader) values(end string) map[string]any {
	out := map[string]any{}
	for !r.took(end) {
		key := r.next()
		r.must(":")
		out[key] = r.value()
	}
	return out
}

func (r *reader) selections() (out []selection) {
	for r.must("{"); !r.took("}"); {
		s := selection{}
		if r.took("...") {
			if !r.took("on") {
				s.name = "..."
			}
			s.on = r.next()
			if s.name != "" {
				out = append(out, s)
				continue
			}
		} else {
			s.name = r.next()
		}
		if r.took("(") {
			s.args = r.values(")")
		}
		if r.peek() == "{" {
			s.of = r.selections()
		}
		out = append(out, s)
	}
	return out
}

// Parse reads a request and holds it to the schema. What is wrong with it is an error.
func (s Schema) Parse(query string, variables map[string]any) (d Document, err error) {
	defer func() {
		if p := recover(); p != nil {
			err = fmt.Errorf("%v", p)
		}
	}()
	d = Document{schema: s, variables: map[string]string{}, fragments: map[string]selection{}}
	for r := read(query); r.peek() != ""; {
		if r.took("fragment") {
			of := r.next()
			r.must("on")
			d.fragments[of] = selection{on: r.next(), of: r.selections()}
			continue
		}
		d.Root = map[string]string{"query": "Query", "mutation": "Mutation"}[r.next()]
		if r.took("(") {
			for !r.took(")") {
				r.must("$")
				v := r.next()
				r.must(":")
				d.variables[v] = r.kind()
			}
		}
		d.of = r.selections()
	}
	for v, kind := range d.variables {
		if given, there := variables[v]; strings.HasSuffix(kind, "!") && given == nil {
			panic("no value for $" + v)
		} else if _, text := given.(string); there && given != nil && !text {
			panic("$" + v + " is no " + kind)
		}
	}
	for v := range variables {
		if d.variables[v] == "" {
			panic("nobody declared $" + v)
		}
	}
	d.hold(d.Root, d.of)
	return d, nil
}

func bare(kind string) string { return strings.Trim(kind, "[]!") }

// hold panics where the selections are not those of the kind.
func (d Document) hold(kind string, of []selection) {
	for _, s := range of {
		if s.name == "..." {
			s = d.fragments[s.on]
		}
		if s.on != "" {
			if !slices.ContainsFunc(d.schema.members[s.on], func(m string) bool { return slices.Contains(d.schema.members[kind], m) }) {
				panic("no " + kind + " is a " + s.on)
			}
			d.hold(s.on, s.of)
			continue
		}
		f, there := d.schema.fields[kind][s.name]
		if !there {
			panic(kind + " has no field " + s.name)
		}
		d.given(kind+"."+s.name, f.args, s.args)
		if inner := bare(f.kind); (d.schema.members[inner] != nil) != (len(s.of) > 0) {
			panic(kind + "." + s.name + " has fields to choose, or has none")
		} else {
			d.hold(inner, s.of)
		}
	}
}

// given panics where the values are not those of the arguments.
func (d Document) given(at string, args []argument, values map[string]any) {
	for v := range values {
		if !slices.ContainsFunc(args, func(a argument) bool { return a.name == v }) {
			panic(at + " takes no " + v)
		}
	}
	for _, a := range args {
		if v, there := values[a.name]; there || !a.free {
			d.fits(at, a, v)
		}
	}
}

// fits panics where a value is not one of the argument.
func (d Document) fits(at string, a argument, v any) {
	kind := strings.TrimSuffix(a.kind, "!")
	switch v := v.(type) {
	case variable:
		if is := d.variables[string(v)]; is != kind && is != kind+"!" || is == kind && !a.free {
			panic(fmt.Sprintf("%s: %s is %s and not $%s", at, a.name, a.kind, v))
		}
	case []any:
		if !strings.HasPrefix(kind, "[") {
			panic(at + ": " + a.name + " is no list")
		}
		for _, one := range v {
			d.fits(at, argument{name: a.name, kind: strings.TrimSuffix(kind[1:], "]")}, one)
		}
	case map[string]any:
		if !d.schema.inputs[kind] {
			panic(at + ": " + a.name + " is no object")
		}
		var fields []argument
		for f, of := range d.schema.fields[kind] {
			fields = append(fields, argument{f, of.kind, !strings.HasSuffix(of.kind, "!")})
		}
		d.given(at+"."+a.name, fields, v)
	case name:
		if !slices.Contains(d.schema.enums[kind], string(v)) {
			panic(at + ": " + kind + " has no " + string(v))
		}
	case float64, bool:
		if (kind == "Int") != (fmt.Sprintf("%T", v) == "float64") || kind != "Int" && kind != "Boolean" {
			panic(at + ": " + a.name + " is " + a.kind)
		}
	case string:
		if kind != "String" && kind != "ID" && kind != "URI" {
			panic(at + ": " + a.name + " is " + a.kind)
		}
	default:
		panic(at + " needs " + a.name)
	}
}

// filled is a value with the variables put in.
func filled(v any, variables map[string]any) any {
	switch v := v.(type) {
	case variable:
		return variables[string(v)]
	case name:
		return string(v)
	case map[string]any:
		out := map[string]any{}
		for key, one := range v {
			out[key] = filled(one, variables)
		}
		return out
	case []any:
		out := []any{}
		for _, one := range v {
			out = append(out, filled(one, variables))
		}
		return out
	}
	return v
}

// Object is a value of a type: what its fields hold, or how that is found from the arguments.
type Object struct {
	Kind   string
	Fields map[string]any
}

// Answer is what the request asks of its root.
func (d Document) Answer(root Object, variables map[string]any) any {
	return d.answer(d.of, root, variables)
}

// answer is what the selections ask of a value.
func (d Document) answer(of []selection, from any, variables map[string]any) any {
	switch from := from.(type) {
	case []Object:
		out := []any{}
		for _, one := range from {
			out = append(out, d.answer(of, one, variables))
		}
		return out
	case Object:
		out := map[string]any{}
		for _, s := range of {
			if s.name == "..." {
				s = d.fragments[s.on]
			}
			if s.on != "" {
				if slices.Contains(d.schema.members[s.on], from.Kind) {
					for key, v := range d.answer(s.of, from, variables).(map[string]any) {
						out[key] = v
					}
				}
				continue
			}
			v, there := from.Fields[s.name]
			if !there {
				panic("the test server holds no " + from.Kind + "." + s.name)
			}
			if find, is := v.(func(map[string]any) any); is {
				args, _ := filled(s.args, variables).(map[string]any)
				v = find(args)
			}
			out[s.name] = d.answer(s.of, v, variables)
		}
		return out
	}
	return from
}
