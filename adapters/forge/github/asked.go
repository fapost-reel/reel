package github

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/forge"
)

const (
	// searchLimit is how many results GitHub gives of one search, however many it counts.
	searchLimit = 1000
	askedFields = "number url title updatedAt headRefOid"
)

// askedPull is a pull request as the question about who is asked reads it.
type askedPull struct {
	Number  int       `json:"number"`
	URL     string    `json:"url"`
	Title   string    `json:"title"`
	Updated time.Time `json:"updatedAt"`
	Head    string    `json:"headRefOid"`
}

type searched struct {
	Count    int `json:"issueCount"`
	PageInfo struct {
		HasNextPage bool   `json:"hasNextPage"`
		EndCursor   string `json:"endCursor"`
	} `json:"pageInfo"`
	Nodes []askedPull `json:"nodes"`
}

// Asked asks for the repository together with the searches: a search in one that is not shown is just empty.
func (f *Forge) Asked(ctx context.Context, r forge.Repository, account string, numbers []int) ([]forge.Asked, error) {
	ctx, done, err := f.once(ctx, account)
	if err != nil {
		return nil, err
	}
	defer done()
	var out []forge.Asked
	open := "repo:" + r.Owner + "/" + r.Name + " is:pr is:open "
	// The words of each search that is not at its end. review-requested would find the requests to the person's teams too.
	left := map[string]string{"s0": open + "user-review-requested:@me", "s1": open + "reviewed-by:@me"}
	after := map[string]string{}
	for len(left) > 0 || len(numbers) > 0 {
		some := numbers[:min(len(numbers), pageSize)]
		numbers = numbers[len(some):]
		pulls, err := f.askedPage(ctx, r, account, left, after, some)
		if err != nil {
			return nil, err
		}
		for _, p := range pulls {
			if p.Number < 1 || !f.Owns(r, p.URL) || p.Updated.IsZero() || p.Head == "" {
				return nil, failed(executors.Network, "GitHub shows a pull request of another repository, or one without its time or its commit")
			}
			if !slices.ContainsFunc(out, func(a forge.Asked) bool { return a.Number == p.Number }) {
				out = append(out, forge.Asked{PullRequest: forge.PullRequest{URL: p.URL, Number: p.Number}, Title: p.Title,
					Mark: p.Updated.UTC().Format(time.RFC3339) + " " + p.Head})
			}
		}
	}
	return out, nil
}

// askedPage asks for the next page of each search that is left and for the numbers. It takes a search that is at its
// end out of left, and keeps in after where the others go on.
func (f *Forge) askedPage(ctx context.Context, r forge.Repository, account string, left, after map[string]string, numbers []int) (out []askedPull, err error) {
	head, body := "query($owner:String!,$name:String!", "repository(owner:$owner,name:$name){nameWithOwner"
	variables := map[string]any{"owner": r.Owner, "name": r.Name}
	for _, n := range numbers {
		body += fmt.Sprintf(" p%[1]d:pullRequest(number:%[1]d){%[2]s}", n, askedFields)
	}
	body += "}"
	for s, words := range left {
		head += fmt.Sprintf(",$%[1]s:String!,$%[1]safter:String", s)
		body += fmt.Sprintf(" %[1]s:search(query:$%[1]s,type:ISSUE,first:%[2]d,after:$%[1]safter)"+
			"{issueCount pageInfo{hasNextPage endCursor} nodes{...on PullRequest{%[3]s}}}", s, pageSize, askedFields)
		variables[s] = words
		if after[s] != "" {
			variables[s+"after"] = after[s]
		}
	}
	var got map[string]json.RawMessage
	absent := func(path []any) bool {
		return len(path) == 2 && path[0] == "repository" && slices.ContainsFunc(numbers, func(n int) bool { return path[1] == "p"+strconv.Itoa(n) })
	}
	if err := f.graph(ctx, r, account, theReviews, head+"){"+body+"}", variables, absent, &got); err != nil {
		return nil, err
	}
	unread := failed(executors.Network, "GitHub's answer about who is asked for a review cannot be read")
	var repository map[string]json.RawMessage
	var name string
	if json.Unmarshal(got["repository"], &repository) != nil || repository != nil && json.Unmarshal(repository["nameWithOwner"], &name) != nil {
		return nil, unread
	}
	switch {
	case repository == nil:
		return nil, unseen(r, account, theReviews)
	case !strings.EqualFold(name, r.Owner+"/"+r.Name):
		// The searches and the addresses go by the name it has now.
		return nil, failed(executors.Configuration, "the repository is called "+name+" now: point origin at it")
	}
	for _, n := range numbers {
		var p *askedPull
		if json.Unmarshal(repository["p"+strconv.Itoa(n)], &p) != nil {
			return nil, unread
		}
		if p != nil {
			out = append(out, *p)
		}
	}
	for s := range left {
		var page *searched
		switch {
		case json.Unmarshal(got[s], &page) != nil || page == nil:
			return nil, unread
		case page.Count > searchLimit:
			return nil, failed(executors.Validation, "more pull requests wait for the account than GitHub lists")
		case !page.PageInfo.HasNextPage:
			delete(left, s)
		case page.PageInfo.EndCursor == after[s]:
			return nil, unread
		default:
			after[s] = page.PageInfo.EndCursor
		}
		out = append(out, page.Nodes...)
	}
	return out, nil
}

// Number takes an address of a pull request or of a part of it.
func (f *Forge) Number(r forge.Repository, address string) (int, bool) {
	u, err := url.Parse(address)
	if err != nil || !f.Owns(r, address) {
		return 0, false
	}
	parts := strings.Split(u.Path, "/")
	if len(parts) < 5 || parts[3] != "pull" {
		return 0, false
	}
	n, err := strconv.ParseUint(parts[4], 10, 31)
	return int(n), err == nil && n > 0
}
