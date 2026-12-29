package github

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/external"
	"github.com/fapost-reel/reel/domain/forge"
)

func list(nodes ...object) object {
	if nodes == nil {
		nodes = []object{}
	}
	return object{"pageInfo": object{"hasNextPage": false}, "nodes": nodes}
}

func opinion(login, state string, at int) object {
	kind := "User"
	if strings.HasSuffix(login, "[bot]") {
		kind = "Bot"
	}
	return object{"state": state, "submittedAt": minute(at), "author": object{"__typename": kind, "login": login}}
}

func reviewed(kind, login, state string, at int, commit string) object {
	return object{"state": state, "submittedAt": minute(at), "commit": object{"oid": commit}, "author": object{"__typename": kind, "login": login}}
}

func requested(at int, whom any) object {
	return object{"__typename": "ReviewRequestedEvent", "createdAt": minute(at), "requestedReviewer": whom}
}

// questioned is an open pull request with nothing on it, as GitHub answers about it.
func questioned(change func(object)) object {
	p := object{"state": "OPEN", "createdAt": minute(0), "closedAt": nil, "headRefName": "work", "author": object{"login": "author"},
		"reviewDecision": nil, "writers": list(), "reviewRequests": list(), "reviews": list(), "timelineItems": list()}
	if change != nil {
		change(p)
	}
	return p
}

// desk answers the two questions about the reviews of a pull request and nothing else.
type desk struct {
	mu        sync.Mutex
	questions http.HandlerFunc
	activity  http.HandlerFunc
	asked     []string
	query     string
}

func (d *desk) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.asked = append(d.asked, r.Method+" "+r.URL.Path)
	switch r.Method + " " + r.URL.Path {
	case "POST /graphql":
		body, _ := io.ReadAll(r.Body)
		d.query = string(body)
		d.questions(w, r)
	case "GET /repos/owner/name/activity":
		d.query += r.URL.RawQuery
		d.activity(w, r)
	default:
		answer(404, `{}`)(w, r)
	}
}

func shows(p object) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		json.NewEncoder(w).Encode(object{"data": object{"repository": object{"pullRequest": p}}})
	}
}

func about(t *testing.T, d *desk) (forge.Reviews, error) {
	t.Helper()
	if d.activity == nil {
		d.activity = answer(200, `[]`)
	}
	f, _ := client(t, d.ServeHTTP)
	return f.Reviews(context.Background(), repo, "first", 7)
}

func at(n int) time.Time { return time.Date(2026, 12, 1, 0, n, 0, 0, time.UTC) }

// The two answers are GitHub's own about a pull request of cli/cli, read on 2026-12-27, with other names.
func TestARecordedPullRequestIsReadWhole(t *testing.T) {
	t.Parallel()
	file := func(name string) http.HandlerFunc {
		content, err := os.ReadFile("testdata/" + name)
		if err != nil {
			t.Fatal(err)
		}
		return answer(200, string(content))
	}
	d := &desk{questions: file("reviews.json"), activity: file("activity.json")}
	got, err := about(t, d)
	if err != nil {
		t.Fatal(err)
	}
	if got.Author != "author" || got.Ended.IsZero() || got.PushesUnread || len(got.Reviews) != 12 || len(got.Requests) != 5 {
		t.Errorf("%+v", got)
	}
	// The making and the removal of the branch are no pushes.
	if len(got.Pushes) != 5 || !slices.IsSortedFunc(got.Pushes, func(a, b forge.Push) int { return a.At.Compare(b.At) }) {
		t.Errorf("pushes: %+v", got.Pushes)
	}
	rounds := external.RoundsOf(got, nil)
	alice := forge.Reviewer{Name: "alice", Kind: forge.ReviewerPerson}
	i := slices.IndexFunc(rounds.Reviewers, func(r external.Reviewed) bool { return r.Who == alice })
	if i < 0 || rounds.Reviewers[i].Count != 3 || rounds.Pull.Count != 3 {
		t.Fatalf("%+v", rounds)
	}
	// Forced over between her first two reviews: the round is not lost, and the wait is the push's.
	if second := rounds.Reviewers[i].Rounds[1].Review; second.From.Format(time.TimeOnly) != "16:27:47" || second.To.Format(time.TimeOnly) != "16:41:36" {
		t.Errorf("the second wait: %+v", second)
	}
	if !slices.Equal(got.Asked, []forge.Reviewer{{Name: "bob", Kind: forge.ReviewerPerson}}) {
		t.Errorf("asked: %+v", got.Asked)
	}
}

func TestWhenAPullRequestIsApproved(t *testing.T) {
	t.Parallel()
	dismissed := func(at int, was string) object {
		return object{"__typename": "ReviewDismissedEvent", "createdAt": minute(at), "previousReviewState": was}
	}
	// whose is the same of a review by somebody of that kind.
	whose := func(kind string, one object) object {
		one["review"] = object{"author": object{"__typename": kind, "login": "somebody"}}
		return one
	}
	for name, c := range map[string]struct {
		decision any
		writers  []object
		timeline []object
		reviews  []object
		want     int // the minute, 0 for not approved
	}{
		"GitHub says so":                               {decision: "APPROVED", writers: []object{opinion("alice", "APPROVED", 20)}, want: 20},
		"the last of two":                              {decision: "APPROVED", writers: []object{opinion("alice", "APPROVED", 30), opinion("bob", "APPROVED", 20)}, want: 30},
		"one more is needed":                           {decision: "REVIEW_REQUIRED", writers: []object{opinion("alice", "APPROVED", 20)}},
		"changes are wanted":                           {decision: "CHANGES_REQUESTED", writers: []object{opinion("alice", "APPROVED", 20), opinion("bob", "CHANGES_REQUESTED", 30)}},
		"no rule, and a writer approved":               {writers: []object{opinion("alice", "APPROVED", 20)}, want: 20},
		"no rule, and another wants changes":           {writers: []object{opinion("alice", "APPROVED", 20), opinion("bob", "CHANGES_REQUESTED", 10)}},
		"no rule, and only somebody else approved":     {reviews: []object{reviewed("User", "stranger", "APPROVED", 20, head)}},
		"no rule and nobody":                           {},
		"no rule, and only a bot approved":             {writers: []object{opinion("review[bot]", "APPROVED", 20)}},
		"no rule, and a bot wants changes":             {writers: []object{opinion("alice", "APPROVED", 20), opinion("review[bot]", "CHANGES_REQUESTED", 30)}, want: 20},
		"no rule, and a bot approved later":            {writers: []object{opinion("alice", "APPROVED", 20), opinion("review[bot]", "APPROVED", 30)}, want: 20},
		"GitHub counts the approval of a bot":          {decision: "APPROVED", writers: []object{opinion("review[bot]", "APPROVED", 20)}, want: 20},
		"the demand was dismissed after the approval":  {decision: "APPROVED", writers: []object{opinion("alice", "APPROVED", 20), opinion("bob", "DISMISSED", 10)}, timeline: []object{dismissed(40, "CHANGES_REQUESTED")}, want: 40},
		"a dismissed comment moves nothing":            {decision: "APPROVED", writers: []object{opinion("alice", "APPROVED", 20)}, timeline: []object{dismissed(40, "COMMENTED")}, want: 20},
		"no rule, and a bot's demand was dismissed":    {writers: []object{opinion("alice", "APPROVED", 20)}, timeline: []object{whose("Bot", dismissed(40, "CHANGES_REQUESTED"))}, want: 20},
		"no rule, and a person's demand was dismissed": {writers: []object{opinion("alice", "APPROVED", 20)}, timeline: []object{whose("User", dismissed(40, "CHANGES_REQUESTED"))}, want: 40},
		"GitHub waited for a bot":                      {decision: "APPROVED", writers: []object{opinion("alice", "APPROVED", 20)}, timeline: []object{whose("Bot", dismissed(40, "CHANGES_REQUESTED"))}, want: 40},
		"GitHub says so and shows no approval":         {decision: "APPROVED", timeline: []object{dismissed(40, "CHANGES_REQUESTED")}},
		"a word nobody knows":                          {decision: "SOMEDAY", writers: []object{opinion("alice", "APPROVED", 20)}},
	} {
		t.Run(name, func(t *testing.T) {
			got, err := about(t, &desk{questions: shows(questioned(func(p object) {
				p["reviewDecision"], p["writers"], p["timelineItems"], p["reviews"] = c.decision, list(c.writers...), list(c.timeline...), list(c.reviews...)
			}))})
			want := time.Time{}
			if c.want > 0 {
				want = at(c.want)
			}
			if err != nil || !got.Approved.Equal(want) {
				t.Errorf("%v %v, want %v", got.Approved, err, want)
			}
		})
	}
}

func TestAListThatIsCutShortIsNoList(t *testing.T) {
	t.Parallel()
	for _, name := range []string{"writers", "reviewRequests", "reviews", "timelineItems"} {
		_, err := about(t, &desk{questions: shows(questioned(func(p object) {
			p[name].(object)["pageInfo"] = object{"hasNextPage": true}
		}))})
		if err == nil || executors.FailureOf(err).Kind != executors.Validation {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestPushesThatCannotBeReadLeaveTheRest(t *testing.T) {
	t.Parallel()
	hash := func(n int) string { return strings.Repeat(string(rune('a'+n%6)), 40) }
	var full []object
	for i := range pageSize {
		full = append(full, object{"before": hash(i), "after": hash(i + 1), "timestamp": minute(i), "activity_type": "push"})
	}
	many, _ := json.Marshal(full)
	limited := func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-RateLimit-Remaining", "0")
		answer(403, `{"message":"API rate limit exceeded"}`)(w, r)
	}
	one := questioned(func(p object) { p["reviews"] = list(reviewed("User", "alice", "COMMENTED", 5, head)) })
	for name, c := range map[string]struct {
		activity     http.HandlerFunc
		unread, fail bool
	}{
		"closed to the token":                  {activity: answer(403, `{"message":"Resource not accessible by personal access token"}`), unread: true},
		"not there":                            {activity: answer(404, `{"message":"Not Found"}`), unread: true},
		"as many as a page holds":              {activity: answer(200, string(many)), unread: true},
		"a push with no time":                  {activity: answer(200, `[{"before":"`+hash(0)+`","after":"`+hash(1)+`","activity_type":"push"}]`), fail: true},
		"GitHub asks to wait":                  {activity: limited, fail: true},
		"GitHub is down":                       {activity: answer(502, `<html>`), fail: true},
		"one, and what is no move of a branch": {activity: answer(200, `[{"before":"`+hash(0)+`","after":"`+strings.Repeat("0", 40)+`","timestamp":"`+minute(9)+`","activity_type":"branch_deletion"},{"before":"`+hash(0)+`","after":"`+hash(1)+`","timestamp":"`+minute(8)+`","activity_type":"force_push"}]`)},
	} {
		got, err := about(t, &desk{questions: shows(one), activity: c.activity})
		switch {
		case c.fail:
			if err == nil {
				t.Errorf("%s: %+v", name, got)
			}
		case err != nil || got.PushesUnread != c.unread || len(got.Reviews) != 1:
			t.Errorf("%s: %+v %v", name, got, err)
		case c.unread != (len(got.Pushes) == 0):
			t.Errorf("%s: %d pushes", name, len(got.Pushes))
		}
	}
}

func TestAnAnswerThatShowsNoPullRequestIsAFailure(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		answer http.HandlerFunc
		kind   executors.ErrorKind
	}{
		"an error beside the data":   {answer(200, `{"data":{"repository":{"pullRequest":{"state":"OPEN","reviewDecision":null}}},"errors":[{"type":"FORBIDDEN","message":"Resource not accessible"}]}`), executors.Authentication},
		"not found":                  {answer(200, `{"data":{"repository":null},"errors":[{"type":"NOT_FOUND","message":"Could not resolve"}]}`), executors.Authentication},
		"asked to wait":              {answer(200, `{"errors":[{"type":"RATE_LIMITED","message":"API rate limit exceeded"}]}`), executors.Network},
		"its own fault":              {answer(200, `{"data":null,"errors":[{"message":"Something went wrong"}]}`), executors.Network},
		"nothing":                    {answer(200, `{"data":{"repository":{"pullRequest":null}}}`), executors.Authentication},
		"no JSON":                    {answer(200, `<html>`), executors.Network},
		"a state it has no word for": {shows(questioned(func(p object) { p["state"] = "LOCKED" })), executors.Network},
		"ended with no time":         {shows(questioned(func(p object) { p["state"] = "MERGED" })), executors.Network},
		"a review with no time": {shows(questioned(func(p object) {
			p["reviews"] = list(object{"state": "APPROVED", "submittedAt": nil, "author": object{"__typename": "User", "login": "alice"}})
		})), executors.Network},
		"a login that is not signed in": {answer(401, `{"message":"Bad credentials"}`), executors.Authentication},
		"down":                          {answer(502, `<html>`), executors.Network},
		"cut off":                       {func(http.ResponseWriter, *http.Request) { panic(http.ErrAbortHandler) }, executors.Network},
	} {
		_, err := about(t, &desk{questions: c.answer})
		if err == nil || executors.FailureOf(err).Kind != c.kind {
			t.Errorf("%s: %v", name, err)
			continue
		}
		// It only reads, so nothing can have taken effect.
		if errors.Is(err, forge.ErrUnknown) {
			t.Errorf("%s: the outcome is called unknown", name)
		}
		if strings.Contains(err.Error(), "first-token") {
			t.Errorf("%s: the token is in %v", name, err)
		}
	}
}

func TestWhoIsAskedAndWhatTheySaid(t *testing.T) {
	t.Parallel()
	user, bot, team := object{"__typename": "User", "login": "same"}, object{"__typename": "Bot", "login": "same"}, object{"__typename": "Team", "slug": "same"}
	got, err := about(t, &desk{questions: shows(questioned(func(p object) {
		p["timelineItems"] = list(requested(1, user), requested(2, bot), requested(3, team), requested(4, nil), object{"__typename": "ReadyForReviewEvent", "createdAt": minute(5)})
		p["reviewRequests"] = list(object{"requestedReviewer": user}, object{"requestedReviewer": nil})
		p["reviews"] = list(reviewed("User", "same", "HALF_APPROVED", 6, head), reviewed("Bot", "same", "APPROVED", 7, head), reviewed("User", "same", "PENDING", 8, head),
			object{"state": "DISMISSED", "submittedAt": minute(9), "commit": nil, "author": nil})
	}))})
	if err != nil {
		t.Fatal(err)
	}
	same := func(k forge.ReviewerKind) forge.Reviewer { return forge.Reviewer{Name: "same", Kind: k} }
	hidden := forge.Reviewer{Kind: forge.ReviewerTeam}
	if want := []forge.Request{{Who: same(forge.ReviewerPerson), At: at(1)}, {Who: same(forge.ReviewerBot), At: at(2)}, {Who: same(forge.ReviewerTeam), At: at(3)}, {Who: hidden, At: at(4)}}; !slices.Equal(got.Requests, want) {
		t.Errorf("requests: %+v", got.Requests)
	}
	if want := []forge.Reviewer{same(forge.ReviewerPerson), hidden}; !slices.Equal(got.Asked, want) {
		t.Errorf("asked: %+v", got.Asked)
	}
	if want := []forge.Review{
		{Who: same(forge.ReviewerPerson), At: at(6), Commit: head}, {Who: same(forge.ReviewerBot), At: at(7), Verdict: forge.VerdictApproved, Commit: head},
		{Who: forge.Reviewer{Kind: forge.ReviewerPerson}, At: at(9), Verdict: forge.VerdictDismissed},
	}; !slices.Equal(got.Reviews, want) {
		t.Errorf("reviews: %+v", got.Reviews)
	}
	if want := []time.Time{at(0), at(5)}; !slices.Equal(got.Opened, want) {
		t.Errorf("opened: %v", got.Opened)
	}
}

func TestReviewsAreOnlyReadAndNoTextOfThemIsAskedFor(t *testing.T) {
	t.Parallel()
	d := &desk{questions: shows(questioned(nil))}
	if _, err := about(t, d); err != nil {
		t.Fatal(err)
	}
	if want := []string{"POST /graphql", "GET /repos/owner/name/activity"}; !slices.Equal(d.asked, want) {
		t.Errorf("asked %q", d.asked)
	}
	if strings.Contains(d.query, "mutation") || strings.Contains(strings.ToLower(d.query), "body") || !strings.Contains(d.query, "ref=work") {
		t.Errorf("the questions: %s", d.query)
	}
}
