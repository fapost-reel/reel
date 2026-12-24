package artifacts_test

import (
	"slices"
	"strings"
	"testing"

	a "github.com/fapost-reel/reel/domain/artifacts"
)

const design = "---\nclass: T3\n---\n# Design\n\nWhat is built.\n\n## Gate questions\n\n" +
	"### Which store?\nIt decides the shape.\n- SQLite\n- A \"file\" \\ folder\nRecommended: SQLite, it is there.\n\n" +
	"### No options?\nRecommended: yes\n"

func TestGateQuestions(t *testing.T) {
	got, err := a.ParseDesign([]byte(design))
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Questions) != 2 {
		t.Fatalf("%+v", got)
	}
	q := got.Questions[0]
	if q.Text != "Which store?" || q.Context != "It decides the shape." || !slices.Equal(q.Options, []string{"SQLite", `A "file" \ folder`}) ||
		q.Recommended != "SQLite, it is there." {
		t.Errorf("%+v", q)
	}
	for name, text := range map[string]string{
		"none":  "# D\n\n## Gate questions\n\nNone.\n",
		"empty": "# D\n\n## Gate questions\n",
		// What stands in a block of code is no question.
		"code": "# D\n\n```\n## Gate questions\n### no\n```\n\n## Gate questions\n\n~~~\n### no\n- no\nRecommended: no\n~~~\nNone.\n",
		"crlf": "# D\r\n\r\n## Gate questions\r\n\r\nNone.\r\n",
	} {
		got, err := a.ParseDesign([]byte(text))
		if err != nil || len(got.Questions) != 0 {
			t.Errorf("%s: %+v %v", name, got, err)
		}
	}
	if err := a.Check(a.Design, []byte(design)); err != nil {
		t.Error(err)
	}
}

// A design that is cut short or lost a question would read as one that needs only a yes.
func TestADesignWithoutItsQuestionsIsRefused(t *testing.T) {
	const q = "# D\n\n## Gate questions\n\n"
	for name, text := range map[string]string{
		"empty":                       "",
		"no section":                  "# D\n\nWhat is built.\n",
		"nothing before":              "---\nclass: T3\n---\n## Gate questions\n\nNone.\n",
		"section in code":             "# D\n\n```\n## Gate questions\n```\n",
		"a question without its mark": q + "None of the stores is ideal: SQLite or files?\n",
		"a question after none":       q + "None. SQLite or files?\n",
		"two sections":                q + "None.\n\n## Gate questions\n\nNone.\n",
		"code never closed":           "# D\n\n```\ncut\n\n## Gate questions\n\nNone.\n",
		"code cut in questions":       q + "### a\nRecommended: b\n```\ncut",
		"no recommendation":           q + "### a\n- x\n",
		"an empty one":                q + "### a\nRecommended: \n",
		"an empty question":           q + "###  \nRecommended: b\n",
		"repeated":                    q + "### a\nRecommended: b\n### a\nRecommended: b\n",
		"the remark's name":           q + "### remark\nRecommended: b\n",
		"an option alone":             q + "- x\n",
		"a recommendation alone":      q + "Recommended: b\n",
		"a heading lost":              q + "a\n- x\nRecommended: b\n",
		"another section after":       q + "None.\n\n## More\n\ntext\n",
		"a finding not in form":       q + "None.\n\n## Design check\n- 1 | maybe | why\n",
		"a finding with no reason":    q + "None.\n\n## Design check\n- 1 | rejected |\n",
		"class":                       "---\nclass: T9\n---\n" + q + "None.\n",
	} {
		if err := a.Check(a.Design, []byte(text)); err == nil {
			t.Errorf("%s passed", name)
		}
	}
}

func TestEveryFindingOfTheCheckIsSettled(t *testing.T) {
	const head = "# D\n\n## Gate questions\n\nNone.\n\n## Design check\n\n"
	good := head + "- 1 | changed | the store\n- 2 | rejected | not so\n"
	got, err := a.ParseDesign([]byte(good))
	if err != nil || !slices.Equal(got.Settled, []a.CheckLine{{1, false, "the store"}, {2, true, "not so"}}) {
		t.Fatal(got, err)
	}
	if err := a.CheckSettled([]byte(good), 2); err != nil {
		t.Error(err)
	}
	for name, text := range map[string]string{
		"one missing": head + "- 1 | changed | x\n",
		"one more":    good + "- 3 | changed | x\n",
		"order":       head + "- 2 | changed | x\n- 1 | changed | y\n",
		"no section":  "# D\n\n## Gate questions\n\nNone.\n",
	} {
		if err := a.CheckSettled([]byte(text), 2); err == nil {
			t.Errorf("%s passed", name)
		}
	}
}

func TestTheTextOfAGate(t *testing.T) {
	d, report := "# D\n\n## Gate questions\n\nNone.\n", "---\nfindings: 1\n---\n1. It is wrong.\n"
	got := string(a.GateText([]byte(d), []byte(report), ""))
	if got != d+"\n## Design check\n\n"+report {
		t.Errorf("%q", got)
	}
	// The lines of the design stand in the section already.
	lines := d + "\n## Design check\n- 1 | changed | x\n"
	if got := string(a.GateText([]byte(lines), []byte(report), "")); got != lines+"\n"+report {
		t.Errorf("%q", got)
	}
	got = string(a.GateText([]byte(d), nil, "validation"))
	if !strings.HasPrefix(got, d+"\n## Design check\n\n") || !strings.Contains(got, "not read by a second agent") || !strings.Contains(got, "validation") {
		t.Errorf("%q", got)
	}
	if got := string(a.GateText([]byte(d), nil, "")); got != d {
		t.Errorf("%q", got)
	}
}

func TestTheSectionsOfASecondGate(t *testing.T) {
	before := "# D\nintro\n## Approach\nold\n## Kept\nsame\n## Gone\nx\n```\n## in code\n```\n"
	now := "# D\nintro\n## Approach\nnew\n## Kept\nsame\n\n## Added\ny\n"
	changed, same, gone := a.CompareSections([]byte(before), []byte(now))
	if !slices.Equal(changed, []a.Section{{"Approach", "## Approach\nnew"}, {"Added", "## Added\ny"}}) ||
		!slices.Equal(same, []string{"", "Kept"}) || !slices.Equal(gone, []string{"Gone"}) {
		t.Errorf("%q %q %q", changed, same, gone)
	}
}
