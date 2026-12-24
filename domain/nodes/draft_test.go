package nodes_test

import (
	"strings"
	"testing"

	"github.com/fapost-reel/reel/domain/nodes"
)

func TestADraftOfTheAgentIsRead(t *testing.T) {
	long := strings.Repeat("я", 200)
	for name, tt := range map[string]struct {
		content string
		want    nodes.Draft
	}{
		"all of it": {`{"title":"Add a filter","id":"add-filter","goal":"People find their runs.\n\n## Acceptance\n\n- a\ttab"}`,
			nodes.Draft{Title: "Add a filter", ID: "add-filter", Goal: "People find their runs.\n\n## Acceptance\n\n- a\ttab"}},
		"no id":              {`{"title":"T","goal":"G"}` + "\n", nodes.Draft{Title: "T", Goal: "G"}},
		"a title of the cap": {`{"title":"` + long + `","goal":"G"}`, nodes.Draft{Title: long, Goal: "G"}},
	} {
		got, err := nodes.ParseDraft([]byte(tt.content))
		if err != nil || got != tt.want {
			t.Errorf("%s: %+v, %v", name, got, err)
		}
	}
}

func TestADraftThatIsNotOne(t *testing.T) {
	for name, content := range map[string]string{
		"nothing":           "",
		"no JSON":           "# Brief",
		"half a file":       `{"title":"T","goal":"G`,
		"a list":            `[]`,
		"null":              `null`,
		"an unknown field":  `{"title":"T","goal":"G","class":"T0"}`,
		"a second document": `{"title":"T","goal":"G"}{}`,
		"text after it":     `{"title":"T","goal":"G"} and more`,
		// The page would read these otherwise, or not at all.
		"a null id":               `{"title":"T","id":null,"goal":"G"}`,
		"a null title":            `{"title":null,"goal":"G"}`,
		"a name in capitals":      `{"Title":"T","goal":"G"}`,
		"a number for the id":     `{"title":"T","id":7,"goal":"G"}`,
		"no title":                `{"goal":"G"}`,
		"an empty title":          `{"title":" ","goal":"G"}`,
		"a title of two lines":    `{"title":"a\nb","goal":"G"}`,
		"a title over the cap":    `{"title":"` + strings.Repeat("a", 201) + `","goal":"G"}`,
		"a tab in the title":      `{"title":"a\tb","goal":"G"}`,
		"no goal":                 `{"title":"T"}`,
		"an empty goal":           `{"title":"T","goal":" \n "}`,
		"a goal from a heading":   `{"title":"T","goal":"## Why\n\nBecause."}`,
		"a heading after a blank": `{"title":"T","goal":"\n  # Why\nBecause."}`,
		"a goal from a comment":   `{"title":"T","goal":"<!-- note -->\nBecause."}`,
		"an escape in the goal":   `{"title":"T","goal":"a\u001b[31m"}`,
		"a return in the goal":    `{"title":"T","goal":"a\r\nb"}`,
		"a control of the C1 set": `{"title":"T","goal":"a\u009bb"}`,
		"a zero byte in the id":   `{"title":"T","id":"a\u0000","goal":"G"}`,
		"over 64 KiB":             `{"title":"T","goal":"` + strings.Repeat("a", 64<<10) + `"}`,
		"one unknown key of many": `{"title":"T","goal":"G","Goal2":"x"}`,
	} {
		got, err := nodes.ParseDraft([]byte(content))
		if err == nil {
			t.Errorf("%s was taken: %+v", name, got)
		} else if strings.Contains(err.Error(), "Because") || len(err.Error()) > 200 {
			// The reason leaves a reading made while the agent lives: it quotes nothing of it.
			t.Errorf("%s: the reason quotes the file: %v", name, err)
		}
	}
}
