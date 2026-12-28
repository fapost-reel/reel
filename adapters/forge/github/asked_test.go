package github

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/forge"
)

func node(number int) object {
	n := strconv.Itoa(number)
	return object{"number": number, "url": "https://github.com/owner/name/pull/" + n, "title": "Change " + n, "updatedAt": minute(number), "headRefOid": strings.Repeat("a", 40)}
}

func found(total int, cursor any, nodes ...object) object {
	if nodes == nil {
		nodes = []object{}
	}
	return object{"issueCount": total, "pageInfo": object{"hasNextPage": cursor != nil, "endCursor": cursor}, "nodes": nodes}
}

// question is what was asked of GraphQL.
type question struct {
	Query     string         `json:"query"`
	Variables map[string]any `json:"variables"`
}

// answers serves the answers in turn and keeps the questions.
func answers(t *testing.T, bodies ...object) (*Forge, *[]question) {
	t.Helper()
	asked := &[]question{}
	f, _ := client(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method+" "+r.URL.Path != "POST /graphql" || len(bodies) == 0 {
			answer(404, `{}`)(w, r)
			return
		}
		var q question
		content, _ := io.ReadAll(r.Body)
		if err := json.Unmarshal(content, &q); err != nil {
			t.Error(err)
		}
		*asked = append(*asked, q)
		json.NewEncoder(w).Encode(bodies[0])
		bodies = bodies[1:]
	})
	return f, asked
}

func numbersOf(list []forge.Asked) (out []int) {
	for _, a := range list {
		out = append(out, a.Number)
	}
	slices.Sort(out)
	return out
}

func whole(asks, reviewed object, numbered object) object {
	if numbered == nil {
		numbered = object{}
	}
	numbered["nameWithOwner"] = "owner/name"
	return object{"data": object{"s0": asks, "s1": reviewed, "repository": numbered}}
}

func TestWhoIsAskedByNameIsFound(t *testing.T) {
	t.Parallel()
	missing := whole(found(2, nil, node(3), node(4)), found(1, nil, node(4)), object{"p7": node(7), "p99": nil})
	missing["errors"] = []object{{"type": "NOT_FOUND", "path": []any{"repository", "p99"}, "message": "Could not resolve to a PullRequest with the number of 99."}}
	f, asked := answers(t, missing)
	got, err := f.Asked(context.Background(), repo, "first", []int{7, 99})
	// One of both searches is one, and a number that is no pull request takes nothing away.
	if err != nil || !slices.Equal(numbersOf(got), []int{3, 4, 7}) {
		t.Fatalf("%+v %v", got, err)
	}
	i := slices.IndexFunc(got, func(a forge.Asked) bool { return a.Number == 7 })
	if got[i].URL != "https://github.com/owner/name/pull/7" || got[i].Title != "Change 7" || got[i].Mark == "" || got[i].Mark == got[(i+1)%3].Mark {
		t.Errorf("%+v", got)
	}
	if len(*asked) != 1 {
		t.Fatalf("%d questions", len(*asked))
	}
	// A request to a team the person is in is what review-requested finds as well.
	said, _ := json.Marshal((*asked)[0].Variables)
	for _, want := range []string{"repo:owner/name is:pr is:open user-review-requested:@me", "repo:owner/name is:pr is:open reviewed-by:@me"} {
		if !strings.Contains(string(said), want) {
			t.Errorf("%q is not in %s", want, said)
		}
	}
	if strings.Contains(string(said), " review-requested:") || strings.Contains((*asked)[0].Query, "mutation") {
		t.Errorf("%s %s", said, (*asked)[0].Query)
	}
}

func TestEveryPageIsRead(t *testing.T) {
	t.Parallel()
	// A hundred and one numbers are two questions, and so are two pages of one search.
	var numbers []int
	first, second := object{}, object{}
	for n := 1001; n <= 1101; n++ {
		numbers = append(numbers, n)
		if n < 1101 {
			first["p"+strconv.Itoa(n)] = node(n)
		}
	}
	second["p1101"] = node(1101)
	f, asked := answers(t, whole(found(2, "next", node(1)), found(0, nil), first), object{"data": object{"s0": found(2, nil, node(2)), "repository": object{"nameWithOwner": "owner/name", "p1101": node(1101)}}})
	got, err := f.Asked(context.Background(), repo, "first", numbers)
	if err != nil || len(got) != 103 || len(*asked) != 2 {
		t.Fatalf("%d, %d questions, %v", len(got), len(*asked), err)
	}
	if said, _ := json.Marshal((*asked)[1].Variables); !strings.Contains(string(said), `"next"`) || strings.Contains((*asked)[1].Query, "s1:") {
		t.Errorf("%s %s", said, (*asked)[1].Query)
	}
}

func TestAnAnswerThatIsNotWholeIsNoList(t *testing.T) {
	t.Parallel()
	broken := func(kind string, path ...any) object {
		o := whole(found(0, nil), found(0, nil), object{"p7": nil})
		o["errors"] = []object{{"type": kind, "path": path}}
		return o
	}
	renamed := whole(found(0, nil), found(0, nil), nil)
	renamed["data"].(object)["repository"].(object)["nameWithOwner"] = "owner/other"
	strange := node(5)
	strange["url"] = "https://github.com/else/where/pull/5"
	timeless := node(5)
	delete(timeless, "updatedAt")
	for name, c := range map[string]struct {
		body object
		kind executors.ErrorKind
	}{
		"a search failed":                  {broken("SOMETHING", "s0"), executors.Network},
		"the pull request may not be read": {broken("FORBIDDEN", "repository", "p7"), executors.Authentication},
		"the repository is not shown":      {broken("NOT_FOUND", "repository"), executors.Authentication},
		"too many questions":               {broken("RATE_LIMITED"), executors.Network},
		"no search in it":                  {object{"data": object{"repository": object{"nameWithOwner": "owner/name", "p7": node(7)}}}, executors.Network},
		"no repository in it":              {object{"data": object{"s0": found(0, nil), "s1": found(0, nil), "repository": nil}}, executors.Authentication},
		"more than a search gives":         {whole(found(1001, "next", node(1)), found(0, nil), object{"p7": node(7)}), executors.Validation},
		"of another repository":            {whole(found(1, nil, strange), found(0, nil), object{"p7": node(7)}), executors.Network},
		"without a time":                   {whole(found(1, nil, timeless), found(0, nil), object{"p7": node(7)}), executors.Network},
		"renamed":                          {renamed, executors.Configuration},
		"a number that is not answered":    {whole(found(0, nil), found(0, nil), nil), executors.Network},
	} {
		f, _ := answers(t, c.body)
		got, err := f.Asked(context.Background(), repo, "first", []int{7})
		if err == nil || got != nil || executors.FailureOf(err).Kind != c.kind {
			t.Errorf("%s: %+v %v", name, got, err)
		}
	}
}

func TestTheNumberInAnAddress(t *testing.T) {
	t.Parallel()
	for address, want := range map[string]int{
		"https://github.com/owner/name/pull/7":                         7,
		"https://GitHub.com/Owner/Name/pull/7/files?w=1#diff":          7,
		"https://github.com/owner/name/pull/7#discussion_r1":           7,
		"https://github.com/other/name/pull/7":                         0,
		"https://github.com/owner/name-two/pull/7":                     0,
		"https://example.com/owner/name/pull/7":                        0,
		"https://github.com/owner/name/issues/7":                       0,
		"https://github.com/owner/name/issues/7?from=/pull/9":          0,
		"https://github.com/owner/name/pull/":                          0,
		"https://github.com/owner/name/pull/0":                         0,
		"https://github.com/owner/name/pull/-7":                        0,
		"https://github.com/owner/name/pull/99999999999":               0,
		"https://github.com/owner/name/pull/new/work":                  0,
		"https://github.com/owner/name":                                0,
		"https://example.com/?to=https://github.com/owner/name/pull/7": 0,
	} {
		if got, ok := (&Forge{}).Number(repo, address); ok != (want != 0) || ok && got != want {
			t.Errorf("%s: %d %v", address, got, ok)
		}
	}
}
