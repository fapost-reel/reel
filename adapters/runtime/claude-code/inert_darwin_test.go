package claudecode

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/executors"
)

// A change of a document that no check reads ends with one line and runs no test; the same document
// named by a test runs it. The search is git's own, over the snapshot.
func TestAChangeNoCheckReadsInTheRealSandbox(t *testing.T) {
	t.Parallel()
	installed(t, "go")
	table, err := os.ReadFile(filepath.Join("..", "..", "..", ".ai", "profiles", "go", "profile.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	unread := "verify: no check reads what changed: `docs/guide/it's [1].md`"
	for name, c := range map[string]struct{ mention, want, checks, told string }{
		"unread": {"", unread, "passed", ""},
		// Each of these is one part of the pattern git is handed.
		"its name":      {`it's [1].md`, "go: tests (go test): fail", "failed", "plan: the checks run: `x_test.go` names a changed document"},
		"a folder":      {`filepath.Join("Docs", name)`, "go: tests (go test): fail", "failed", "plan: the checks run: `x_test.go` names a changed document"},
		"its extension": {`filepath.Glob("*.{txt,md}")`, "go: tests (go test): fail", "failed", "plan: the checks run: `x_test.go` names a changed document"},
		"embedded":      {"//go:embed docs", "go: tests (go test): fail", "failed", "plan: the checks run: `x_test.go` embeds files beside a changed document"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := stacking(t, map[string]string{
				".ai/profiles/go/profile.yaml": string(table),
				"go.mod":                       "module example.com/x\n\ngo 1.22\n",
				"x.go":                         "package x\n",
				"x_test.go":                    "package x\n\nimport \"testing\"\n\n/*\n" + c.mention + "\n*/\nfunc TestX(t *testing.T) { t.Fatal(\"ran\") }\n",
				"docs/guide/it's [1].md":       "one\n",
			}, "go")
			if c.mention == "//go:embed docs" {
				write(t, filepath.Join(f.request.Tree, "x_test.go"), "package x\n\nimport (\n\t\"embed\"\n\t\"testing\"\n)\n\n//go:embed docs\nvar docs embed.FS\n\nfunc TestX(t *testing.T) { t.Fatal(docs) }\n")
				git(t, f.request.Tree, "add", "-A")
				git(t, f.request.Tree, "commit", "-q", "-m", "embed")
				f.request.BaseCommit = git(t, f.request.Tree, "rev-parse", "HEAD")
			}
			f.request.Checks.Inert = true
			write(t, filepath.Join(f.request.Tree, "docs", "guide", "it's [1].md"), "two\n")

			ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
			defer cancel()
			execution := f.start(t)
			var told []string
			for event := range execution.Observe() {
				if event.Type == "checks" {
					told = append(told, event.Message)
				}
			}
			res, err := execution.Result(ctx)
			if err != nil {
				t.Fatal(err)
			}
			if res.Status != executors.Completed || artifacts.ChecksOf(res.Artifact) != c.checks || !strings.Contains(string(res.Artifact), c.want) {
				t.Fatalf("%s %+v, want checks %s with %q:\n%s", res.Status, res.Failure, c.checks, c.want, res.Artifact)
			}
			if c.told != "" && !slices.Contains(told, c.told) || c.told == "" && slices.ContainsFunc(told, func(l string) bool { return strings.HasPrefix(l, "plan:") }) {
				t.Errorf("told %q, want %q", told, c.told)
			}
			if c.told != "" && !slices.Contains(told, "plan: go: tests (go test): full (the full set)") {
				t.Errorf("the plan was not told: %q", told)
			}
		})
	}
}
