package gitlab

import (
	"io"
	"net/http"
	"strings"
	"testing"
)

// A project without a push rule asks for nothing. What the account may not see is no answer.
func TestSignedCommitsAreAskedOfThePushRule(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		status int
		body   string
		signed bool
		fails  string
	}{
		"never set":       {status: 200, body: `null`},
		"other rules":     {status: 200, body: `{"id":1,"reject_unsigned_commits":false,"prevent_secrets":true}`},
		"not of the plan": {status: 404, body: `{"message":"404 Not Found"}`},
		"no project":      {status: 404, body: `{"message":"404 Project Not Found"}`, fails: "does not see"},
		"set":             {status: 200, body: `{"id":1,"reject_unsigned_commits":true}`, signed: true},
		"not shown":       {status: 403, body: `{"message":"403 Forbidden"}`, fails: "not allowed"},
		"down":            {status: 503, body: ``, fails: "GitLab failed"},
		"no rule at all":  {status: 200, body: `[]`, fails: "cannot be read"},
	} {
		f, s, _ := client(t)
		s.Answer = func(w http.ResponseWriter, r *http.Request) bool {
			if !strings.HasSuffix(r.URL.Path, "/push_rule") {
				return false
			}
			w.WriteHeader(c.status)
			_, _ = io.WriteString(w, c.body)
			return true
		}
		got, err := f.Signed(ctx, repo, "ada", "main")
		if got != c.signed || (err == nil) != (c.fails == "") || err != nil && !strings.Contains(err.Error(), c.fails) {
			t.Errorf("%s: %v, %v", name, got, err)
		}
	}
}
