package settings_test

import (
	"context"
	"encoding/json"
	"strings"
	"sync"
	"testing"

	"github.com/fapost-reel/reel/adapters/delivery/laravel/reeltest"
	"github.com/fapost-reel/reel/domain/forge"
	"github.com/fapost-reel/reel/domain/hooks"
	"github.com/fapost-reel/reel/domain/lead"
	"github.com/fapost-reel/reel/domain/nodes"
)

// main is the default branch: what it declares, and the commit it stands on.
type mainBranch struct {
	mu   sync.Mutex
	text string
}

func (m *mainBranch) Titles(context.Context, string, string) ([]string, error) { return nil, nil }

func (m *mainBranch) Fetched(context.Context, string) (string, error) { return "", nil }

func (m *mainBranch) Fresh(context.Context, string, string) (string, error) {
	return strings.Repeat("1", 40), nil
}
func (m *mainBranch) Holding(_ context.Context, root, _ string) (string, error) { return root, nil }
func (m *mainBranch) Mend(context.Context, string, string) (bool, error)        { return false, nil }
func (m *mainBranch) Since(context.Context, string, string, map[string]string) (forge.Since, error) {
	return forge.Since{}, nil
}

func (m *mainBranch) Hooks(context.Context, string, string) (hooks.Set, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	set, err := hooks.Build(hooks.Declared{Schema: 1, After: map[string][]hooks.Entry{hooks.Merged: {{Run: ".reel/hooks/a.sh", Ask: true}}}},
		[]hooks.Source{{Path: ".reel/hooks/a.sh", Mode: "100644", Content: []byte(m.text)}})
	return set, true, err
}

func (m *mainBranch) write(text string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.text = text
}

type scriptsAnswer struct {
	Error    string
	Standing bool
	Scripts  *struct {
		Found, Allowed bool
		Digest         string
		AllowedAt      *string
		Scripts        []struct {
			Path      string
			TimeoutMs int64
			Ask       bool
		}
		Files []struct{ Path, Text string }
	}
}

// The yes names the digest of the page. A text that changed since is not allowed by it.
func TestAnOldPageAllowsNothing(t *testing.T) {
	e := reeltest.New(t)
	branch := &mainBranch{text: "<script>one</script>\n"}
	d := e.Deps()
	d.Scripts = &lead.Leader{Engine: e.Engine, Bases: branch, HookFiles: branch}
	url := e.Serve(d)
	at := "/projects/" + e.Project.ID + "/settings"
	read := func() (out scriptsAnswer) {
		t.Helper()
		response, err := e.Client().Get(url + at + "/scripts")
		e.Must(err)
		defer response.Body.Close()
		e.Must(json.NewDecoder(response.Body).Decode(&out))
		if out.Scripts == nil {
			t.Fatalf("no scripts: %q", out.Error)
		}
		return out
	}
	allowed := func() (digest string) {
		e.Must(e.Store.Read(e.Ctx, func(tx nodes.Tx) error {
			p, err := tx.Project(e.Project.ID)
			digest = p.ScriptsDigest
			return err
		}))
		return digest
	}

	shown := read().Scripts
	if !shown.Found || shown.Allowed || shown.Digest == "" || len(shown.Scripts) != 1 || !shown.Scripts[0].Ask ||
		shown.Scripts[0].TimeoutMs != 600_000 || len(shown.Files) != 1 || shown.Files[0].Text != "<script>one</script>\n" {
		t.Fatalf("%+v", shown)
	}
	branch.write("two\n")
	if read().Standing {
		t.Error("a yes stands that nobody gave")
	}
	page := e.Post(at, at+"/scripts/allow", `{"digest":"`+shown.Digest+`"}`)
	if got := refusal(e, page, "action"); got == "" || allowed() != "" {
		t.Errorf("the old text was allowed: %q, %q", got, allowed())
	}
	now := read().Scripts
	e.Post(at, at+"/scripts/allow", `{"digest":"`+now.Digest+`"}`)
	if allowed() != now.Digest {
		t.Fatalf("allowed %q, not %q", allowed(), now.Digest)
	}
	if got := read().Scripts; !got.Allowed || got.AllowedAt == nil || strings.HasPrefix(*got.AllowedAt, "0001") {
		t.Errorf("%+v", got)
	}
	// The page has to be able to take back a yes to a text the branch does not hold any more.
	branch.write("three\n")
	if got := read(); !got.Standing || got.Scripts.Allowed {
		t.Errorf("%+v", got)
	}
	e.Post(at, at+"/scripts/off", `{}`)
	if allowed() != "" {
		t.Error("still allowed")
	}
}
