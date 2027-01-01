package lead

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/attach"
	"github.com/fapost-reel/reel/domain/forge"
)

// ownSigned is what a person does instead of Reel where commits have to be signed.
const ownSigned = "with a signed commit: `git merge --squash <branch>`, then `git commit -S`."

// ConnectionLimits are what will not work with the forge of the folder's origin, or could not be learned of it within
// ciWithin. It asks as the account the connection goes as, and changes nothing.
func (l *Leader) ConnectionLimits(ctx context.Context, path, account string) ([]attach.Limit, error) {
	c, err := l.connectionOf(ctx, path, account)
	if err != nil {
		return nil, err
	}
	if err := l.Engine.Trusted(ctx, c.project.ID, c.path); err != nil {
		return nil, err
	}
	origin, err := l.Publisher.HasOrigin(ctx, path)
	if err != nil {
		return nil, err
	}
	const sending = "Sending the work"
	nowhere := func(why string) []attach.Limit {
		return []attach.Limit{{What: sending, Why: why + ". No run starts while the project's level is above Commit, and it is Merge until you choose another. At Commit a run goes up to its commit, and nothing leaves this Mac.",
			Way: "Add the project's repository as origin, or set the project to the level Commit once it is added."}}
	}
	if !origin {
		return nowhere("The folder has no remote named origin"), nil
	}
	asking, cancel := context.WithTimeout(ctx, ciWithin)
	defer cancel()
	switch err := l.Connector.Reachable(asking, path, c.account); {
	case errors.Is(err, forge.ErrNoRepository):
		return nowhere("Reel sends nothing to this origin: " + l.unheard(ctx, asking, path, err)), nil
	case err != nil:
		return []attach.Limit{{What: sending, Why: "Whether the server takes it is not known: " + l.unheard(ctx, asking, path, err) + ".", Unknown: true}}, nil
	}
	var out []attach.Limit
	words := l.Outbox.Words(ctx, path)
	signed, err := l.Connector.Signed(asking, path, c.account, attach.AttachBranch)
	switch {
	case signed.On:
		out = append(out, attach.Limit{What: sending, Why: words.Service + " takes only signed commits here, on a branch of Reel too, and Reel signs none.",
			Way: "Set the project to the level Commit and bring the work in yourself " + ownSigned})
	case signed.Into:
		out = append(out, attach.Limit{What: "Merging", Why: "Commits into " + signed.Base + " have to be signed, and Reel signs none, that of this connection included. " +
			words.Service + " may refuse to merge them.", Way: "Bring the work in yourself " + ownSigned})
	case err != nil:
		out = append(out, attach.Limit{What: "Merging", Why: "Whether commits have to be signed is not known: " + l.unheard(ctx, asking, path, err) + ".", Unknown: true})
	}
	switch seen := l.checksSeen(ctx, asking, path, c.account); seen.Seen {
	case CINone:
		out = append(out, attach.Limit{What: "Merging by itself", Why: fmt.Sprintf("No check ran on the newest %ss, of which Reel looked at %d. It leaves one without any check for you to merge.",
			words.Request, seen.Looked), Way: "Have your checks run on each " + words.Request + "."})
	case CIUnknown:
		out = append(out, attach.Limit{What: "Merging by itself", Why: fmt.Sprintf("Whether checks run on a %s is not known: %s. Reel leaves one without any check for you to merge.",
			words.Request, seen.Why), Unknown: true})
	}
	return out, nil
}

// unheard is why the forge of the checkout did not say what was asked of it in asking, for a sentence to go on from.
func (l *Leader) unheard(ctx, asking context.Context, root string, err error) string {
	if asking.Err() != nil {
		return l.Outbox.Words(ctx, root).Service + " did not answer in time"
	}
	return strings.TrimSuffix(string(artifacts.Redact([]byte(strings.ReplaceAll(err.Error(), "ship: ", "")))), ".")
}
