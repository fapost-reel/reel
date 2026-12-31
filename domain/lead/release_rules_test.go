package lead_test

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/lead"
	"github.com/fapost-reel/reel/domain/nodes"
	releasing "github.com/fapost-reel/reel/domain/release"
)

// found is a release of 1.0.0, or with no tag a first one, of a project that has no document of its
// rules.
func found(t *testing.T, tagged bool, files releaseBase) *preparing {
	t.Helper()
	p := newPreparing(t)
	if !tagged {
		p.origin.since.Release, p.origin.since.Tag = "", releasing.Tag{}
	}
	p.files = files
	return p
}

// refusedRules is a press that is refused for the rules, with nothing made of it.
func (p *preparing) refusedRules(ask lead.ReleaseAsk, says ...string) {
	p.t.Helper()
	_, err := p.prepare(ask)
	if !errors.Is(err, lead.ErrReleaseRules) || !errors.Is(err, nodes.ErrRefused) || len(p.runs()) != 0 || len(p.trees.created) != 0 {
		p.t.Fatalf("%v, runs %d, trees %v", err, len(p.runs()), p.trees.created)
	}
	for _, word := range says {
		if !strings.Contains(err.Error(), word) {
			p.t.Errorf("%v, want it to say %q", err, word)
		}
	}
}

// A project with no document of its rules is not asked for them: Reel finds them in its files.
func TestTheRulesOfAReleaseAreFoundInTheProject(t *testing.T) {
	const workflow = ".github/workflows/release.yml"
	for name, c := range map[string]struct {
		files releaseBase
		want  artifacts.ReleaseRules
	}{
		"a person tags": {releaseBase{"VERSION": "1.0.0\n", "CHANGES.txt": "", "README.md": "Version 11.0.0\n"},
			artifacts.ReleaseRules{Number: "VERSION", Notes: "CHANGES.txt", Tag: "vX.Y.Z by a person"}},
		"a lock file holds no number": {releaseBase{"package.json": `{"version": "1.0.0"}`, "package-lock.json": `{"version": "1.0.0"}`, "go.lock": "1.0.0", "CHANGELOG.md": "## 1.0.0\n"},
			artifacts.ReleaseRules{Number: "package.json", Notes: "CHANGELOG.md", Tag: "vX.Y.Z by a person"}},
		"CI tags": {releaseBase{"VERSION": "1.0.0\n", workflow: "on:\n  push:\n    branches: [main]\njobs:\n  tag:\n    steps:\n      - run: git tag \"v$(cat VERSION)\" && git push --tags\n"},
			artifacts.ReleaseRules{Number: "VERSION", Tag: "vX.Y.Z by CI, after the merge"}},
		"GitLab tags": {releaseBase{"VERSION": "1.0.0\n", ".gitlab-ci.yml": "release:\n  script:\n    - curl --data tag_name=v1 \"$API/releases\"\n"},
			artifacts.ReleaseRules{Number: "VERSION", Tag: "vX.Y.Z by CI, after the merge"}},
		"a tag of an image and a comment are none": {releaseBase{"VERSION": "1.0.0\n",
			workflow: "# git tag is a person's\njobs:\n  build:\n    steps:\n      - run: docker tag app app:latest # then tag it\n      - run: docker build --tag app .\n      - with:\n          tag: latest\n"},
			artifacts.ReleaseRules{Number: "VERSION", Tag: "vX.Y.Z by a person"}},
		"a dependency has the same number": {releaseBase{"go.mod": "require example.com/a v1.0.0\n", "go.sum": "example.com/a v1.0.0 h1:x\n", "pnpm-lock.yaml": "a: 1.0.0\n", "CHANGELOG.md": ""},
			artifacts.ReleaseRules{Notes: "CHANGELOG.md", Tag: "vX.Y.Z by a person"}},
		"CI looks at a person's tag": {releaseBase{"VERSION": "1.0.0\n",
			workflow: "on: push\njobs:\n  publish:\n    if: startsWith(github.ref, 'refs/tags/')\n    steps:\n      - run: git tag --list\n      - if: github.ref_type == 'tag'\n        run: make publish\n"},
			artifacts.ReleaseRules{Number: "VERSION", Tag: "vX.Y.Z by a person"}},
		"the number in the tag only": {releaseBase{"CHANGELOG.md": "## 1.0.0\n"},
			artifacts.ReleaseRules{Notes: "CHANGELOG.md", Tag: "vX.Y.Z by a person"}},
	} {
		t.Run(name, func(t *testing.T) {
			p := found(t, true, c.files)
			run, err := p.prepare(lead.ReleaseAsk{})
			p.must(err)
			got := p.told(run.ID)
			if got.Rules != c.want {
				t.Errorf("%+v, want %+v", got.Rules, c.want)
			}
			written, err := releasing.ReadRules([]byte(got.Document))
			p.must(err)
			if artifacts.ReleaseRules(written) != c.want || !strings.Contains(got.Document, "As in the earlier releases and their notes") {
				t.Errorf("%s", got.Document)
			}
		})
	}
	// A first release has no number to look for, and nothing earlier to raise it by.
	p := found(t, false, releaseBase{"package.json": `{"version": "0.1.0"}`, "composer.json": `{"name": "a/b"}`, "CHANGELOG.md": ""})
	run, err := p.prepare(lead.ReleaseAsk{Answers: map[string]string{"tag": "vX.Y.Z by a person"}})
	p.must(err)
	got := p.told(run.ID)
	if got.Rules != (artifacts.ReleaseRules{Number: "package.json", Notes: "CHANGELOG.md", Tag: "vX.Y.Z by a person"}) ||
		!strings.Contains(got.Document, "A break raises the first part") {
		t.Errorf("%+v", got)
	}
}

// What can be read two ways is chosen among what was found, never guessed.
func TestWhatIsUnclearInTheRulesIsChosen(t *testing.T) {
	const workflow = ".github/workflows/release.yml"
	two := releaseBase{"VERSION": "1.0.0\n", "package.json": `{"version": "1.0.0"}`}
	p := found(t, true, two)
	p.refusedRules(lead.ReleaseAsk{}, "Which file holds the number")
	p.refusedRules(lead.ReleaseAsk{Answers: map[string]string{"number": "README.md"}}, "choose again")
	p.refusedRules(lead.ReleaseAsk{Answers: map[string]string{"number": "VERSION", "notes": "NEWS"}}, "choose again")
	run, err := p.prepare(lead.ReleaseAsk{Answers: map[string]string{"number": "package.json"}})
	p.must(err)
	if got := p.told(run.ID); got.Rules.Number != "package.json" {
		t.Errorf("%+v", got.Rules)
	}

	// A file that only mentions the number is not taken for its own.
	p = found(t, true, releaseBase{"Dockerfile": "FROM base:1.0.0\n", "CHANGELOG.md": ""})
	p.refusedRules(lead.ReleaseAsk{}, "Which file holds the number")
	if c := p.start().Choices; len(c) != 1 || c[0].Recommended != "" || !slices.Equal(c[0].Options, []lead.ReleaseOption{{Value: "", Label: "Only in the tag"}, {Value: "Dockerfile", Label: "Dockerfile"}}) {
		t.Errorf("%+v", c)
	}
	run, err = p.prepare(lead.ReleaseAsk{Answers: map[string]string{"number": ""}})
	p.must(err)
	if got := p.told(run.ID); got.Rules.Number != "" || got.Rules.Notes != "CHANGELOG.md" {
		t.Errorf("%+v", got.Rules)
	}

	p = found(t, true, releaseBase{"VERSION": "1.0.0\n", "CHANGELOG.md": "", "NEWS": ""})
	p.refusedRules(lead.ReleaseAsk{}, "Which file gets the notes")

	for name, text := range map[string]string{
		"CI sets the tag and runs on one": "on:\n  push:\n    tags: ['v*']\njobs:\n  a:\n    steps:\n      - run: gh release create \"$GITHUB_REF_NAME\"\n",
		"CI releases what a tag began":    "on: push\njobs:\n  a:\n    if: startsWith(github.ref, 'refs/tags/')\n    steps:\n      - run: gh release create \"$GITHUB_REF_NAME\"\n",
		"a workflow cannot be read":       "unreadable",
		"another one cannot be read":      "jobs:\n  a:\n    steps:\n      - run: git tag v1\n",
	} {
		t.Run(name, func(t *testing.T) {
			p := found(t, true, releaseBase{"VERSION": "1.0.0\n", workflow: text})
			if name == "another one cannot be read" {
				p.files[".github/workflows/other.yaml"] = "unreadable"
			}
			p.refusedRules(lead.ReleaseAsk{}, "Who sets the tag")
			run, err := p.prepare(lead.ReleaseAsk{Answers: map[string]string{"tag": "vX.Y.Z by CI, after the merge"}})
			p.must(err)
			if got := p.told(run.ID); got.Rules.Tag != "vX.Y.Z by CI, after the merge" {
				t.Errorf("%+v", got.Rules)
			}
		})
	}

	p = found(t, false, releaseBase{"VERSION": "0.1.0\n"})
	p.refusedRules(lead.ReleaseAsk{}, "no tag yet")
	run, err = p.prepare(lead.ReleaseAsk{Answers: map[string]string{"tag": "none"}})
	p.must(err)
	if got := p.told(run.ID); got.Rules != (artifacts.ReleaseRules{Number: "VERSION"}) || !strings.Contains(got.Document, "Tag: none") {
		t.Errorf("%+v", got)
	}
}

// A document the team has and Reel cannot follow is theirs to fix: nothing is written over it.
func TestARulesDocumentThatCannotBeFollowedIsNeverWrittenOver(t *testing.T) {
	for name, c := range map[string]struct{ text, says string }{
		"somebody's words":    {"somebody's words\n", `no line "Number:"`},
		"half":                {"Number: VERSION\n", `no line "Notes:"`},
		"a link":              {"unreadable", "cannot be read"},
		"a file that is gone": {"Number: package.json\nNotes: none\nTag: vX.Y.Z by a person\n", "no package.json"},
	} {
		t.Run(name, func(t *testing.T) {
			p := newPreparing(t)
			p.files[artifacts.ReleaseRulesFile] = c.text
			p.refusedRules(lead.ReleaseAsk{}, artifacts.ReleaseRulesFile, c.says, "fix it on the default branch")
			p.refusedRules(lead.ReleaseAsk{Answers: map[string]string{"number": "VERSION"}}, artifacts.ReleaseRulesFile)
		})
	}
}

// The document an earlier run of the release was told stands while the branch has none and nothing
// else is chosen.
func TestTheDocumentOfAnEarlierRunStands(t *testing.T) {
	two := releaseBase{"VERSION": "1.0.0\n", "package.json": `{"version": "1.0.0"}`}
	p := found(t, true, two)
	run, err := p.prepare(lead.ReleaseAsk{Answers: map[string]string{"number": "package.json"}})
	p.must(err)
	first := p.told(run.ID)
	again := func(ask lead.ReleaseAsk) artifacts.ReleaseContent {
		t.Helper()
		p.must(p.leading().Engine.Cancel(p.ctx, run.ID, "not now"))
		run, err = p.prepare(ask)
		p.must(err)
		return p.told(run.ID)
	}
	// Found anew it would read otherwise, with no release before it: the text that was shown stays.
	p.origin.since.Release, p.origin.since.Tag = "", releasing.Tag{}
	for _, ask := range []lead.ReleaseAsk{{}, {Answers: map[string]string{"number": "package.json"}}} {
		if got := again(ask); got.Document != first.Document || got.Rules != first.Rules {
			t.Errorf("%+v", got)
		}
	}
	if got := again(lead.ReleaseAsk{Answers: map[string]string{"number": "VERSION"}}); got.Rules.Number != "VERSION" || got.Document == first.Document {
		t.Errorf("%+v", got)
	}
}
