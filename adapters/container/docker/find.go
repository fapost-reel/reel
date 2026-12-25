package docker

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/fapost-reel/reel/domain/workspace"
)

// phpService marks Devilbox's PHP container, which holds the projects.
const phpService = "label=com.docker.compose.service=php"

// inspectFormat is what is asked of a container. Of its environment it prints MY_USER and which
// of the variables that lead a Laravel to its database are there: the values hold passwords.
const inspectFormat = `{{.Id}}{{"\t"}}{{.Name}}{{"\t"}}{{.State.Running}}{{"\t"}}{{.State.Paused}}{{"\t"}}{{.State.StartedAt}}{{"\t"}}` +
	`{{index .Config.Labels "com.docker.compose.project.working_dir"}}{{"\n"}}` +
	`{{range .Mounts}}M{{"\t"}}{{.Source}}{{"\t"}}{{.Destination}}{{"\t"}}{{.RW}}{{"\n"}}{{end}}` +
	`{{range .Config.Env}}{{$kv := split . "="}}{{if eq (index $kv 0) "MY_USER"}}U{{"\t"}}{{index $kv 1}}{{"\n"}}{{end}}` +
	`{{if eq (index $kv 0) "DB_CONNECTION" "DB_DATABASE" "DB_URL" "DATABASE_URL" "APP_ENV"}}E{{"\t"}}{{index $kv 0}}{{"\n"}}{{end}}{{end}}`

// Find gives the Devilbox whose data folder holds folder: a running one before a stopped one, then
// by name, as Jig picks it.
func (d *Docker) Find(ctx context.Context, folder string) (workspace.Container, bool, error) {
	var none workspace.Container
	if d.client() == "" {
		return none, false, nil
	}
	host, err := d.host(ctx)
	if err != nil {
		return none, false, err
	}
	out, err := d.call(ctx, command(host, "ps", "-aq", "--no-trunc", "--filter", phpService))
	if err != nil {
		return none, false, err
	}
	var found []workspace.Container
	for _, id := range strings.Fields(string(out)) {
		c, err := d.inspect(ctx, host, id)
		if err != nil {
			return none, false, err
		}
		if rel, ok := within(c.Shares(), folder); ok {
			c.Dir = path.Join(workspace.Shared, rel)
			found = append(found, c)
		}
	}
	if len(found) == 0 {
		return none, false, nil
	}
	rank := func(c workspace.Container) int {
		if c.Running {
			return 0
		}
		return 1
	}
	return slices.MinFunc(found, func(a, b workspace.Container) int {
		return cmp.Or(rank(a)-rank(b), strings.Compare(a.Name, b.Name))
	}), true, nil
}

// within gives folder as a path below share, as it is written or as it really lies.
func within(share, folder string) (string, bool) {
	if share == "" {
		return "", false
	}
	shares := []string{share}
	if real, err := filepath.EvalSymlinks(share); err == nil {
		shares = append(shares, real)
	}
	for _, share := range shares {
		if rel, err := filepath.Rel(share, folder); err == nil && filepath.IsLocal(rel) {
			return filepath.ToSlash(rel), true
		}
	}
	return "", false
}

// inspect reads one container. A paused one counts as not running: nothing can be run in it.
func (d *Docker) inspect(ctx context.Context, host, id string) (workspace.Container, error) {
	c, _, err := d.state(ctx, host, id)
	return c, err
}

// state is inspect that says too whether the container is paused, with its processes still there.
func (d *Docker) state(ctx context.Context, host, id string) (c workspace.Container, paused bool, err error) {
	out, err := d.call(ctx, command(host, "inspect", "--format", inspectFormat, id))
	if err != nil {
		return c, false, err
	}
	if c, paused, err = parse(string(out)); err != nil {
		return c, paused, err
	}
	// A folder above the very socket that is asked brings it along as well, a home folder say.
	socket := strings.TrimPrefix(host, "unix://")
	for _, m := range c.Mounts {
		if _, ok := within(m.Source, socket); ok {
			c.Socket = true
		} else if real, err := filepath.EvalSymlinks(socket); err == nil {
			_, ok = within(m.Source, real)
			c.Socket = c.Socket || ok
		}
	}
	return c, paused, nil
}

func parse(out string) (c workspace.Container, paused bool, err error) {
	unread := fmt.Errorf("docker: what Docker says of a container cannot be read: %w", workspace.ErrDockerSilent)
	lines := strings.Split(strings.ReplaceAll(out, "\r", ""), "\n")
	head := strings.Split(lines[0], "\t")
	if len(head) != 6 || !containerID.MatchString(head[0]) {
		return c, false, unread
	}
	c.ID, c.Name, c.StackDir, c.User = head[0], strings.TrimPrefix(head[1], "/"), head[5], "devilbox"
	if c.StackDir == "<no value>" {
		c.StackDir = ""
	}
	paused = head[3] == "true"
	c.Running = head[2] == "true" && !paused
	if c.Started, err = time.Parse(time.RFC3339Nano, head[4]); err != nil {
		return c, false, unread
	}
	for _, line := range lines[1:] {
		switch f := strings.Split(line, "\t"); {
		case len(f) == 2 && f[0] == "U" && f[1] != "":
			c.User = f[1]
		case len(f) == 2 && f[0] == "E":
			c.Sets = append(c.Sets, f[1])
		case len(f) == 4 && f[0] == "M":
			write, err := strconv.ParseBool(f[3])
			if err != nil {
				return c, false, unread
			}
			m := workspace.Mount{Source: onMac(f[1]), Target: f[2], Write: write}
			c.Socket = c.Socket || holdsSocket(m)
			c.Mounts = append(c.Mounts, m)
		}
	}
	if !plainUser.MatchString(c.User) {
		return c, false, errors.New("docker: MY_USER of the container is no name of a user")
	}
	return c, paused, nil
}

// onMac is a mount's source as this Mac spells it; Docker Desktop puts a folder of its own in front.
func onMac(source string) string {
	for _, prefix := range []string{"/host_mnt", "/run/desktop/mnt/host"} {
		if rest, ok := strings.CutPrefix(source, prefix); ok && strings.HasPrefix(rest, "/") {
			source = rest
		}
	}
	return path.Clean(source)
}

// holdsSocket says whether a mount brings Docker's socket along: itself, or a folder it lies in.
func holdsSocket(m workspace.Mount) bool {
	if strings.Contains(path.Base(m.Source), "docker.sock") || strings.Contains(path.Base(m.Target), "docker.sock") {
		return true
	}
	return slices.Contains([]string{"/", "/run", "/var/run", "/private/var/run"}, m.Source)
}
