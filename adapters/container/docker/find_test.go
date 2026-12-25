package docker

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"text/template"

	"github.com/fapost-reel/reel/domain/workspace"
)

// Jig's cases of Devilbox (runenv-detect, verify-runenv): a path as Docker Desktop writes it, the
// user from MY_USER or devilbox, a project at the mount or deeper, a blank in the way.
func TestDevilboxIsFoundByTheFolderItShares(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	for name, c := range map[string]struct {
		box             func(f *fake) described
		folder          string
		found           bool
		dir, user       string
		running, socket bool
	}{
		"deeper":       {folder: "group/my app", found: true, dir: "/shared/httpd/group/my app", user: "devilbox", running: true},
		"at the mount": {folder: ".", found: true, dir: "/shared/httpd", user: "devilbox", running: true},
		"desktop's other prefix": {box: func(f *fake) described { return described{source: "/run/desktop/mnt/host" + f.share + "/", env: "web"} },
			folder: "app", found: true, dir: "/shared/httpd/app", user: "web", running: true},
		"no MY_USER":     {box: func(*fake) described { return described{env: "-"} }, folder: "app", found: true, dir: "/shared/httpd/app", user: "devilbox", running: true},
		"stopped":        {box: func(*fake) described { return described{state: "stopped"} }, folder: "app", found: true, dir: "/shared/httpd/app", user: "devilbox"},
		"paused":         {box: func(*fake) described { return described{state: "paused"} }, folder: "app", found: true, dir: "/shared/httpd/app", user: "devilbox"},
		"not at shared":  {box: func(f *fake) described { return described{target: "/home/user"} }, folder: "app"},
		"another folder": {box: func(f *fake) described { return described{source: "/somewhere/else"} }, folder: "app"},
		"the socket": {box: func(f *fake) described {
			return described{mounts: []string{"M\t/var/run/docker.sock\t/var/run/docker.sock\ttrue"}}
		},
			folder: "app", found: true, dir: "/shared/httpd/app", user: "devilbox", running: true, socket: true},
		"the socket under another name": {box: func(f *fake) described { return described{mounts: []string{"M\t/host_mnt/var/run\t/opt/host\ttrue"}} },
			folder: "app", found: true, dir: "/shared/httpd/app", user: "devilbox", running: true, socket: true},
		"a folder above the socket": {box: func(f *fake) described {
			f.set("host", "unix://"+f.dir+"/home/.docker/run/docker.sock\n")
			return described{mounts: []string{"M\t/host_mnt" + f.dir + "/home\t/opt/home\ttrue"}}
		},
			folder: "app", found: true, dir: "/shared/httpd/app", user: "devilbox", running: true, socket: true},
		"a folder above what the socket links to": {box: func(f *fake) described {
			put(f.t, filepath.Join(f.dir, "home", "run", "engine.sock"), "")
			if err := os.Symlink(filepath.Join(f.dir, "home", "run", "engine.sock"), filepath.Join(f.dir, "link.sock")); err != nil {
				f.t.Fatal(err)
			}
			f.set("host", "unix://"+f.dir+"/link.sock\n")
			return described{mounts: []string{"M\t" + f.dir + "/home\t/opt/home\tfalse"}}
		},
			folder: "app", found: true, dir: "/shared/httpd/app", user: "devilbox", running: true, socket: true},
	} {
		f := newFake(t)
		if c.box != nil {
			f.box(boxID, c.box(f))
		}
		got, found, err := f.docker().Find(ctx, filepath.Join(f.share, c.folder))
		if err != nil || found != c.found {
			t.Errorf("%s: %v %v", name, found, err)
			continue
		}
		if found && (got.Dir != c.dir || got.User != c.user || got.Running != c.running || got.Socket != c.socket || got.ID != boxID ||
			got.Shares() != f.share) {
			t.Errorf("%s: %+v", name, got)
		}
		if !f.called("ps", "-aq", "--no-trunc", "--filter", "label=com.docker.compose.service=php") {
			t.Errorf("%s: asked %q", name, f.calls())
		}
	}
}

func TestARunningDevilboxGoesBeforeAStoppedOne(t *testing.T) {
	t.Parallel()
	f := newFake(t)
	f.box(boxID, described{name: "a-php-1", state: "stopped"})
	f.box(strings.Repeat("2", 64), described{name: "c-php-1"})
	f.box(strings.Repeat("3", 64), described{name: "b-php-1"})
	got, found, err := f.docker().Find(context.Background(), filepath.Join(f.share, "app"))
	if err != nil || !found || got.Name != "b-php-1" {
		t.Errorf("%+v %v %v", got, found, err)
	}
}

func TestADockerThatIsNotThereOrDoesNotAnswer(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newFake(t)
	if _, found, err := At("", f.data, launch).Find(ctx, f.share); found || err != nil {
		t.Errorf("no client: %v %v", found, err)
	}
	f.set("down", "")
	if _, _, err := f.docker().Find(ctx, f.share); !errors.Is(err, workspace.ErrDockerSilent) {
		t.Errorf("no daemon: %v", err)
	} else if strings.Contains(err.Error(), "Cannot connect") {
		t.Errorf("what Docker said is quoted: %v", err)
	}
	other := newFake(t)
	other.set("host", "ssh://somewhere\n")
	if _, _, err := other.docker().Find(ctx, other.share); err == nil || errors.Is(err, workspace.ErrDockerSilent) {
		t.Errorf("a Docker of another machine: %v", err)
	}
	if other.called("ps") {
		t.Error("it was asked")
	}
}

// What the client is asked to print is run here as Docker runs it, over a container with secrets in
// its environment: of the environment only MY_USER comes out, and the names of what leads a Laravel to
// its database.
func TestInspectPrintsNoSecretOfTheEnvironment(t *testing.T) {
	t.Parallel()
	form, err := template.New("inspect").Funcs(template.FuncMap{"split": strings.Split}).Parse(inspectFormat)
	if err != nil {
		t.Fatal(err)
	}
	var out strings.Builder
	err = form.Execute(&out, map[string]any{
		"Id": boxID, "Name": "/box-php-1",
		"State":  map[string]any{"Running": true, "Paused": false, "StartedAt": "2026-12-25T10:00:00Z"},
		"Mounts": []map[string]any{{"Source": "/data", "Destination": workspace.Shared, "RW": true}},
		"Config": map[string]any{
			"Labels": map[string]string{"com.docker.compose.project.working_dir": "/stack"},
			"Env": []string{"MYSQL_ROOT_PASSWORD=lantern", "MY_USER=web", "MY_USERS=lantern", "TOKEN=MY_USER=lantern",
				"DB_PASSWORD=lantern", "DB_DATABASE=lantern", "DATABASE_URL=mysql://a:lantern@db/lantern", "APP_ENV=lantern"},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out.String(), "lantern") || !strings.Contains(out.String(), "U\tweb\n") {
		t.Errorf("%q", out.String())
	}
	c, _, err := parse(out.String())
	if err != nil || c.User != "web" || c.Name != "box-php-1" || c.StackDir != "/stack" || c.Shares() != "/data" || !c.Running ||
		!slices.Equal(c.Sets, []string{"DB_DATABASE", "DATABASE_URL", "APP_ENV"}) {
		t.Errorf("%+v %v", c, err)
	}
}

// A container that compose did not make has no label of its folder, and Docker prints words for that.
func TestAContainerWithoutComposeHasNoStack(t *testing.T) {
	t.Parallel()
	c, _, err := parse(boxID + "\t/box\ttrue\tfalse\t2026-12-25T10:00:00Z\t<no value>\n")
	if err != nil || c.StackDir != "" {
		t.Errorf("%q %v", c.StackDir, err)
	}
}

func TestADigestIsOfNameUserAndMounts(t *testing.T) {
	t.Parallel()
	one := workspace.Container{ID: "a", Name: "php", User: "devilbox", Mounts: []workspace.Mount{{Source: "/a", Target: "/b"}, {Source: "/c", Target: "/d", Write: true}}}
	same := one
	same.ID, same.Dir, same.Mounts = "b", "/shared/httpd/x", []workspace.Mount{one.Mounts[1], one.Mounts[0]}
	if one.Digest() != same.Digest() {
		t.Error("a new container with the same mounts is another")
	}
	for name, change := range map[string]func(c *workspace.Container){
		"name":  func(c *workspace.Container) { c.Name = "other" },
		"user":  func(c *workspace.Container) { c.User = "root" },
		"mount": func(c *workspace.Container) { c.Mounts = c.Mounts[:1] },
		"right": func(c *workspace.Container) {
			c.Mounts = []workspace.Mount{{Source: "/a", Target: "/b", Write: true}, c.Mounts[1]}
		},
	} {
		changed := one
		change(&changed)
		if changed.Digest() == one.Digest() {
			t.Errorf("another %s has the same digest", name)
		}
	}
}

// A Docker installed while Reel runs is seen without a restart of Reel.
func TestAClientInstalledLaterIsFound(t *testing.T) {
	t.Parallel()
	f := newFake(t)
	d := At("", f.data, launch)
	at := filepath.Join(f.dir, "later")
	d.places = []string{at}
	if _, found, err := d.Find(context.Background(), f.share); found || err != nil {
		t.Fatal(found, err)
	}
	if err := os.Symlink(filepath.Join(f.dir, "docker"), at); err != nil {
		t.Fatal(err)
	}
	put(t, filepath.Join(f.dir, "unused"), "")
	if d.client() != at {
		t.Errorf("the client is %q", d.client())
	}
}

// What an unreadable record says of itself goes into a run's failure: it names no folder of this Mac.
func TestABrokenRecordNamesNoPath(t *testing.T) {
	t.Parallel()
	f := newFake(t)
	d := f.docker()
	if err := os.MkdirAll(d.recordPath("attempt-1"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := d.Stop(context.Background(), "attempt-1"); !errors.Is(err, workspace.ErrAlive) || strings.Contains(err.Error(), f.data) {
		t.Errorf("%v", err)
	}
}
