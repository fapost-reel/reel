package github

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"slices"
	"strings"

	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/forge"
)

// signedQuery asks for the older kind of protection in the form that is shown to whoever may read.
const signedQuery = `query($owner:String!,$name:String!,$ref:String!){repository(owner:$owner,name:$name){ref(qualifiedName:$ref){refUpdateRule{requiresSignatures}}}}`

// rule is one that a ruleset has for a branch.
type rule struct {
	Type string `json:"type"`
}

// Signed asks both kinds of rules GitHub has. Of a branch that is not there only the rulesets tell.
func (f *Forge) Signed(ctx context.Context, r forge.Repository, account, branch string) (bool, error) {
	ctx, done, err := f.once(ctx, account)
	if err != nil {
		return false, err
	}
	defer done()
	res, err := f.ask(ctx, r, account, http.MethodGet, "/rules/branches/"+url.PathEscape(branch)+"?per_page=100", nil)
	if err != nil {
		return false, err
	}
	switch {
	case res.status == http.StatusOK:
		var rules []rule
		if err := json.Unmarshal(res.content, &rules); err != nil {
			return false, failed(executors.Network, "GitHub's answer about the rules of a branch cannot be read")
		}
		if slices.ContainsFunc(rules, func(r rule) bool { return r.Type == "required_signatures" }) {
			return true, nil
		}
	// A private repository of a free plan has no rules, which GitHub says with this.
	case res.status == http.StatusForbidden && strings.Contains(res.message, "Upgrade to GitHub"):
	default:
		return false, refused(r, account, http.MethodGet, res)
	}
	var got struct {
		Repository *struct {
			Ref struct {
				Rule struct {
					Signed bool `json:"requiresSignatures"`
				} `json:"refUpdateRule"`
			} `json:"ref"`
		} `json:"repository"`
	}
	const what = "the rules of a branch"
	if err := f.graph(ctx, r, account, what, signedQuery, map[string]any{"owner": r.Owner, "name": r.Name, "ref": "refs/heads/" + branch}, nil, &got); err != nil {
		return false, err
	}
	if got.Repository == nil {
		return false, unseen(r, account, what)
	}
	return got.Repository.Ref.Rule.Signed, nil
}
