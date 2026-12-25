package runs

import (
	"cmp"
	"context"
	"slices"
	"strings"
	"unicode/utf8"

	"go.laravel.com/web"

	"github.com/fapost-reel/reel/adapters/delivery/acts"

	"github.com/fapost-reel/reel/domain/nodes"
)

// reasonLimit is how many characters the reason for dismissing a finding, or setting a refusal aside,
// takes.
const reasonLimit = acts.ReasonLimit

// Finding is a finding of review as it stands.
type Finding struct {
	ID       string `json:"id"`
	Severity string `json:"severity"`
	Status   string `json:"status"`
	// Where is the file with its line, "-" when there is none.
	Where   string `json:"where"`
	Summary string `json:"summary"`
	Reason  string `json:"reason"`
	Round   int    `json:"round"`
	// Blocks says that the work is not sent while it stands so.
	Blocks bool `json:"blocks"`
}

// loadFindings are those of the run's chain, what blocks first. A run without a reader of repairs
// records none.
func loadFindings(tx nodes.Tx, run nodes.Run) ([]Finding, error) {
	out := []Finding{}
	if !run.Route.HasReReview() {
		return out, nil
	}
	list, err := nodes.CurrentFindings(tx, run)
	for _, f := range list {
		out = append(out, Finding{
			ID: f.ID, Severity: f.Severity, Status: string(f.Status), Where: f.Where, Summary: f.Summary,
			Reason: f.Reason, Round: f.Round, Blocks: f.Blocks(),
		})
	}
	// By number already.
	slices.SortStableFunc(out, func(a, b Finding) int { return cmp.Compare(rank(a), rank(b)) })
	return out, err
}

func rank(f Finding) int {
	if f.Blocks {
		return 0
	}
	return 1
}

type dismissForm struct {
	Named
	Finding string `json:"finding"`
	Reason  string `json:"reason"`
}

// Dismiss is a person's word that a finding the run waits on is none.
func (h *Handler) Dismiss(r *web.Request) *web.Response {
	form, err := r.Bind[dismissForm]()
	if err != nil {
		return web.Fail(err)
	}
	switch reason := strings.TrimSpace(form.Reason); {
	case reason == "":
		return web.Invalid("action", "Give a reason: it goes with the finding into the "+h.request(r)+".")
	case utf8.RuneCountInString(reason) > reasonLimit:
		return web.Invalid("action", "Shorten the reason to 1000 characters.")
	}
	return h.act(r, &form.Named, "", func(ctx context.Context, run string) error {
		return h.Engine.Dismiss(ctx, run, form.Finding, form.Reason)
	})
}
