package lead

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/attach"
	"github.com/fapost-reel/reel/domain/forge"
	"github.com/fapost-reel/reel/domain/settings"
)

// ownSigned is what a person does instead of Reel where commits have to be signed.
const ownSigned = "with a signed commit: `git merge --squash <branch>`, then `git commit -S`."

// ConnectionLimits are what will not work with the forge of the folder's origin, or could not be learned of it within
// ciWithin. It asks as the account the connection goes as, and changes nothing. connecting says that the folder is being
// connected, so that its connection has to go out too.
func (l *Leader) ConnectionLimits(ctx context.Context, path, account string, connecting bool) ([]attach.Limit, error) {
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
	level, added := ", and it is Merge until you choose another", " once it is added"
	if c.project.ID != "" {
		level, added = "", ""
	}
	nowhere := func(why, way string) []attach.Limit {
		return []attach.Limit{{What: sending, Why: why + ". No run starts while the project's level is above Commit" + level + ". At Commit a run goes up to its commit, and nothing leaves this Mac.",
			Way: way + ", or set the project to the level Commit" + added + "."}}
	}
	if !origin {
		return nowhere("The folder has no remote named origin", "Add the project's repository as origin"), nil
	}
	asking, cancel := context.WithTimeout(ctx, ciWithin)
	defer cancel()
	switch err := l.Connector.Reachable(asking, path, c.account); {
	case errors.Is(err, forge.ErrNoRepository) && asking.Err() == nil:
		return nowhere("Reel sends nothing to this origin: "+l.unheard(ctx, asking, path, err), "Point origin at a repository on GitHub or on a GitLab you are signed in to"), nil
	case err != nil:
		return []attach.Limit{{What: sending, Why: "Whether the server takes it is not known: " + l.unheard(ctx, asking, path, err) + ".", Unknown: true}}, nil
	}
	var out []attach.Limit
	words := l.Outbox.Words(ctx, path)
	run, sent, err := l.branchesOf(ctx, path)
	if !connecting {
		sent = nil
	}
	asked := sent
	if run != "" {
		asked = append([]string{run}, sent...)
	}
	signed, failed := l.Connector.Signed(asking, path, c.account, asked...)
	err = cmp.Or(err, failed)
	if slices.Contains(signed.On, attach.AttachBranch) {
		out = append(out, attach.Limit{What: "Sending this connection", Why: words.Service + " takes only signed commits on " + attach.AttachBranch + ", and Reel signs none.",
			Way: "Bring the connection in yourself " + ownSigned})
	}
	if slices.Contains(signed.On, run) {
		out = append(out, attach.Limit{What: sending, Why: words.Service + " takes only signed commits on the branches of runs, and Reel signs none.",
			Way: "Set the project to the level Commit and bring the work in yourself " + ownSigned})
	} else if signed.Into {
		none := "Reel signs none"
		if len(sent) != 0 {
			none += ", that of this connection included"
		}
		out = append(out, attach.Limit{What: "Merging", Why: "Commits into " + signed.Base + " have to be signed, and " + none + ". " +
			words.Service + " may refuse to merge them.", Way: "Bring the work in yourself " + ownSigned})
	}
	if err != nil {
		out = append(out, attach.Limit{What: "Signed commits", Why: "Whether each branch Reel works with takes its commits is not known: " + l.unheard(ctx, asking, path, err) + ".", Unknown: true})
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

// branchesOf are the branches Reel sends from the folder: one as a run would have, for a rule may name such branches by a
// pattern, and that of the connection while it is not in the default branch. The second is given beside an error too.
func (l *Leader) branchesOf(ctx context.Context, path string) (run string, connection []string, err error) {
	branch, err := l.Folder.Branch(ctx, path)
	if err != nil {
		return "", nil, err
	}
	if branch.State != attach.Connected && branch.State != attach.Pull {
		connection = []string{attach.AttachBranch}
	}
	commit := cmp.Or(branch.Origin, branch.Tip)
	if commit == "" {
		return "", connection, errors.New("the folder has no default branch of its own, where the names of Reel's branches are set")
	}
	content, _, err := l.Publisher.TeamFile(ctx, path, commit)
	if err != nil {
		return "", connection, err
	}
	team, err := settings.ParseTeam(content)
	if err != nil {
		return "", connection, err
	}
	run, err = team.Branch("task")
	return run, connection, err
}

// unheard is why the forge of the checkout did not say what was asked of it in asking, for a sentence to go on from.
func (l *Leader) unheard(ctx, asking context.Context, root string, err error) string {
	if asking.Err() != nil {
		return l.Outbox.Words(ctx, root).Service + " did not answer in time"
	}
	return strings.TrimSuffix(string(artifacts.Redact([]byte(strings.ReplaceAll(err.Error(), "ship: ", "")))), ".")
}
