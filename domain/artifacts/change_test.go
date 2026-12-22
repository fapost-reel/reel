package artifacts

import (
	"strings"
	"testing"
)

func TestChangeForm(t *testing.T) {
	t.Parallel()
	base, tree := strings.Repeat("a", 40), strings.Repeat("b", 40)
	// A summary that imitates the header and the boundary stays a summary.
	want := ChangeContent{Summary: "Did it.\npatch 3\nxyz\nreel-change 1\nbase " + base, Base: base, Tree: tree, Patch: "diff --git a/x b/x\n"}
	content, err := EncodeChange(want)
	if err != nil {
		t.Fatal(err)
	}
	got, err := ParseChange(content)
	if err != nil || got != want {
		t.Fatalf("ParseChange = %+v, %v", got, err)
	}
	if err := Check(Change, content); err != nil {
		t.Fatal(err)
	}
	for name, broken := range map[string]string{
		"plain text":      "# change\n",
		"a tail":          string(content) + "x",
		"cut short":       string(content[:len(content)-1]),
		"a padded length": strings.Replace(string(content), "summary ", "summary 0", 1),
		"a huge length":   strings.Replace(string(content), "patch "+"19", "patch 99999999999999999999", 1),
		"a short hash":    strings.Replace(string(content), "base "+base, "base abc", 1),
	} {
		if _, err := ParseChange([]byte(broken)); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	for name, c := range map[string]ChangeContent{
		"no summary": {Summary: " ", Base: base, Tree: tree, Patch: "p"},
		"no patch":   {Summary: "s", Base: base, Tree: tree},
		"not text":   {Summary: "s", Base: base, Tree: tree, Patch: "\xff"},
	} {
		if _, err := EncodeChange(c); err == nil {
			t.Errorf("%s: written", name)
		}
	}
}
