package github

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/fapost-reel/reel/domain/forge"
)

// The answers are in the form GitHub gave about fapost-reel/reel on 2027-01-01. Each kind of rule is enough by itself, a
// branch that is not there is asked about all the same, and what could not be read is never a no.
func TestSignedCommitsAreAskedOfBothKindsOfRules(t *testing.T) {
	t.Parallel()
	const none, older = `{"data":{"repository":{"ref":{"refUpdateRule":{"requiresSignatures":false}}}}}`, `{"data":{"repository":{"ref":{"refUpdateRule":{"requiresSignatures":true}}}}}`
	for name, c := range map[string]struct {
		rules, graph http.HandlerFunc
		signed       bool
		fails        string
	}{
		"no rule":            {rules: answer(200, `[]`), graph: answer(200, none)},
		"other rules":        {rules: answer(200, `[{"type":"deletion"},{"type":"pull_request","parameters":{}}]`), graph: answer(200, none)},
		"a ruleset":          {rules: answer(200, `[{"type":"deletion"},{"type":"required_signatures"}]`), graph: answer(200, none), signed: true},
		"the older kind":     {rules: answer(200, `[]`), graph: answer(200, older), signed: true},
		"no such branch":     {rules: answer(200, `[]`), graph: answer(200, `{"data":{"repository":{"ref":null}}}`)},
		"a free plan":        {rules: answer(403, `{"message":"Upgrade to GitHub Pro or make this repository public to enable this feature."}`), graph: answer(200, none)},
		"rules not shown":    {rules: answer(403, `{"message":"Resource not accessible by personal access token"}`), graph: answer(200, none), fails: "not allowed"},
		"rules unread":       {rules: answer(200, `{}`), graph: answer(200, none), fails: "cannot be read"},
		"rules down":         {rules: answer(502, ``), graph: answer(200, none), fails: "GitHub failed"},
		"the older not told": {rules: answer(200, `[]`), graph: answer(200, `{"data":{"repository":null},"errors":[{"type":"FORBIDDEN"}]}`), fails: "may not read the rules of a branch"},
		"an empty answer":    {rules: answer(200, `[]`), graph: answer(200, `{"data":{"repository":null}}`), fails: "may not read the rules of a branch"},
	} {
		t.Run(name, func(t *testing.T) {
			var ref string
			f, _ := client(t, func(w http.ResponseWriter, r *http.Request) {
				switch r.Method + " " + r.URL.EscapedPath() {
				case "GET /repos/owner/name/rules/branches/reel%2Fattach":
					c.rules(w, r)
				case "POST /graphql":
					var asked struct{ Variables map[string]string }
					if err := json.NewDecoder(r.Body).Decode(&asked); err == nil {
						ref = asked.Variables["ref"]
					}
					c.graph(w, r)
				default:
					t.Errorf("asked %s %s", r.Method, r.URL)
				}
			})
			got, err := f.Signed(context.Background(), repo, "first", "reel/attach")
			if got != c.signed || (err == nil) != (c.fails == "") || err != nil && !strings.Contains(err.Error(), c.fails) {
				t.Errorf("%v, %v", got, err)
			}
			if errors.Is(err, forge.ErrUnknown) || ref != "" && ref != "refs/heads/reel/attach" {
				t.Errorf("%v, asked about %q", err, ref)
			}
		})
	}
}
