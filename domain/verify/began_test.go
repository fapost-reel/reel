package verify_test

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/fapost-reel/reel/domain/verify"
)

// The page says what runs now: each command of the checks, and nothing a tool was only asked.
func TestBegan(t *testing.T) {
	t.Parallel()
	var began []string
	told := func(command string) { began = append(began, command) }

	p := goProject(nil)
	var searched, planned []string
	p.run(t, verify.Request{Profiles: []string{"generic", "go"}, Stacks: true, Began: told,
		Tell: func(line string) { planned = append(planned, line) },
		Search: func(_ context.Context, pattern string) ([]string, error) {
			searched = append(searched, pattern)
			return nil, nil
		}})
	if want := []string{"go vet ./...", "go test ./..."}; !slices.Equal(began, want) {
		t.Errorf("told %q, want %q (asked %d commands, planned %q)", began, want, len(p.got), planned)
	}

	// A test run without the change says so; one in the copy with all of the change does not.
	began = nil
	q := proof(nil)
	q.green, q.red = passes, breaks
	q.prove(t, risks(fooTest), changedFoo, func(r *verify.Request) { r.Began = told })
	var with, without int
	for _, command := range began {
		if !strings.HasSuffix(command, ", without the change") {
			with++
		} else {
			without++
		}
	}
	if len(q.runs) != 2 || without != 1 || with != len(began)-1 {
		t.Errorf("told %q for the runs %+v", began, q.runs)
	}

	// The folder of the tree is nothing a person reads.
	began = nil
	s, changed := script()
	s.prove(t, bugs("tests/a.sh"), changed, ownOnly, func(r *verify.Request) { r.Began = told })
	if len(began) == 0 || slices.ContainsFunc(began, func(c string) bool { return strings.Contains(c, root) }) {
		t.Errorf("told %q", began)
	}
}
