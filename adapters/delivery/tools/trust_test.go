package tools_test

import (
	"strings"
	"testing"

	"github.com/fapost-reel/reel/adapters/delivery/tools"
	"github.com/fapost-reel/reel/domain/nodes"
)

// Only a person answers: no tool of reel mcp gives the yes, and none begins a run without it.
func TestNoToolGivesTheYesOrBeginsWithoutIt(t *testing.T) {
	f := newFixture(t)
	f.must(f.root, "file_tasks", `{"tasks":[{"id":"a","title":"A","goal":"Do a."}]}`)
	if err := f.engine.SetTrust(f.ctx, f.project, "", false); err != nil {
		t.Fatal(err)
	}
	trust := func() (out nodes.Trust) {
		t.Helper()
		if err := f.store.Read(f.ctx, func(tx nodes.Tx) error {
			p, err := tx.Project(f.project)
			out = p.Trust
			return err
		}); err != nil {
			t.Fatal(err)
		}
		return out
	}
	for _, tool := range tools.All() {
		f.call(f.root, tool.Name, `{"task":"a","trust":true,"yes":true,"project":"`+f.project+`"}`)
	}
	if got := trust(); got != nodes.TrustNo {
		t.Errorf("a tool changed the answer: %q", got)
	}
	for _, name := range []string{"trust", "set_trust"} {
		if text, failed := f.call(f.root, name, `{"yes":true}`); !failed {
			t.Errorf("%s: %s", name, text)
		}
	}
	for name, args := range map[string]string{
		"start_task": `{"task":"a"}`,
		"small_fix":  `{"id":"b","title":"B","goal":"Do b."}`,
	} {
		if text, failed := f.call(f.root, name, args); !failed || !strings.Contains(text, "do not trust") {
			t.Errorf("%s: %s", name, text)
		}
	}
}
