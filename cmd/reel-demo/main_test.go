package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/fapost-reel/reel/adapters/delivery/daemon"
	"github.com/fapost-reel/reel/adapters/store/files"
	"github.com/fapost-reel/reel/adapters/store/sqlite"
	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/external"
	"github.com/fapost-reel/reel/domain/journal"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/domain/process"
	"github.com/fapost-reel/reel/domain/reach"
	"github.com/fapost-reel/reel/domain/settings"
)

func reelDemo(args ...string) (int, string) {
	var out, errs bytes.Buffer
	code := run(context.Background(), args, &out, &errs)
	return code, errs.String()
}

// fakeHome gives the test a real data directory of its own, so that nothing here can reach the
// person's.
func fakeHome(t *testing.T) (home, real string) {
	t.Helper()
	home, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", home)
	real, err = sqlite.DefaultDir()
	if err != nil || !strings.HasPrefix(real, home) {
		t.Fatal(real, err)
	}
	return home, real
}

func TestRefusesTheRealDirectory(t *testing.T) {
	for _, exists := range []bool{false, true} {
		home, real := fakeHome(t)
		if exists {
			if err := os.MkdirAll(real, 0o700); err != nil {
				t.Fatal(err)
			}
		}
		link := func(name, to string) string {
			path := filepath.Join(home, name)
			if err := os.Symlink(to, path); err != nil {
				t.Fatal(err)
			}
			return path
		}
		// A data directory of its own whose database is the real one by a link.
		borrowed := filepath.Join(home, "borrowed")
		if err := os.Mkdir(borrowed, 0o700); err != nil {
			t.Fatal(err)
		}
		link("borrowed/reel.db", filepath.Join(real, "reel.db"))
		t.Chdir(home)
		for name, dir := range map[string]string{
			"itself":                real,
			"with a slash":          real + "/",
			"by a longer way":       real + "/../Reel",
			"relative":              "Library/Application Support/Reel",
			"inside it":             filepath.Join(real, "demo"),
			"another letter case":   filepath.Join(home, "library", "application support", "REEL"),
			"a link to it":          link("direct", real),
			"a link on the way":     filepath.Join(link("lib-link", filepath.Join(home, "Library")), "Application Support", "Reel"),
			"a relative link to it": link("near", "Library/Application Support/Reel"),
			"its database linked":   borrowed,
		} {
			code, why := reelDemo("--data", dir, "--delay", "0")
			if code != 1 || !strings.Contains(why, "real data directory") {
				t.Errorf("%s (there: %v): %d %q", name, exists, code, why)
			}
		}
		// Nothing was made there.
		_ = filepath.WalkDir(real, func(path string, d fs.DirEntry, err error) error {
			if err == nil && path != real {
				t.Errorf("%s was written", path)
			}
			return nil
		})
		if _, err := os.Stat(real); !exists && err == nil {
			t.Error("the real directory was made")
		}
	}
	fakeHome(t)
	if code, why := reelDemo(); code != 2 || !strings.Contains(why, "--data") {
		t.Errorf("without --data: %d %q", code, why)
	}
}

// A directory with projects of a person is refused before it is marked: a marked one leads no runs.
func TestADirectoryInUseIsNotMarked(t *testing.T) {
	home, _ := fakeHome(t)
	dir := filepath.Join(home, "used")
	store, err := sqlite.Open(context.Background(), dir)
	if err != nil {
		t.Fatal(err)
	}
	err = store.Write(context.Background(), func(tx nodes.Tx) error {
		return tx.InsertProject(nodes.Project{ID: "p", Path: home, Autopilot: nodes.Off, Reach: reach.Default,
			Parallel: settings.DefaultParallel, ChecksWait: settings.DefaultChecksWait, Depth: process.Full, Access: nodes.Closed, Conversations: nodes.OneConversation})
	})
	if err := errors.Join(err, store.Close()); err != nil {
		t.Fatal(err)
	}
	if code, why := reelDemo("--data", dir, "--delay", "0"); code != 1 || !strings.Contains(why, "has projects already") {
		t.Errorf("%d %q", code, why)
	}
	if _, err := os.Stat(filepath.Join(dir, daemon.DemoMark)); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("the directory is marked: %v", err)
	}
}

func TestDemoShowsEveryState(t *testing.T) {
	fakeHome(t)
	dir := filepath.Join(t.TempDir(), "demo")
	if code, why := reelDemo("--data", dir, "--delay", "0"); code != 0 {
		t.Fatalf("%d %s", code, why)
	}
	ctx := context.Background()
	store, err := sqlite.Open(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	states, seen := map[string]string{}, map[string]bool{}
	var texts, markup int
	err = store.Read(ctx, func(tx nodes.Tx) error {
		projects, err := tx.Projects()
		if err != nil || len(projects) != 4 {
			t.Fatalf("%d projects, %v", len(projects), err)
		}
		if projects[0].Suspended != "" || projects[1].Suspended == "" {
			t.Errorf("suspended: %q and %q", projects[0].Suspended, projects[1].Suspended)
		}
		runs, err := tx.Runs(nodes.RunFilter{})
		if err != nil {
			return err
		}
		for _, r := range runs {
			states[r.Task] = strings.TrimSpace(string(r.Mode) + " " + string(r.Status) + " " + string(r.Need))
			observations, err := tx.Observations(r.ID)
			if err != nil {
				return err
			}
			for _, o := range observations {
				seen[string(o.Availability)] = true
			}
			made, err := tx.Artifacts(r.Project, r.Task)
			if err != nil {
				return err
			}
			for _, a := range made {
				content, err := files.New(dir).Get(ctx, a.Digest)
				if err != nil {
					return err
				}
				if bytes.Contains(content, []byte("<script>")) {
					markup++
				}
			}
		}
		events, err := tx.Events(0, 0)
		for _, e := range events {
			seen[e.Type] = true
			if e.Type == "executor.text" && e.Reason != "" {
				texts++
			}
		}
		// The run that two repairs did not settle shows every way a finding stands.
		var history []string
		for _, r := range runs {
			if r.Task != "price-history" {
				continue
			}
			findings, err := nodes.CurrentFindings(tx, r)
			if err != nil {
				return err
			}
			for _, f := range findings {
				history = append(history, f.ID+" "+f.Severity+" "+string(f.Status))
			}
			made, err := tx.Decisions(r.ID)
			if err != nil {
				return err
			}
			repairs := 0
			for _, d := range made {
				if d.Kind == "repair" {
					repairs++
				}
			}
			if repairs != 2 {
				t.Errorf("%d repairs", repairs)
			}
		}
		if want := []string{"F1 P3 deferred", "F2 P1 open", "F3 P2 closed", "F4 P1 closed"}; !slices.Equal(history, want) {
			t.Errorf("findings %q, want %q", history, want)
		}
		// A design waits for the first time, long and checked; another again, after an answer; and the
		// three texts of a critical task, for the first time.
		for _, r := range runs {
			if r.Need != nodes.NeedGate {
				continue
			}
			gate, err := nodes.GateOf(tx, r.ID)
			if err != nil {
				return err
			}
			text, err := gate.Text(ctx, files.New(dir))
			if err != nil {
				return err
			}
			again := r.Task == "monthly-bill"
			design, err := files.New(dir).Get(ctx, gate.Design.Digest)
			if err != nil {
				return err
			}
			said, err := artifacts.ParseDesign(design)
			if err != nil {
				return err
			}
			if (gate.Answered != "") != again || !bytes.Contains(text, []byte("## Design check")) {
				t.Errorf("%s: answered %q", r.Task, gate.Answered)
			}
			// The first is long, has code, asks twice and settles two findings, one rejected.
			lines := bytes.Count(design, []byte("\n"))
			if r.Task == "search-orders" && (lines < 120 || !bytes.Contains(design, []byte("```")) || len(said.Questions) != 2 || len(said.Settled) != 2 || said.Settled[0].Rejected || !said.Settled[1].Rejected) {
				t.Errorf("%s: %d lines, %d questions, settled %+v", r.Task, lines, len(said.Questions), said.Settled)
			}
			// The critical one shows three texts, long enough together that a phone scrolls.
			three := artifacts.DecodeGate(text)
			if critical := r.Task == "delete-accounts"; critical != (len(three.Alternatives) > 0) {
				t.Errorf("%s: alternatives %q", r.Task, three.Alternatives)
			} else if critical && (bytes.Count(three.Specification, []byte("\n")) < 30 || !bytes.Contains(three.Specification, []byte("## Acceptance")) ||
				bytes.Count(three.Alternatives, []byte("\n")) < 20 || !bytes.Contains(design, []byte("## Acceptance")) ||
				len(said.Questions) != 2 || len(said.Settled) != 1) {
				t.Errorf("%s: %d questions, settled %+v", r.Task, len(said.Questions), said.Settled)
			}
		}
		// One stage outside Reel is over by its approval and the next one waits; another cannot be seen to end.
		for _, r := range runs {
			if r.Task != "night-theme" && r.Task != "large-print" {
				continue
			}
			read, err := nodes.ReviewsOf(tx, r.ID)
			if err != nil {
				return err
			}
			waits, err := nodes.WaitsOf(tx, r)
			if err != nil {
				return err
			}
			unread := r.Task == "large-print"
			if len(waits) != 2 || waits[0].Seq == 0 || waits[0].Open() != unread || waits[1].Open() == unread || read.Digest == "" || (read.Unread != "") != unread {
				t.Errorf("%s outside Reel: %+v, %+v", r.Task, waits, read)
			}
		}
		// One card waits for the person's word, and the board of another is not read any more.
		for _, r := range runs {
			p, err := tx.Project(r.Project)
			if err != nil {
				return err
			}
			card, _, err := nodes.CardOfRun(tx, p, r)
			if err != nil {
				return err
			}
			asks, unread := r.Task == "BOOK-12-audio-books", r.Task == "BOOK-15-gift-cards"
			if (card.Ask != nil) != asks || (card.Unread != "") != unread || unread && (card.Column != "In Progress" || !card.ByReel) {
				t.Errorf("the card of %s: %+v", r.Task, card)
			}
		}
		// A review is asked of the person at every turn it may be at.
		for _, r := range runs {
			if r.Task != "night-theme" {
				continue
			}
			p, err := tx.Project(r.Project)
			if err != nil {
				return err
			}
			asked, err := nodes.IncomingHere(tx, p)
			if err != nil {
				return err
			}
			turns := map[external.State]int{}
			for _, k := range asked.Known {
				turns[k.State]++
			}
			if want := map[external.State]int{external.New: 2, external.FollowUp: 1, external.Author: 1, "": 1, external.Done: 1}; !maps.Equal(turns, want) || asked.Channel.Unread.IsZero() {
				t.Errorf("the reviews asked of the person %v, want %v; the channel %+v", turns, want, asked.Channel)
			}
		}
		// Of the messages to the team one was sent, one waits for a yes and one may not have arrived.
		said := map[string]string{}
		for _, r := range runs {
			talk, _, err := nodes.TalkOfRun(tx, r)
			if err != nil {
				return err
			}
			for _, m := range talk.All {
				said[r.Task] += fmt.Sprintf("%s %s looked=%t replies=%d", m.Moment, m.State, m.Looked, talk.Heard.Replies)
			}
		}
		if want := map[string]string{
			"add-currency": "opened channel.sent looked=false replies=3",
			"night-theme":  "opened channel.asks looked=false replies=0",
			"large-print":  "opened channel.unknown looked=true replies=0",
		}; !maps.Equal(said, want) {
			t.Errorf("messages to the team %q, want %q", said, want)
		}
		// What can come of a conversation: a text that waits at a gate, one about a stage still at work,
		// and a talk that broke off before the next stage.
		talks := map[string]string{}
		for _, r := range runs {
			talk, err := nodes.TalkOf(tx, r.ID)
			if err != nil {
				return err
			}
			if talk.Name == "" {
				continue
			}
			made, err := tx.Nodes(r.ID)
			if err != nil {
				return err
			}
			stage := ""
			for _, n := range made {
				if n.ID == talk.Node {
					stage = n.Stage
				}
			}
			said := fmt.Sprintf("%s %s holds=%t", stage, talk.End, talk.Holds)
			if talk.Draft != "" {
				content, err := files.New(dir).Get(ctx, talk.Draft)
				if err != nil {
					return err
				}
				first, _, _ := strings.Cut(string(content), "\n")
				said += ": " + first
			}
			talks[r.Task] = said
		}
		if want := map[string]string{
			"search-orders": "design agreement holds=true: Support notes are searched too, but only for managers.",
			"rename-cart":   "implement agreement holds=true: Leave the database as it is: no table and no column is renamed.",
			"delivery-date": "implement broken off holds=true",
		}; !maps.Equal(talks, want) {
			t.Errorf("conversations %q, want %q", talks, want)
		}
		// A stage cut off twice kept what it wrote, and a pull request with red checks was left open.
		if !seen[nodes.LeftKept] || !seen[nodes.PullLeft] {
			t.Errorf("kept %t, left open %t", seen[nodes.LeftKept], seen[nodes.PullLeft])
		}
		// Of the merged runs one has two marks, one of them with a task, and one only a mark taken back.
		marks := map[string]string{}
		for _, r := range runs {
			_, list, err := nodes.DefectsOf(tx, r)
			if err != nil {
				return err
			}
			for _, m := range list {
				marks[r.Task] += fmt.Sprintf("task=%q back=%t;", m.Mending(), m.TakenBack != nil)
			}
		}
		if want := map[string]string{
			"harvest-journal-by-bed-and-by-year": `task="mend-journal" back=false;task="" back=false;`,
			"bed-map":                            `task="" back=true;`,
		}; !maps.Equal(marks, want) {
			t.Errorf("marks %q, want %q", marks, want)
		}
		// No agent of the run that did not start, so no model and no version of a runtime are told of it.
		for _, r := range runs {
			if r.Task != "seed-list" {
				continue
			}
			made, err := tx.Nodes(r.ID)
			if err != nil {
				return err
			}
			tried, err := tx.Attempts(made[len(made)-1].ID)
			if err != nil {
				return err
			}
			if len(tried) != 1 || tried[0].Model != "" || tried[0].RuntimeVersion != "" {
				t.Errorf("seed-list ran %+v", tried)
			}
		}
		if !seen[nodes.PullReady] {
			t.Error("no run waits for the answer about its merge")
		}
		var kinds []string
		for _, r := range runs {
			decisions, err := tx.Decisions(r.ID)
			if err != nil {
				return err
			}
			for _, d := range decisions {
				if d.By == journal.Autopilot {
					kinds = append(kinds, d.Kind)
				}
			}
		}
		if !slices.Contains(kinds, "answer") || !slices.Contains(kinds, "close") {
			t.Errorf("the autopilot decided %q", kinds)
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	for task, want := range map[string]string{
		"add-currency":   "manual completed",
		"rename-cart":    "stops running",
		"tax-rounding":   "stops waiting question",
		"flaky-export":   "free failed",
		"tidy-logs":      "free completed",
		"sync-stock":     "stops waiting unknown",
		"import-notes":   "stops waiting access",
		"email-bill":     "stops waiting send",
		"price-history":  "stops waiting review",
		"report-a-fault": "stops waiting verification",
		// Held by a check that is red without the change too, and one that went on from such a stop.
		"round-prices": "stops waiting verification",
		"sort-prices":  "stops running",
		// A task with no class: waiting to be agreed, gone on along its class, and without a route.
		"share-wishlist":   "manual waiting class",
		"reading-progress": "stops running",
		"card-payments":    "stops waiting class",
		"search-orders":    "stops waiting gate",
		"delivery-date":    "stops waiting discussed",
		"monthly-bill":     "stops waiting gate",
		"delete-accounts":  "stops waiting gate",
		"night-theme":      "stops completed",
		// What the page shows of a run that was cut off, and of runs after their pull request was sent.
		"water-plan":                         "free waiting unknown",
		"seed-list":                          "stops waiting access",
		"frost-alarm":                        "stops completed",
		"harvest-journal-by-bed-and-by-year": "stops completed",
		"bed-map":                            "stops completed",
		// Their cards are asked about or not read, which stops no run.
		"BOOK-12-audio-books": "stops running",
		"BOOK-15-gift-cards":  "stops running",
	} {
		if states[task] != want {
			t.Errorf("%s is %q, want %q", task, states[task], want)
		}
	}
	for _, availability := range []journal.Availability{journal.Measured, journal.Estimated, journal.Unavailable, journal.NotApplicable} {
		if !seen[string(availability)] {
			t.Errorf("no %s usage", availability)
		}
	}
	if texts == 0 || markup == 0 {
		t.Errorf("%d texts of runtimes, %d artifacts with markup", texts, markup)
	}

	// A second demo would pile its runs on the first.
	if code, why := reelDemo("--data", dir, "--delay", "0"); code != 1 || !strings.Contains(why, "empty") {
		t.Errorf("a second time: %d %q", code, why)
	}
}
