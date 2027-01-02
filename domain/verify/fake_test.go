package verify_test

import (
	"context"
	"io/fs"
	"slices"
	"strings"
	"testing"

	"github.com/fapost-reel/reel/domain/verify"
)

const root = "/w/tree"

// project is a tree in memory with a runner that runs nothing.
type project struct {
	files map[string]string
	links []string
	// answer says how a command ends; without one it passes.
	answer func(line string) verify.Done
	ran    []string
	got    []verify.Command
	// missing are tools that are not installed, there what the sandbox finds beside the files of
	// the tree: "x" an executable file, "f" a file, "d" a directory.
	missing []string
	// looked is how the search for a tool ends where that is neither found nor missing.
	looked map[string]verify.Done
	there  map[string]string
	// saw is what a command that is looked at line by line wrote, where that is more than is kept.
	saw map[string]string
	// absent are the packages vendor lacks, installed what the records say of where the packages of an
	// environment came from.
	absent    []string
	installed string
}

// probe answers a question of the shell: whether a tool is installed, or which paths are there.
func (p *project) probe(c verify.Command) verify.Done {
	if len(c.Args) < 4 || c.Args[0] != "/bin/sh" {
		return verify.Done{}
	}
	if strings.HasPrefix(c.Args[2], "command -v") {
		if done, ok := p.looked[c.Args[4]]; ok {
			return done
		}
		if slices.Contains(p.missing, c.Args[4]) {
			return verify.Done{Code: 1}
		}
		return verify.Done{}
	}
	var out strings.Builder
	if strings.Contains(c.Args[2], "installed.php") {
		for _, name := range c.Args[4:] {
			if slices.Contains(p.absent, name) {
				out.WriteString(name + "\n")
			}
		}
		return verify.Done{Output: []byte(out.String())}
	}
	if strings.Contains(c.Args[2], "direct_url.json") {
		return verify.Done{Output: []byte(p.installed)}
	}
	for _, name := range c.Args[4:] {
		kind := p.there[strings.TrimPrefix(name, "./")]
		if kind == "" {
			for file := range p.files {
				switch {
				case file == name:
					kind = "f"
				case strings.HasPrefix(file, name+"/"):
					kind = "d"
				}
			}
		}
		if kind != "" {
			out.WriteString(kind + " " + name + "\n")
		}
	}
	return verify.Done{Output: []byte(out.String())}
}

func (p *project) Files() map[string]bool {
	out := map[string]bool{}
	for name := range p.files {
		out[name] = slices.Contains(p.links, name)
	}
	return out
}

func (p *project) Read(name string) ([]byte, error) {
	text, ok := p.files[name]
	if !ok {
		return nil, fs.ErrNotExist
	}
	return []byte(text), nil
}

func (p *project) Shebang(name string) string {
	line, _, _ := strings.Cut(p.files[name], "\n")
	if !strings.HasPrefix(line, "#!") {
		return ""
	}
	return line
}

func (p *project) Run(_ context.Context, c verify.Command) (verify.Done, error) {
	line := strings.Join(c.Args, " ")
	p.got = append(p.got, c)
	// Whether go is installed is asked of the shell.
	if !c.Question {
		p.ran = append(p.ran, line)
	}
	var done verify.Done
	if p.answer != nil {
		done = p.answer(line)
	}
	if c.See != nil {
		said, ok := p.saw[line]
		if !ok {
			said = string(done.Output)
		}
		for l := range strings.Lines(said) {
			c.See([]byte(l), verify.Refusal([]byte(l)), verify.Busy([]byte(l)))
		}
	}
	if c.Question && done.Code == 0 && done.Output == nil && !done.Late {
		return p.probe(c), nil
	}
	return done, nil
}

func (p *project) run(t *testing.T, req verify.Request) verify.Report {
	t.Helper()
	req.Root, req.Base = root, strings.Repeat("a", 40)
	report, err := verify.Run(context.Background(), req, p, p)
	if err != nil {
		t.Fatal(err)
	}
	return report
}

// goTable is the check table of Jig's go profile.
const goTable = `name: go
detect: [go.mod]
scope: [changed, map, explain, environment]
checks: [static, tests]
checks.static.command: go
checks.static.full: vet ./...
checks.static.narrowed: vet {selection}
checks.tests.command: go
checks.tests.full: test ./...
checks.tests.narrowed: test {selection}
`

// goProject has the packages internal/foo and cmd/bar, which imports foo, and other.
func goProject(extra map[string]string) *project {
	files := map[string]string{
		".ai/profiles/go/profile.yaml": goTable, "go.mod": "module example.com/x\n",
		"internal/foo/foo.go": "package foo\n", "cmd/bar/bar.go": "package bar\n", "other/o.go": "package other\n",
	}
	for name, text := range extra {
		files[name] = text
	}
	return &project{files: files}
}
