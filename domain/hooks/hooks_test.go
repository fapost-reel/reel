package hooks_test

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/fapost-reel/reel/domain/hooks"
)

func declared(entries ...hooks.Entry) hooks.Declared {
	return hooks.Declared{Schema: 1, After: map[string][]hooks.Entry{hooks.Merged: entries}}
}

func script(path, mode, text string) hooks.Source {
	return hooks.Source{Path: path, Mode: mode, Content: []byte(text)}
}

const announce = ".reel/hooks/announce.sh"

func digest(t *testing.T, d hooks.Declared, files ...hooks.Source) string {
	t.Helper()
	set, err := hooks.Build(d, files)
	if err != nil {
		t.Fatal(err)
	}
	if set.Digest == "" {
		t.Fatal("no digest")
	}
	return set.Digest
}

// A change of a file that no entry names, or of any other thing a person was shown, asks them again.
func TestTheDigestCoversTheListAndEveryFileOfTheFolder(t *testing.T) {
	t.Parallel()
	list := declared(hooks.Entry{Run: announce})
	main := script(announce, "100644", ". .reel/hooks/lib.sh\n")
	lib := script(".reel/hooks/lib.sh", "100644", "say hello\n")
	allowed := digest(t, list, main, lib)
	if again := digest(t, list, lib, main); again != allowed {
		t.Error("the order in which git lists the files changes the digest")
	}
	for name, other := range map[string]string{
		"a helper's text":    digest(t, list, main, script(lib.Path, lib.Mode, "say bye\n")),
		"a helper's mode":    digest(t, list, main, script(lib.Path, "100755", "say hello\n")),
		"a helper's name":    digest(t, list, main, script(".reel/hooks/other.sh", lib.Mode, "say hello\n")),
		"a new file":         digest(t, list, main, lib, script(".reel/hooks/more", "100644", "")),
		"a removed file":     digest(t, list, main),
		"an entry's ask":     digest(t, declared(hooks.Entry{Run: announce, Ask: true}), main, lib),
		"an entry's time":    digest(t, declared(hooks.Entry{Run: announce, Timeout: "11m"}), main, lib),
		"a second entry":     digest(t, declared(hooks.Entry{Run: announce}, hooks.Entry{Run: lib.Path}), main, lib),
		"text moved between": digest(t, list, script(announce, "100644", ". .reel/hooks/lib.sh\ns"), script(lib.Path, lib.Mode, "ay hello\n")),
	} {
		if other == allowed {
			t.Errorf("%s does not change the digest", name)
		}
	}
}

func TestTheListIsTakenInItsOrderWithItsTimes(t *testing.T) {
	t.Parallel()
	b, a := script(".reel/hooks/b", "100755", "#!/bin/sh\n"), script(announce, "100644", "true\n")
	set, err := hooks.Build(declared(hooks.Entry{Run: b.Path, Timeout: "30m", Ask: true}, hooks.Entry{Run: a.Path}), []hooks.Source{a, b})
	if err != nil {
		t.Fatal(err)
	}
	want := []hooks.Hook{{Moment: hooks.Merged, Run: b.Path, Timeout: 30 * time.Minute, Ask: true},
		{Moment: hooks.Merged, Run: a.Path, Timeout: 10 * time.Minute}}
	if !slices.Equal(set.Hooks, want) || len(set.Files) != 2 || set.Files[0].Path != a.Path {
		t.Errorf("the set is %+v", set)
	}
}

// Nothing outside the folder is run, and what would not be what it seems is refused with what to do.
func TestWhatIsNotAScriptOfTheFolderIsRefused(t *testing.T) {
	t.Parallel()
	good := script(announce, "100644", "true\n")
	entry := func(e hooks.Entry) hooks.Declared { return declared(e) }
	at := func(path string) hooks.Declared { return declared(hooks.Entry{Run: path}) }
	for name, c := range map[string]struct {
		declared hooks.Declared
		files    []hooks.Source
		says     string
	}{
		"a way out":       {at(".reel/hooks/../../deploy.sh"), []hooks.Source{good}, ".reel/hooks/"},
		"another folder":  {at("scripts/deploy.sh"), []hooks.Source{good}, ".reel/hooks/"},
		"an absolute one": {at("/bin/sh"), []hooks.Source{good}, ".reel/hooks/"},
		"a longer name":   {at(".reel/hooks-more/a.sh"), []hooks.Source{good}, ".reel/hooks/"},
		"not clean":       {at(".reel/hooks//announce.sh"), []hooks.Source{good}, ".reel/hooks/"},
		"the folder":      {at(".reel/hooks"), []hooks.Source{good}, ".reel/hooks/"},
		"a link":          {at(announce), []hooks.Source{script(announce, "120000", "/etc/passwd")}, "regular file"},
		"a link beside":   {at(announce), []hooks.Source{good, script(".reel/hooks/lib", "120000", "/tmp/x")}, "regular file"},
		"a submodule":     {at(announce), []hooks.Source{good, script(".reel/hooks/sub", "160000", "")}, "regular file"},
		"a missing file":  {at(".reel/hooks/gone.sh"), []hooks.Source{good}, "not there"},
		"twice":           {declared(hooks.Entry{Run: announce}, hooks.Entry{Run: announce}), []hooks.Source{good}, "twice"},
		"no script":       {entry(hooks.Entry{}), []hooks.Source{good}, "run"},
		"no time":         {entry(hooks.Entry{Run: announce, Timeout: "0s"}), []hooks.Source{good}, "timeout"},
		"less than none":  {entry(hooks.Entry{Run: announce, Timeout: "-1m"}), []hooks.Source{good}, "timeout"},
		"too long":        {entry(hooks.Entry{Run: announce, Timeout: "61m"}), []hooks.Source{good}, "timeout"},
		"a bare number":   {entry(hooks.Entry{Run: announce, Timeout: "30"}), []hooks.Source{good}, "timeout"},
		"another moment":  {hooks.Declared{Schema: 1, After: map[string][]hooks.Entry{"closed": {{Run: announce}}}}, []hooks.Source{good}, "merged"},
		"another schema":  {hooks.Declared{Schema: 2}, nil, "schema"},
		"two names":       {at(announce), []hooks.Source{good, script(".reel/hooks/Announce.sh", "100644", "true\n")}, "case"},
		"no text":         {at(announce), []hooks.Source{good, script(".reel/hooks/bin", "100755", "\x00\x01")}, "text"},
		"hidden order":    {at(announce), []hooks.Source{script(announce, "100644", "echo \u202e# x\n")}, "direction"},
		"too much":        {at(announce), []hooks.Source{good, script(".reel/hooks/big", "100644", strings.Repeat("a", 1<<20))}, "too"},
	} {
		if _, err := hooks.Build(c.declared, c.files); !errors.Is(err, hooks.ErrInvalid) || !strings.Contains(err.Error(), c.says) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// A yes is kept as a digest: a list of merged alone has to keep the one it had before there was a second moment.
func TestAListOfMergedAloneKeepsItsDigest(t *testing.T) {
	t.Parallel()
	list := declared(hooks.Entry{Run: announce, Timeout: "30m", Ask: true})
	if got := digest(t, list, script(announce, "100644", "true\n")); got != "73150a1f108f7eeeb9d2cdaba2420471ec9c80edc51a2a227485199991f8ccae" {
		t.Errorf("the digest is %s", got)
	}
}

// A second moment is a list of its own after that of the merge; a script may stand under both.
func TestTheMomentOpenedIsAListOfItsOwn(t *testing.T) {
	t.Parallel()
	file := script(announce, "100644", "true\n")
	both := hooks.Declared{Schema: 1, After: map[string][]hooks.Entry{hooks.Opened: {{Run: announce, Ask: true}}, hooks.Merged: {{Run: announce}}}}
	set, err := hooks.Build(both, []hooks.Source{file})
	if err != nil {
		t.Fatal(err)
	}
	if len(set.Hooks) != 2 || set.Hooks[0].Moment != hooks.Merged || set.Hooks[1].Moment != hooks.Opened || !set.Hooks[1].Ask {
		t.Errorf("%+v", set.Hooks)
	}
	opened := hooks.Declared{Schema: 1, After: map[string][]hooks.Entry{hooks.Opened: {{Run: announce}}}}
	merged := digest(t, declared(hooks.Entry{Run: announce}), file)
	if set.Digest == merged || digest(t, opened, file) == merged {
		t.Error("the moment is not named by the digest")
	}
}
