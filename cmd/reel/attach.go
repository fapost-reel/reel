package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"golang.org/x/sys/unix"

	"github.com/fapost-reel/reel/adapters/delivery/daemon"
	"github.com/fapost-reel/reel/adapters/project/git"
	"github.com/fapost-reel/reel/adapters/store/sqlite"
	"github.com/fapost-reel/reel/adapters/tasks/jig"
	"github.com/fapost-reel/reel/domain/attach"
)

// moving is one `reel attach` or `reel detach`.
type moving struct {
	// detach brings Jig back; without it Reel takes its place.
	detach bool
	folder string
	// records are the data folders of the Reels of this Mac that may have the project.
	records []string
	in      io.Reader
	out     io.Writer
	// person says that somebody reads the output and types the answers. Without one nothing is made.
	person bool
}

// parseMoving reads the options of the two commands.
func parseMoving(name, data string, folders []string, stdout io.Writer) (m moving, err error) {
	if len(folders) > 1 {
		return m, wrongUsage{fmt.Sprintf("%s takes one folder", name)}
	}
	m = moving{detach: name == "detach", folder: ".", in: stdin, out: stdout, person: isTerminal(stdin) && isTerminal(stdout)}
	if len(folders) == 1 {
		m.folder = folders[0]
	}
	if m.folder, err = filepath.Abs(m.folder); err != nil {
		return m, err
	}
	if data != "" {
		data, err = filepath.Abs(data)
		m.records = []string{data}
		return m, err
	}
	stable, next, err := usualDirs(daemon.Stable)
	m.records = []string{stable, next}
	return m, err
}

// isTerminal reports whether what is read or written is a terminal; /dev/null is none.
func isTerminal(end any) bool {
	f, ok := end.(*os.File)
	if !ok {
		return false
	}
	_, err := unix.IoctlGetWinsize(int(f.Fd()), unix.TIOCGWINSZ)
	return err == nil
}

// errNoPerson ends a command that had nobody to ask.
var errNoPerson = errors.New("nothing was changed: this needs a person at a terminal, who sees what goes and says yes")

var errNo = errors.New("nothing was changed, as you said")

func (m moving) run(ctx context.Context) error {
	if err := m.free(ctx); err != nil {
		return err
	}
	open, err := tasksOpen(m.folder)
	if err != nil {
		return err
	}
	plan := git.PlanAttach
	if m.detach {
		plan = git.PlanDetach
	}
	move, err := plan(ctx, m.folder)
	// The documents of a folder without Jig are agreed to on the page, where each is shown.
	if !m.detach && errors.Is(err, attach.ErrNoJig) {
		return fmt.Errorf("%w. The page \"Connect project\" of Reel connects such a folder", err)
	}
	if err != nil {
		return err
	}
	m.show(move, open)
	if !m.detach {
		m.limits(ctx, move)
	}
	answers := bufio.NewReader(m.in)
	yes := map[string]bool{}
	for _, q := range move.Questions {
		m.say("\n%s: %s.\n", q.Path, q.What)
		diff := ""
		if q.Was != nil {
			if diff, err = git.Difference(ctx, q.Was, q.Now); err != nil {
				return err
			}
		}
		switch {
		case diff != "":
			m.say("%s\n", diff)
		case len(q.Now) == 0:
			m.say("It is empty now.\n")
		default:
			m.say("It holds now:\n%s\n", q.Now)
		}
		if m.person && !m.ask(answers, "Let it go? It stays in the project's history. [y/N] ") {
			return errNo
		}
		yes[q.ID] = m.person
	}
	if !m.person {
		return errNoPerson
	}
	if !m.ask(answers, fmt.Sprintf("\nMake the commit on the new branch %s? [y/N] ", move.Branch)) {
		return errNo
	}
	commit, err := move.Commit(ctx, yes)
	if err != nil {
		return err
	}
	m.say("\nMade: %s on the branch %s. Your folder is as it was.\nIt holds once it is merged into %s, by a pull request or here with:\n  git merge --ff-only %s\n"+
		"When %s moved on meanwhile, and the merge conflicts, remove the branch and run this again.\n", commit[:12], move.Branch, move.On, move.Branch, move.On)
	return nil
}

// free refuses a project Reel holds git off, before anything starts git there, and for detaching one
// that Reel still works on.
func (m moving) free(ctx context.Context) error {
	return connectFolder{records: m.records}.standing(ctx, m.folder, m.may)
}

// may refuses to give a project back while Reel works on it.
func (m moving) may(p sqlite.Standing) error {
	switch {
	case m.detach && p.Autopilot != "off":
		return errors.New("Reel's autopilot is on for this project. Switch it off first")
	case m.detach && len(p.Unfinished) > 0:
		return fmt.Errorf("Reel has unfinished runs here: %s. Let them end or cancel them first; a task goes over to Jig with no run under way", strings.Join(p.Unfinished, ", "))
	}
	return nil
}

// tasksOpen are the tasks Jig's files do not say are closed. A queue of another format is refused.
func tasksOpen(folder string) (open []string, err error) {
	if _, err := (jig.Tasks{}).Queue(folder); err != nil {
		return nil, err
	}
	all, err := (jig.Tasks{}).List(folder)
	for _, t := range all {
		if !slices.Contains([]string{"consolidated", "abandoned", "archived"}, t.Status) {
			open = append(open, t.ID)
		}
	}
	return open, err
}

// say writes to the person.
func (m moving) say(format string, args ...any) {
	_, _ = io.WriteString(m.out, plainText(fmt.Sprintf(format, args...)))
}

// plainText writes out everything that is no plain text: what comes from a project's files must not
// drive the person's terminal.
func plainText(text string) string {
	var b strings.Builder
	for _, r := range text {
		if r == '\n' || r == '\t' || unicode.IsPrint(r) {
			b.WriteRune(r)
			continue
		}
		b.WriteString(strings.Trim(strconv.QuoteRune(r), "'"))
	}
	return b.String()
}

// plainError is an error whose words, which may quote a file, are plain text.
func plainError(err error) error {
	if err == nil {
		return nil
	}
	return plain{err}
}

type plain struct{ error }

func (p plain) Error() string { return plainText(p.error.Error()) }
func (p plain) Unwrap() error { return p.error }

// ask is true for a yes that was typed; the end of the input is a no.
func (m moving) ask(answers *bufio.Reader, question string) bool {
	m.say("%s", question)
	line, err := answers.ReadString('\n')
	answer := strings.ToLower(strings.TrimSpace(line))
	return err == nil && (answer == "y" || answer == "yes")
}

func (m moving) show(move git.Move, open []string) {
	m.say("On %s at %s.\n\n", move.On, move.Base[:12])
	gone := map[string]int{}
	var folders, written []string
	for _, c := range move.Preview() {
		if c.Mode != "" {
			written = append(written, c.Path)
			continue
		}
		// Two folders deep says enough: .claude/skills, .ai/scripts.
		parts := strings.SplitN(c.Path, "/", 3)
		at := c.Path
		if len(parts) == 3 {
			at = parts[0] + "/" + parts[1] + "/"
		}
		if gone[at]++; gone[at] == 1 {
			folders = append(folders, at)
		}
	}
	slices.Sort(folders)
	m.say("Goes:\n")
	for _, at := range folders {
		m.say("  %s (%d)\n", at, gone[at])
	}
	if m.detach && len(written) > 12 {
		m.say("Comes back or is changed: %d files, as they were before Reel was attached.\n", len(written))
	} else {
		m.say("Is written:\n  %s\n", strings.Join(written, "\n  "))
	}
	for _, note := range move.Notes {
		m.say("%s\n", note)
	}
	// A folder that never had Jig goes over to nothing: the plan's note says how to have Jig there.
	if m.detach && move.Bare {
		return
	}
	if m.detach {
		m.say("\nKnowledge, specifications, tasks and the queue stay as they are.\n" +
			"Do not start a run or switch the autopilot on before this is merged. Afterwards start nothing here in Reel: Jig and Reel never work on one project.\n")
		m.list("Open in Jig's files; close those whose work is done", open)
		return
	}
	m.say("\nKnowledge, specifications, tasks, the queue, .ai/config.yaml and the check profiles stay as they are.\n" +
		"Once this is merged Jig stops working for everyone in the project, and whoever works on it with an agent needs Reel. That is the team's decision.\n")
	m.list("Open tasks; finish what is started in Jig before the merge, or start it anew in Reel", open)
	m.list("These files still name Jig's scripts, which will be gone", move.Mentions)
	if git.OwnHooks(m.folder) {
		m.say("Your own %s calls Jig's scripts too: take that out yourself after the merge.\n", git.OwnSettings)
	}
}

// limits says what will not work with Reel once the move is merged, as far as the folder's git knows.
func (m moving) limits(ctx context.Context, move git.Move) {
	facts, err := git.FactsOf(ctx, m.folder, move.Base, &move.Plan)
	all := facts.Limits()
	if len(all) > 0 || err != nil {
		m.say("\nWill not work here:\n")
	}
	for _, l := range all {
		m.say("  %s. %s %s\n", l.What, l.Why, l.Way)
	}
	if err != nil {
		m.say("  What else is not known: %v\n", err)
	}
}

func (m moving) list(what string, names []string) {
	if len(names) > 0 {
		m.say("%s:\n  %s\n", what, strings.Join(names, "\n  "))
	}
}
