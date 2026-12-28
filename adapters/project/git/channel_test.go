package git

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/fapost-reel/reel/domain/external"
)

const channelSection = `channel:
  slack: C0123ABCD
  opened: |
    Look: {title}
    {url}
  fixed: "Again: {url}"
`

func TestTheChannelComesFromTheCommit(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	r, commit := newRepo(t, map[string]string{".reel/process.yaml": stageOutside + channelSection})
	r.write(".reel/process.yaml", "schema: 1\n")
	got, found, err := Source{}.Channel(ctx, r.root, commit)
	if err != nil || !found || got != (external.DeclaredChannel{ID: "C0123ABCD", Opened: "Look: {title}\n{url}\n", Fixed: "Again: {url}"}) {
		t.Fatalf("%+v %v %v", got, found, err)
	}
	for name, files := range map[string]map[string]string{"no file": {"a": "a\n"}, "no section": {".reel/process.yaml": stageOutside},
		"a broken file with none": {".reel/process.yaml": "schema: 1\nstages: [\n"}, "an empty file": {".reel/process.yaml": ""}} {
		bare, commit := newRepo(t, files)
		if _, found, err := (Source{}).Channel(ctx, bare.root, commit); err != nil || found {
			t.Errorf("%s: %v, %v", name, found, err)
		}
	}
}

// AC-09: a fault in what the section says stops neither a run nor the board.
func TestAFaultOfTheChannelStopsNothingElse(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	for name, c := range map[string]struct{ from, to, says string }{
		"nothing wrong":     {"", "", ""},
		"an unknown field":  {"fixed:", "closed: x\n  fixed:", "closed"},
		"an unknown word":   {"{title}", "{author}", "{author}"},
		"a name of it":      {"C0123ABCD", "backend", "write the id"},
		"no id":             {"  slack: C0123ABCD\n", "", "write the id"},
		"a secret for it":   {"C0123ABCD", "xox" + "b-1234567890-abcDEF123456", "looks like a secret"},
		"a null":            {`fixed: "Again: {url}"`, "fixed:", "channel.fixed is null"},
		"no text at all":    {channelSection, "channel:\n", "channel is null"},
		"a list":            {channelSection, "channel: [C0123ABCD]\n", "channel"},
		"a mark, no quotes": {`"Again: {url}"`, "{url}", "channel"},
	} {
		content := strings.Replace(channelSection, c.from, c.to, 1)
		r, commit := newRepo(t, map[string]string{".reel/process.yaml": stageOutside + boardSection + content})
		if _, err := (Source{}).Process(ctx, r.root, commit); err != nil {
			t.Errorf("%s: a run is stopped: %v", name, err)
		}
		if _, found, err := (Source{}).Board(ctx, r.root, commit); err != nil || !found {
			t.Errorf("%s: the board is stopped: %v", name, err)
		}
		if _, _, err := (Source{}).Channel(ctx, r.root, commit); c.says == "" && err != nil || c.says != "" && (!errors.Is(err, external.ErrChannel) || !strings.Contains(err.Error(), c.says)) {
			t.Errorf("%s: %v", name, err)
		}
	}
}
