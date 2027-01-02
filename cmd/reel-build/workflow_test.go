package main

// The workflows are read as files: only the job that tags a release and the one that publishes its
// program may write, and a commit is taken for checked only where "needs" and "if" make that so.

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
	RunsOn      string            `yaml:"runs-on"`
	Outputs     map[string]string `yaml:"outputs"`
	Permissions any               `yaml:"permissions"`
	Env         map[string]string `yaml:"env"`
	Steps       []struct {
		ID   string            `yaml:"id"`
		If   string            `yaml:"if"`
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

func TestOnlyTheReleaseAndPublishJobsMayWrite(t *testing.T) {
	all := workflows(t)
	for _, file := range slices.Sorted(maps.Keys(all)) {
		w := all[file]
		// Without the key a workflow has the repository's default, which may be to write.
		if w.Permissions == nil || writes(w.Permissions) {
			t.Errorf("%s: permissions of the workflow are to be stated and to write nothing: %v", file, w.Permissions)
		}
		for name, j := range w.Jobs {
			if (file != "checks.yml" || name != "release" && name != "publish") && writes(j.Permissions) {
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
		// The job checks, where packages of npm run, fills the same cache.
		if strings.HasPrefix(s.Uses, "actions/setup-go@") && s.With["cache"] != false {
			t.Error("a job that may write is to take no cache of another:", s.With)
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

// published is the repository's variable that a person sets for the program of a release to leave CI.
const published = "vars.REEL_TRIAL_RELEASES == 'on'"

// actions are the actions a job uses, without their versions, and the commands it runs.
func actions(j workflowJob) (used, run []string) {
	for _, s := range j.Steps {
		if s.Uses != "" {
			name, _, _ := strings.Cut(s.Uses, "@")
			used = append(used, name)
		}
		if s.Run != "" {
			run = append(run, strings.TrimSpace(s.Run))
		}
	}
	return used, run
}

// The program is built from the commit the release job tagged, by a job that may only read, and nothing
// of it leaves the run while the variable is not set.
func TestTheProgramIsBuiltOfTheTaggedCommit(t *testing.T) {
	w := workflows(t)["checks.yml"]
	release := w.Jobs["release"]
	want := map[string]string{"version": "${{ steps.tag.outputs.version }}", "commit": "${{ steps.tag.outputs.commit }}"}
	if !maps.Equal(release.Outputs, want) {
		t.Error("outputs of release:", release.Outputs)
	}
	var tagging []string
	for _, s := range release.Steps {
		if s.ID == "tag" {
			tagging = append(tagging, strings.TrimSpace(s.Run))
		}
	}
	if len(tagging) != 1 || !strings.Contains(tagging[0], "reel-build tag") {
		t.Error("the step tag:", tagging)
	}

	j := w.Jobs["program"]
	if j.Needs != "release" || j.If != "needs.release.outputs.commit != ''" {
		t.Error("needs and if:", j.Needs, j.If)
	}
	// The program asks for at least the macOS it is built on.
	if j.RunsOn != "macos-26" {
		t.Error("runs on:", j.RunsOn)
	}
	if !maps.Equal(asMap(j.Permissions), map[string]any{"contents": "read"}) {
		t.Error("permissions:", j.Permissions)
	}
	used, run := actions(j)
	if !slices.Equal(used, []string{"actions/checkout", "actions/setup-node", "actions/setup-go", "actions/upload-artifact"}) || !slices.Equal(run, []string{"make program"}) {
		t.Fatal("steps:", used, run)
	}
	for _, s := range j.Steps {
		switch {
		case strings.HasPrefix(s.Uses, "actions/checkout@"):
			if s.With["ref"] != "${{ needs.release.outputs.commit }}" {
				t.Error("checkout of:", s.With["ref"])
			}
		case strings.HasPrefix(s.Uses, "actions/upload-artifact@"):
			// Anyone signed in to GitHub can download an artifact of an open repository.
			if s.If != published || s.With["name"] != "program" || s.With["path"] != "bin/release" || s.With["if-no-files-found"] != "error" || s.With["retention-days"] != 1 {
				t.Error("upload:", s.If, s.With)
			}
		}
		if s.If != "" && !strings.HasPrefix(s.Uses, "actions/upload-artifact@") {
			t.Error("a step that may be left out:", s.Uses, s.Run, s.If)
		}
	}
}

// The job that may write a release runs no code of the repository or of its packages, and makes the
// release with its files in one command.
func TestTheProgramIsPublishedOnlyWhenAPersonSaidSo(t *testing.T) {
	j, ok := workflows(t)["checks.yml"].Jobs["publish"]
	if !ok {
		t.Fatal("checks.yml has no job publish")
	}
	if needs, _ := j.Needs.([]any); !slices.Equal(needs, []any{"release", "program"}) {
		t.Error("needs:", j.Needs)
	}
	// Without a status function, "if" holds only where the needed jobs passed.
	if j.If != published {
		t.Error("if:", j.If)
	}
	if !maps.Equal(asMap(j.Permissions), map[string]any{"contents": "write"}) {
		t.Error("permissions:", j.Permissions)
	}
	used, run := actions(j)
	if !slices.Equal(used, []string{"actions/download-artifact"}) || len(run) != 1 {
		t.Fatal("steps:", used, run)
	}
	command := run[0]
	for _, want := range []string{`gh release create "v$VERSION" program/* `, "--prerelease", "--verify-tag", `--repo "$GITHUB_REPOSITORY"`} {
		if !strings.Contains(command, want) {
			t.Errorf("the command has no %q: %s", want, command)
		}
	}
	if strings.Count(command, "gh ") != 1 || strings.Contains(command, "${{") || strings.Contains(command, "npm") || strings.Contains(command, "make") {
		t.Error("command:", command)
	}
	for _, s := range j.Steps {
		if s.Run != "" && (s.Env["VERSION"] != "${{ needs.release.outputs.version }}" || s.Env["GH_TOKEN"] != "${{ github.token }}") {
			t.Error("env:", s.Env)
		}
	}
}

// The release's job is tried by hand, and that trial hands nothing out.
func TestDarwinRehearsesTheProgramAndKeepsIt(t *testing.T) {
	w := workflows(t)["darwin.yml"]
	j := w.Jobs["program"]
	used, run := actions(j)
	if j.RunsOn != "macos-26" || !slices.Equal(run, []string{"make program"}) ||
		!slices.Equal(used, []string{"actions/checkout", "actions/setup-node", "actions/setup-go"}) {
		t.Error("the job program of darwin.yml:", j.RunsOn, used, run)
	}
}
