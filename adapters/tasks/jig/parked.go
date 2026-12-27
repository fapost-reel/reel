package jig

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/fapost-reel/reel/domain/nodes"
)

// staging is what tells where a task waits on Jig's staging flow: the branches, and how the pull
// requests stood when Jig's housekeeping last asked the forge.
type staging struct {
	branch, base string
	// at is the state of a pull request by its branch and the one it goes into, url by its address.
	at  map[[2]string]string
	url map[string]pullSeen
}

type pullSeen struct{ into, state string }

// stagingOf reads it, nil for a project on another flow or one that names no staging branch. The flow is the
// team's, so the default branch says it. Where git cannot be asked the queue is shown all the same, without the two
// places of this flow.
func stagingOf(root string) (*staging, error) {
	ctx, stop := context.WithTimeout(context.Background(), 2*time.Second)
	defer stop()
	config, err := teamConfig(ctx, root)
	if err != nil {
		return nil, nil
	}
	s := &staging{branch: config.Value("git.staging_branch"), base: config.Value("git.base_branch"), at: map[[2]string]string{}, url: map[string]pullSeen{}}
	if s.base == "" {
		s.base = "main"
	}
	if config.Value("git.flow") != "staging" || s.branch == "" || s.branch == s.base {
		return nil, nil
	}
	cache, err := os.ReadFile(filepath.Join(root, ".ai", "runtime", "forge-cache"))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	for line := range strings.SplitSeq(string(cache), "\n") {
		f := strings.Split(line, "\t")
		if len(f) < 3 || strings.HasPrefix(line, "#") {
			continue
		}
		// The first line of a pair counts, as in Jig.
		if key := [2]string{f[0], f[1]}; s.at[key] == "" {
			s.at[key] = f[2]
		}
		if len(f) > 6 && f[6] != "" && f[6] != "-" {
			if _, known := s.url[f[6]]; !known {
				s.url[f[6]] = pullSeen{f[1], f[2]}
			}
		}
	}
	return s, nil
}

func opened(state string) bool { return state == "open" || state == "merged" }

// parked is where the finished work of a task waits, "" where it does not. Jig also asks git whether the
// work still stands on the staging branch; here its merged pull request says so.
func (s *staging) parked(f *facts, id string) string {
	branch := f.of(id, "branch")
	set := func(key string) string { return strings.TrimPrefix(f.of(id, key), "-") }
	if s == nil || f.of(id, "status") != "ready" || branch == "" || set("park_resumed_at") != "" {
		return ""
	}
	if base := f.of(id, "base_branch"); base != "" && base != s.base {
		return ""
	}
	// On its way to the base branch it waits at staging no more.
	if opened(s.at[[2]string{branch, s.base}]) {
		return ""
	}
	if promoted := set("promote_url"); promoted != "" {
		if r, known := s.url[promoted]; !known || opened(r.state) {
			return ""
		}
	}
	state := s.at[[2]string{branch, s.branch}]
	if sent := set("pr_url"); sent != "" {
		if r, known := s.url[sent]; !known {
			state = "open"
		} else if r.into == s.branch {
			state = r.state
		}
	}
	switch state {
	case "open":
		return nodes.ParkedReview
	case "merged":
		return nodes.ParkedStaging
	}
	return ""
}
