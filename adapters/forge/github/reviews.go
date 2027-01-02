package github

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/forge"
)

// reviewsQuery asks for all of a review but its texts. It is one question, so that what it answers is of
// one moment: that the pull request is approved, and by whom. Each list is of one page.
const reviewsQuery = `query($owner:String!,$name:String!,$number:Int!){repository(owner:$owner,name:$name){pullRequest(number:$number){
state createdAt closedAt headRefName author{login} reviewDecision
writers:latestOpinionatedReviews(first:100,writersOnly:true){pageInfo{hasNextPage} nodes{state submittedAt author{__typename login}}}
reviewRequests(first:100){pageInfo{hasNextPage} nodes{requestedReviewer{...who}}}
reviews(first:100){pageInfo{hasNextPage} nodes{state submittedAt commit{oid} author{__typename login}}}
timelineItems(first:100,itemTypes:[REVIEW_REQUESTED_EVENT,REVIEW_DISMISSED_EVENT,READY_FOR_REVIEW_EVENT]){pageInfo{hasNextPage} nodes{__typename
... on ReviewRequestedEvent{createdAt requestedReviewer{...who}}
... on ReviewDismissedEvent{createdAt previousReviewState review{author{__typename login}}}
... on ReadyForReviewEvent{createdAt}}}
}}}
fragment who on RequestedReviewer{__typename ... on User{login} ... on Bot{login} ... on Mannequin{login} ... on Team{slug}}`

// actor is somebody as GraphQL names them, nil for whom GitHub does not show.
type actor struct {
	Type  string `json:"__typename"`
	Login string `json:"login"`
	Slug  string `json:"slug"`
}

// asked is whom a request names. GitHub hides a team from a token that may not read the organization.
func (a *actor) asked() forge.Reviewer {
	switch {
	case a == nil:
		return forge.Reviewer{Kind: forge.ReviewerTeam}
	case a.Type == "Team":
		return forge.Reviewer{Name: a.Slug, Kind: forge.ReviewerTeam}
	}
	return a.reviewer()
}

// reviewer is who gave a review: a person without a name once the account is gone.
func (a *actor) reviewer() forge.Reviewer {
	switch {
	case a == nil:
		return forge.Reviewer{Kind: forge.ReviewerPerson}
	case a.Type == "Bot":
		return forge.Reviewer{Name: a.Login, Kind: forge.ReviewerBot}
	}
	return forge.Reviewer{Name: a.Login, Kind: forge.ReviewerPerson}
}

// listed is a list of GraphQL, of one page.
type listed[T any] struct {
	PageInfo struct {
		HasNextPage bool `json:"hasNextPage"`
	} `json:"pageInfo"`
	Nodes []T `json:"nodes"`
}

type opinionated struct {
	State       string    `json:"state"`
	SubmittedAt time.Time `json:"submittedAt"`
	Commit      struct {
		OID string `json:"oid"`
	} `json:"commit"`
	Author *actor `json:"author"`
}

type happened struct {
	Type      string    `json:"__typename"`
	CreatedAt time.Time `json:"createdAt"`
	Requested *actor    `json:"requestedReviewer"`
	Previous  string    `json:"previousReviewState"`
	// Review is the one that was dismissed.
	Review struct {
		Author *actor `json:"author"`
	} `json:"review"`
}

// answered is what GitHub answers about a pull request. A time it does not give is zero.
type answered struct {
	State       string              `json:"state"`
	CreatedAt   time.Time           `json:"createdAt"`
	ClosedAt    time.Time           `json:"closedAt"`
	HeadRefName string              `json:"headRefName"`
	Author      *actor              `json:"author"`
	Decision    string              `json:"reviewDecision"`
	Writers     listed[opinionated] `json:"writers"`
	Asked       listed[struct {
		Reviewer *actor `json:"requestedReviewer"`
	}] `json:"reviewRequests"`
	Reviews  listed[opinionated] `json:"reviews"`
	Timeline listed[happened]    `json:"timelineItems"`
}

var verdicts = map[string]forge.Verdict{"APPROVED": forge.VerdictApproved, "CHANGES_REQUESTED": forge.VerdictChanges,
	"COMMENTED": forge.VerdictCommented, "DISMISSED": forge.VerdictDismissed}

// Reviews is the review of a pull request, with the pushes to its branch where the token may read them.
func (f *Forge) Reviews(ctx context.Context, r forge.Repository, account string, number int) (forge.Reviews, error) {
	var none forge.Reviews
	if number < 1 {
		return none, failed(executors.Configuration, "there is no pull request with this number")
	}
	ctx, done, err := f.once(ctx, account)
	if err != nil {
		return none, err
	}
	defer done()
	p, err := f.question(ctx, r, account, number)
	if err != nil {
		return none, err
	}
	out, err := p.reviews()
	if err != nil {
		return none, err
	}
	out.Pushes, out.PushesUnread, err = f.pushes(ctx, r, account, p.HeadRefName)
	if err != nil {
		return none, err
	}
	return out, nil
}

// question asks GraphQL about a pull request.
func (f *Forge) question(ctx context.Context, r forge.Repository, account string, number int) (answered, error) {
	var got struct {
		Repository struct {
			PullRequest *answered `json:"pullRequest"`
		} `json:"repository"`
	}
	err := f.graph(ctx, r, account, theReviews, reviewsQuery, map[string]any{"owner": r.Owner, "name": r.Name, "number": number}, nil, &got)
	switch {
	case err != nil:
		return answered{}, err
	case got.Repository.PullRequest == nil:
		return answered{}, unseen(r, account, theReviews)
	}
	return *got.Repository.PullRequest, nil
}

// theReviews are what a question is about, in an error.
const theReviews = "the reviews"

func unseen(r forge.Repository, account, what string) error {
	return noAccount(account + " may not read " + what + " of " + r.Owner + "/" + r.Name)
}

// graph asks GraphQL about what, and reads the answer into out. One with an error in it is none, whatever it holds, but
// for the error that there is no such thing at a path which absent takes.
func (f *Forge) graph(ctx context.Context, r forge.Repository, account, what, query string, variables map[string]any, absent func(path []any) bool, out any) error {
	res, err := f.send(ctx, r, account, http.MethodPost, "/graphql", true, map[string]any{"query": query, "variables": variables})
	if err != nil {
		return err
	}
	if res.status != http.StatusOK {
		// To refused it is what it is, a read.
		return refused(r, account, http.MethodGet, res)
	}
	got := struct {
		Data   any `json:"data"`
		Errors []struct {
			Type string `json:"type"`
			Path []any  `json:"path"`
		} `json:"errors"`
	}{Data: out}
	if err := json.Unmarshal(res.content, &got); err != nil {
		return failed(executors.Network, "GitHub's answer about "+what+" cannot be read")
	}
	for _, e := range got.Errors {
		switch e.Type {
		case "NOT_FOUND":
			if absent != nil && absent(e.Path) {
				continue
			}
			return unseen(r, account, what)
		case "FORBIDDEN", "INSUFFICIENT_SCOPES":
			return unseen(r, account, what)
		case "RATE_LIMITED":
			return failed(executors.Network, "GitHub asks to wait before the next request")
		}
		return failed(executors.Network, "GitHub could not answer about "+what)
	}
	return nil
}

// reviews are the answer in the words of the port. It fails for an answer that is cut short or that
// leaves out a time.
func (p answered) reviews() (forge.Reviews, error) {
	var none forge.Reviews
	if p.Writers.PageInfo.HasNextPage || p.Asked.PageInfo.HasNextPage || p.Reviews.PageInfo.HasNextPage || p.Timeline.PageInfo.HasNextPage {
		return none, failed(executors.Validation, "the pull request has more reviews or requests than Reel reads")
	}
	open := p.State == "OPEN"
	timeless := p.CreatedAt.IsZero() || !open && p.ClosedAt.IsZero()
	out := forge.Reviews{Opened: []time.Time{p.CreatedAt}, Approved: p.approved()}
	if p.Author != nil {
		out.Author = p.Author.Login
	}
	if !open {
		out.Ended = p.ClosedAt
	}
	for _, e := range p.Timeline.Nodes {
		timeless = timeless || e.CreatedAt.IsZero()
		switch e.Type {
		case "ReviewRequestedEvent":
			out.Requests = append(out.Requests, forge.Request{Who: e.Requested.asked(), At: e.CreatedAt})
		case "ReadyForReviewEvent":
			out.Opened = append(out.Opened, e.CreatedAt)
		}
	}
	for _, a := range p.Asked.Nodes {
		out.Asked = append(out.Asked, a.Reviewer.asked())
	}
	for _, v := range p.Reviews.Nodes {
		// One that its author has not sent yet is seen by them alone.
		if v.State == "PENDING" {
			continue
		}
		timeless = timeless || v.SubmittedAt.IsZero()
		out.Reviews = append(out.Reviews, forge.Review{Who: v.Author.reviewer(), At: v.SubmittedAt, Verdict: verdicts[v.State], Commit: v.Commit.OID})
	}
	if timeless || !open && p.State != "MERGED" && p.State != "CLOSED" {
		return none, failed(executors.Network, "GitHub shows the pull request without its state or a time")
	}
	slices.SortStableFunc(out.Reviews, func(a, b forge.Review) int { return a.At.Compare(b.At) })
	slices.SortStableFunc(out.Requests, func(a, b forge.Request) int { return a.At.Compare(b.At) })
	slices.SortFunc(out.Opened, time.Time.Compare)
	return out, nil
}

// approved is since when the pull request is approved, zero when it is not. GitHub decides by the rules
// of the branch; where there are none it decides nothing, and the last words of the people who may write do.
func (p answered) approved() (since time.Time) {
	wanted := false
	for _, v := range p.Writers.Nodes {
		switch {
		case p.Decision == "" && v.Author.reviewer().Kind == forge.ReviewerBot:
		case v.State == "CHANGES_REQUESTED":
			wanted = true
		case v.State == "APPROVED" && v.SubmittedAt.After(since):
			since = v.SubmittedAt
		}
	}
	if p.Decision != "APPROVED" && (p.Decision != "" || wanted) || since.IsZero() {
		return time.Time{}
	}
	// What was in the way may have been taken back after the last approval. That of a bot was in nobody's way.
	for _, e := range p.Timeline.Nodes {
		if p.Decision == "" && e.Review.Author.reviewer().Kind == forge.ReviewerBot {
			continue
		}
		if e.Type == "ReviewDismissedEvent" && e.Previous == "CHANGES_REQUESTED" && e.CreatedAt.After(since) {
			since = e.CreatedAt
		}
	}
	return since
}

// pushes are the moves of a branch, which GitHub remembers after it is gone. unread says that the token
// may not see them, or that there are more than one page: those that are left out may be any.
func (f *Forge) pushes(ctx context.Context, r forge.Repository, account, branch string) (out []forge.Push, unread bool, err error) {
	path := "/activity?" + url.Values{"ref": {branch}, "per_page": {"100"}}.Encode()
	res, err := f.ask(ctx, r, account, http.MethodGet, path, nil)
	if err != nil {
		return nil, false, err
	}
	if res.status != http.StatusOK {
		err := refused(r, account, http.MethodGet, res)
		if executors.FailureOf(err).Kind == executors.Authentication && res.status != http.StatusUnauthorized {
			return nil, true, nil
		}
		return nil, false, err
	}
	var found []struct {
		Before string    `json:"before"`
		After  string    `json:"after"`
		At     time.Time `json:"timestamp"`
	}
	if err := json.Unmarshal(res.content, &found); err != nil {
		return nil, false, failed(executors.Network, "GitHub's answer about the pushes cannot be read")
	}
	if len(found) >= pageSize {
		return nil, true, nil
	}
	for _, a := range found {
		if a.At.IsZero() || !fullHash.MatchString(a.Before) || !fullHash.MatchString(a.After) {
			return nil, false, failed(executors.Network, "GitHub shows a push without its time or its commits")
		}
		// The making of a branch comes from no commit, its removal leads to none.
		if strings.Trim(a.Before, "0") != "" && strings.Trim(a.After, "0") != "" {
			out = append(out, forge.Push{At: a.At, Before: a.Before, After: a.After})
		}
	}
	slices.SortStableFunc(out, func(a, b forge.Push) int { return a.At.Compare(b.At) })
	return out, false, nil
}
