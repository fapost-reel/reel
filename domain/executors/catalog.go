package executors

import (
	"regexp"
	"slices"
)

// Provider is one a person can choose a model of, with the runtime that runs it.
type Provider struct {
	Title, Runtime, Name string
	Models               []Model
}

// Model is a name the provider takes, with what a person should know before choosing it.
type Model struct{ Name, Note string }

// Catalog is what can be chosen. A runtime of another provider adds its own here. The names are
// the CLI's short ones, which lead to the newest version by themselves.
func Catalog() []Provider {
	return []Provider{{Title: "Claude", Runtime: "claude-code", Name: "subscription", Models: []Model{
		{Name: "opus"}, {Name: "sonnet"}, {Name: "haiku"},
		{Name: "fable", Note: "May be billed to usage credits, not the subscription's limit, without asking."},
	}}}
}

// Known reports whether the catalog has the provider under the runtime.
func Known(runtime, provider string) bool {
	return slices.ContainsFunc(Catalog(), func(p Provider) bool { return p.Runtime == runtime && p.Name == provider })
}

var plainModel = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._\[\]-]*$`)

// PlainModel reports whether a name has the form of a model's: the CLIs take it as one argument.
func PlainModel(name string) bool { return plainModel.MatchString(name) }
