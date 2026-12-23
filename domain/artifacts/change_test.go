package artifacts

import (
	"slices"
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

func TestTheFilesOfAPatchAreTakenFromItsHeadersOnly(t *testing.T) {
	t.Parallel()
	patch := strings.Join([]string{
		"diff --git a/src/a.go b/src/a.go",
		"index 1111..2222 100644",
		"--- a/src/a.go",
		"+++ b/src/a.go",
		"@@ -1,3 +1,4 @@",
		" diff --git a/context/line b/context/line",
		"-rename to gone/line",
		"+diff --git a/added/line b/added/line",
		"+++ b/added/header",
		"diff --git a/with space/b c.go b/with space/b c.go",
		"new file mode 100644",
		"--- /dev/null",
		"+++ b/with space/b c.go\t",
		"@@ -0,0 +1 @@",
		"+x",
		`diff --git "a/\320\277.md" "b/\320\277.md"`,
		"deleted file mode 100644",
		"diff --git a/old name.go b/new name.go",
		"similarity index 100%",
		"rename from old name.go",
		"rename to new name.go",
		`diff --git a/plain "b/tab\there"`,
		"similarity index 90%",
		"rename from plain",
		`rename to "tab\there"`,
		"diff --git a/img.png b/img.png",
		"index 1111..2222",
		"GIT binary patch",
		"literal 10",
		"zcmZ?wbhEHbrename to nowhere",
		"",
		"diff --git a/mode b/mode",
		"old mode 100644",
		"new mode 100755",
		"diff --git a/x b/y b/x b/y",
		"index 1111..2222 100644",
		"",
	}, "\n")
	want := []string{"src/a.go", "with space/b c.go", "п.md", "new name.go", "tab\there", "img.png", "mode", "x b/y"}
	if got := ChangedPaths(patch); !slices.Equal(got, want) {
		t.Errorf("%q, want %q", got, want)
	}
	if got := ChangedPaths(""); got != nil {
		t.Errorf("%q", got)
	}
}
