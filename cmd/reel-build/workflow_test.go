package main

// The workflows are read as files: only the job that tags a release may write, and it takes a commit
// for checked only where "needs" and "if" make that so.

import (
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"go.yaml.in/yaml/v4"
)

type workflowJob struct {
	Name        string            `yaml:"name"`
	Needs       any               `yaml:"needs"`
	If          string            `yaml:"if"`
	Permissions any               `yaml:"permissions"`
	Env         map[string]string `yaml:"env"`
	Steps       []struct {
		Uses string            `yaml:"uses"`
		Run  string            `yaml:"run"`
		With map[string]any    `yaml:"with"`
		Env  map[string]string `yaml:"env"`
	} `yaml:"steps"`
}

type workflow struct {
	Permissions any                    `yaml:"permissions"`
	Env         map[string]string      `yaml:"env"`
	Jobs        map[string]workflowJob `yaml:"jobs"`
}

func workflows(t *testing.T) map[string]workflow {
	t.Helper()
	files, err := filepath.Glob("../../.github/workflows/*")
	if err != nil || len(files) == 0 {
		t.Fatal(files, err)
	}
	out := map[string]workflow{}
	for _, file := range files {
		raw, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		var w workflow
		if err := yaml.Unmarshal(raw, &w); err != nil {
			t.Fatal(file, err)
		}
		out[filepath.Base(file)] = w
	}
	return out
}

// writes says whether the permissions let a token write anything.
func writes(permissions any) bool {
	switch p := permissions.(type) {
	case nil:
		return false
	case string:
		return p != "read-all"
	case map[string]any:
		for _, level := range p {
			if level != "read" && level != "none" {
				return true
			}
		}
		return false
	}
	// A shape this test does not know is taken to write.
	return true
}

func TestOnlyTheReleaseJobMayWrite(t *testing.T) {
	all := workflows(t)
	for _, file := range slices.Sorted(maps.Keys(all)) {
		w := all[file]
		// Without the key a workflow has the repository's default, which may be to write.
		if w.Permissions == nil || writes(w.Permissions) {
			t.Errorf("%s: permissions of the workflow are to be stated and to write nothing: %v", file, w.Permissions)
		}
		for name, j := range w.Jobs {
			if (file != "checks.yml" || name != "release") && writes(j.Permissions) {
				t.Errorf("%s: the job %s may write: %v", file, name, j.Permissions)
			}
		}
	}
}

func TestTheReleaseJobTagsOnlyWhatTheChecksPassed(t *testing.T) {
	w := workflows(t)["checks.yml"]
	// "make stable" asks GitHub for the check by the job's name.
	if j, ok := w.Jobs[check]; !ok || j.Name != "" && j.Name != check {
		t.Error("there is no job named", check)
	}
	j, ok := w.Jobs["release"]
	if !ok {
		t.Fatal("checks.yml has no job release")
	}
	if want := map[string]any{"contents": "write", "checks": "read"}; !maps.Equal(asMap(j.Permissions), want) {
		t.Error("permissions:", j.Permissions)
	}
	if j.Needs != check {
		t.Error("needs:", j.Needs)
	}
	if j.If != "github.event_name == 'push' && github.ref == 'refs/heads/main'" {
		t.Error("if:", j.If)
	}
	history, commands, token := false, []string{}, ""
	for _, env := range []map[string]string{w.Env, j.Env} {
		if v, ok := env["GH_TOKEN"]; ok {
			token = v
		}
	}
	for _, s := range j.Steps {
		if strings.HasPrefix(s.Uses, "actions/checkout@") {
			history = s.With["fetch-depth"] == 0 && s.With["ref"] == nil
		}
		if s.Run == "" {
			continue
		}
		commands = append(commands, strings.TrimSpace(s.Run))
		if v, ok := s.Env["GH_TOKEN"]; ok {
			token = v
		}
	}
	if !history {
		t.Error("the checkout is to have the whole history of the pushed commit: fetch-depth: 0")
	}
	if want := []string{`go run ./cmd/reel-build tag --checked "$GITHUB_SHA"`}; !slices.Equal(commands, want) {
		t.Errorf("commands: %q, not %q", commands, want)
	}
	if token != "${{ github.token }}" {
		t.Error("GH_TOKEN:", token)
	}
}

func asMap(v any) map[string]any { m, _ := v.(map[string]any); return m }
