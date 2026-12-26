package attach

import (
	"strings"
	"testing"
)

const jigGroup = `{"matcher":"Edit|Write|MultiEdit","hooks":[{"type":"command","command":"bash \"$CLAUDE_PROJECT_DIR\"/.ai/scripts/jig-check-hook","timeout":60}]}`

const person = `{
  "env": {
    "A": "<b>"
  },
  "hooks": {
    "PreToolUse": [
      {
        "matcher": "Bash",
        "hooks": [ { "type": "command", "command": "mine.sh" } ]
      }
    ],
    "PostToolUse": [
      {
        "hooks": [
          {
            "type": "command",
            "command": "lint.sh"
          }
        ]
      }
    ]
  },
  "big": 12345678901234567890
}
`

// The hash Jig records for its group is that of the compact JSON.
func TestAGroupHashesAsInJig(t *testing.T) {
	if got := groupHash([]byte(jigGroup)); got != "59a646b84c2dd44eff127619f4f5f242c436f933" {
		t.Error(got)
	}
}

func TestOnlyJigsGroupIsCutAndPut(t *testing.T) {
	for name, text := range map[string]string{
		"pretty": person, "crlf": strings.ReplaceAll(person, "\n", "\r\n"), "tabs": strings.ReplaceAll(person, "  ", "\t"),
		"bom": "\ufeff" + person, "one line": `{ "mine": true, "hooks": { "PostToolUse": [ {"hooks":[]} ] } }`,
	} {
		put, err := putHook([]byte(text), hook{"PostToolUse", []byte(jigGroup)})
		if err != nil {
			t.Fatal(name, err)
		}
		if strings.Contains(name, "crlf") && strings.Contains(strings.ReplaceAll(string(put), "\r\n", ""), "\n") {
			t.Errorf("%s: a bare line feed came in", name)
		}
		if name == "one line" && strings.Contains(string(put), "\n") {
			t.Errorf("%s: %s", name, put)
		}
		back, found, err := cutHooks(put)
		if err != nil || len(found) != 1 || found[0].event != "PostToolUse" || groupHash(found[0].group) != groupHash([]byte(jigGroup)) {
			t.Fatalf("%s: %v %v", name, found, err)
		}
		if string(back) != text {
			t.Errorf("%s: put and cut give\n%s", name, back)
		}
	}
}

func TestCuttingTheLastGroupTakesItsEmptyListsAway(t *testing.T) {
	for text, want := range map[string]string{
		`{"hooks":{"PostToolUse":[` + jigGroup + `]}}`:                          `{}`,
		`{"a":1,"hooks":{"PostToolUse":[` + jigGroup + `]}}`:                    `{"a":1}`,
		`{"hooks":{"PostToolUse":[` + jigGroup + `],"Stop":[]},"a":1}`:          `{"hooks":{"Stop":[]},"a":1}`,
		`{"hooks":{"PostToolUse":[` + jigGroup + `,{"x":1},` + jigGroup + `]}}`: `{"hooks":{"PostToolUse":[{"x":1}]}}`,
	} {
		got, _, err := cutHooks([]byte(text))
		if err != nil || string(got) != want {
			t.Errorf("%s gives %s, %v", text, got, err)
		}
	}
}

func TestAFileThatNamesJigAndCannotBeReadIsRefused(t *testing.T) {
	for _, text := range []string{
		`{"hooks":{"PostToolUse":[` + jigGroup + `,]}}`,
		`{"hooks":{},"hooks":{"PostToolUse":[` + jigGroup + `]}}`,
		`{"hooks":{"PostToolUse":` + jigGroup + `}}`,
		`{"note":".ai/scripts/jig-check-hook"}`,
		`{"note":".ai\/scripts\/jig-check-hook"}`,
		`{"note":"\u002eai/scripts/jig-check-hook"}`,
	} {
		if _, _, err := cutHooks([]byte(text)); err == nil {
			t.Errorf("edited: %s", text)
		}
	}
	// What does not name Jig is the person's own and stays as it is.
	for _, text := range []string{"// mine\n{}", `{"hooks":[]}`, person} {
		if got, found, err := cutHooks([]byte(text)); err != nil || len(found) != 0 || string(got) != text {
			t.Errorf("%s: %s %v %v", text, got, found, err)
		}
	}
}

func TestTheServerIsPutBesideOthers(t *testing.T) {
	for _, text := range []string{
		"{}", "{\n  \"mcpServers\": {}\n}\n", "{\n  \"mcpServers\": {\n    \"other\": {\n      \"command\": \"x\"\n    }\n  }\n}\n", "{\n  \"a\": [1, 2]\n}\n",
	} {
		put, err := putServer([]byte(text))
		if err != nil {
			t.Fatal(text, err)
		}
		if again, err := putServer(put); err != nil || string(again) != string(put) {
			t.Errorf("a second time: %s %v", again, err)
		}
		_, server, err := cutServer(put)
		if err != nil || compact(server) != compact([]byte(serverJSON)) {
			t.Errorf("%s: %s %v", text, server, err)
		}
	}
	if _, err := putServer([]byte(`{"mcpServers":{"reel":{"command":"mine"}}}`)); err == nil {
		t.Error("a server of the person's was overwritten")
	}
}
