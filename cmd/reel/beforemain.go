package main

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/fapost-reel/reel/adapters/builds/local"
	"github.com/fapost-reel/reel/adapters/store/sqlite"
	"github.com/fapost-reel/reel/domain/builds"
	"github.com/fapost-reel/reel/domain/nodes"
	"github.com/fapost-reel/reel/internal/putfile"
)

// beforeMainDir holds a copy for each time this Mac left a release for main, and the script that brings back the newest. Nothing of Reel's removes one.
const beforeMainDir = "before-main"

// goBackName is the script that brings back what was copied last. It needs no Reel that works: the page is gone when a build of main
// falls over, and after a migration and work no build before it is taken by itself.
const goBackName = "go-back.sh"

const goBack = `#!/bin/sh
# Brings Reel back as it was when this Mac left %[1]s for main, on %[2]s: the program and the records.
# What Reel wrote since is not in them. It is set aside in a folder of its own, and nothing is deleted.
set -e
umask 077
cd %[3]s
from=before-main/%[6]s
# Held until all is in its place, so that no Reel starts meanwhile, at login either.
exec 3>>parent.lock 4>>reel.lock
held=0
env -u PERL5OPT perl -e 'for (3, 4) { open(my $f, ">>&=", $_) or exit 2; flock($f, 6) or exit 1 }' || held=$?
if [ "$held" = 1 ]; then
	cat >&2 <<'END'
Reel still runs, so nothing was changed. Press Ctrl+C where it runs, or stop it with:
    %[4]s login stop
END
	exit 1
elif [ "$held" != 0 ]; then
	echo "Whether Reel runs cannot be told, since perl does not work here, so nothing was changed." >&2
	exit 1
fi
# The one step that needs room comes before anything is moved.
new=$(mktemp -d ./going-back-XXXXXX)
cp -Rp "$from/reel.db" "$from/builds.json" "$from/builds/%[5]s" "$new/"
echo "$0 did not finish. Run it again." >"$new/closed"
aside=$(mktemp -d ./set-aside-XXXXXX)
mkdir "$aside/builds" "$aside/trees" "$aside/state"
for f in talks builds.json; do
	if [ -e "$f" ]; then cp -Rp "$f" "$aside/"; fi
done
# No Reel of any version starts on a builds.json it cannot read. So until the last step none meets half of this, also where the Mac
# goes off in between: one that found no records would begin anew and remove every tree.
mv "$new/closed" builds.json
sync
# The notes of a switch or a migration that was cut off would have the next start put other records back.
for f in migrating.json switching.json reel.db* main.json builds/%[5]s; do
	if [ -e "$f" ]; then mv "$f" "$aside/$f"; fi
done
# Reel removes the trees of runs its records do not know.
for f in trees/* state/*; do
	if [ -e "$f" ] && ! grep -qxF "$f" "$from/was-there"; then mv "$f" "$aside/$f"; fi
done
mv "$new/%[5]s" builds/
mv "$new/reel.db" .
sync
mv "$new/builds.json" .
rmdir "$new"
exec 3>&- 4>&-
echo "Reel is back at %[1]s. What was there is in the folders set-aside-… of $PWD, the newest being $aside"
exec %[7]s serve --data %[3]s "$@"
`

// goBackCommand is what a person types to go back, the same for every copy, so that the page can say it before there is one.
func goBackCommand(data string) string {
	return "sh " + quoted(filepath.Join(data, beforeMainDir, goBackName))
}

// quoted is the word for a shell.
func quoted(word string) string { return "'" + strings.ReplaceAll(word, "'", `'\''`) + "'" }

// holdWork has nothing begin by itself from the records in dir, a copy. By the time it is used main may have sent and merged what they
// call unfinished or do not know at all, and the person may have said no to a merge they still await. So each project waits for the
// person's yes anew, which switches the autopilot off and holds merges, scripts and changes of files; the yes sets nothing going. That no passes
// over runs that wait for the person, so every unfinished run is paused too.
func holdWork(ctx context.Context, engine *nodes.Engine, dir string) (err error) {
	store, err := sqlite.Open(ctx, dir)
	if err != nil {
		return err
	}
	// Closed, the records are whole in their one file, which is all that the script takes.
	defer func() { err = errors.Join(err, store.Close()) }()
	e := *engine
	e.Store, e.Way = store, &nodes.WorkGate{}
	var runs []nodes.Run
	var projects []nodes.Project
	if err := store.Read(ctx, func(tx nodes.Tx) (err error) {
		if projects, err = tx.Projects(); err == nil {
			runs, err = tx.Runs(nodes.RunFilter{})
		}
		return err
	}); err != nil {
		return err
	}
	for _, r := range runs {
		if r.Status.Finished() {
			continue
		}
		// One that is being cancelled is refused, and begins nothing anyway.
		if err := e.Pause(ctx, r.ID, "This Mac went back from main: what became of this run there is not in these records."); err != nil && !errors.Is(err, nodes.ErrRefused) {
			return err
		}
	}
	for _, p := range projects {
		if p.Trust == nodes.TrustYes {
			if err := e.SetTrust(ctx, p.ID, "", false); err != nil {
				return err
			}
		}
	}
	return nil
}

// keepBeforeMain copies the records as they are and the build that runs, laid out as the data folder is, and returns where. The
// copy gets its name last, so one that is there is whole.
func keepBeforeMain(ctx context.Context, folder local.Folder, b builds.Build, now time.Time, engine *nodes.Engine) (dir string, err error) {
	program, err := folder.Program(b.Commit)
	if err != nil {
		return "", err
	}
	root := filepath.Join(folder.Data, beforeMainDir)
	if err := os.MkdirAll(root, 0o700); err != nil {
		return "", err
	}
	partial, err := os.MkdirTemp(root, ".partial-")
	if err != nil {
		return "", err
	}
	defer func() {
		if err != nil {
			_ = os.RemoveAll(partial)
		}
	}()
	if err := sqlite.CopyTo(ctx, folder.Data, partial); err != nil {
		return "", err
	}
	if err := holdWork(ctx, engine, partial); err != nil {
		return "", err
	}
	copied := local.Folder{Data: partial}
	into := copied.Dir(b.Commit)
	if err := os.MkdirAll(into, 0o700); err != nil {
		return "", err
	}
	if err := putfile.Program(program, filepath.Join(into, filepath.Base(program))); err != nil {
		return "", err
	}
	if err := local.Describe(into, b); err != nil {
		return "", err
	}
	called := short(b.Commit)
	if b.Release != nil {
		called = b.Release.Version
		if err := local.DescribeRelease(into, *b.Release); err != nil {
			return "", err
		}
	}
	if err := copied.Save(builds.State{Current: b.Commit}); err != nil {
		return "", err
	}
	stamp := now.UTC().Format("20060102T150405Z")
	dir = filepath.Join(root, stamp)
	var there strings.Builder
	for _, of := range []string{"trees", "state"} {
		entries, err := os.ReadDir(filepath.Join(folder.Data, of))
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return "", err
		}
		for _, e := range entries {
			fmt.Fprintf(&there, "%s/%s\n", of, e.Name())
		}
	}
	if err := putfile.Bytes(filepath.Join(partial, "was-there"), []byte(there.String()), 0o600); err != nil {
		return "", err
	}
	// The program of the copy is never pruned; the one among the builds is there once the script has put it back.
	own := filepath.Join(root, stamp, "builds", b.Commit, filepath.Base(program))
	script := []byte(fmt.Sprintf(goBack, called, now.Format(time.DateOnly), quoted(folder.Data), quoted(own), b.Commit, stamp,
		quoted(filepath.Join(folder.Dir(b.Commit), filepath.Base(program)))))
	if err := putfile.Bytes(filepath.Join(partial, goBackName), script, 0o700); err != nil {
		return "", err
	}
	for _, path := range []string{filepath.Join(partial, sqlite.File), partial} {
		if err := local.Sync(path); err != nil {
			return "", err
		}
	}
	if err := os.Rename(partial, dir); err != nil {
		return "", err
	}
	return dir, putfile.Bytes(filepath.Join(root, goBackName), script, 0o700)
}
