package artifacts

import (
	"slices"
	"strings"
	"testing"
)

// The keys are put together here, so that no file holds one.
func TestNameSecrets(t *testing.T) {
	t.Parallel()
	mixed := strings.Repeat("aB3d", 10)
	key := "sk-" + "ant-api03-" + mixed
	token := "gh" + "p_" + mixed
	body := strings.Repeat("MIIEvQIBADANBgkqhkiG9w0BAQ", 3)
	pem := "-----BEGIN RSA " + "PRIVATE KEY-----\n" + body + "\n" + body + "\n-----END RSA " + "PRIVATE KEY-----"
	// diff is the patch of one file with one hunk.
	diff := func(name, hunk string) string {
		return "diff --git a/" + name + " b/" + name + "\nindex 1111111..2222222 100644\n--- a/" + name + "\n+++ b/" + name + "\n" + hunk
	}
	encoded := func(summary, patch string) string {
		hash := strings.Repeat("0", 40)
		out, err := EncodeChange(ChangeContent{Summary: summary, Base: hash, Tree: hash, Patch: patch})
		if err != nil {
			t.Fatal(err)
		}
		return string(out)
	}
	for name, c := range map[string]struct{ content, want string }{
		"nothing":        {"a line\nsk-" + "ant-...\n", ""},
		"a plain text":   {"x\ny\n" + key + "\n", "Anthropic key in line 3"},
		"one line twice": {key + " " + key, "Anthropic key in line 1"},
		"many places":    {strings.Repeat(key+"\n", 5), "Anthropic key in line 1, line 2, line 3 and 2 more places"},
		"one more":       {strings.Repeat(key+"\n", 4), "Anthropic key in line 1, line 2, line 3 and 1 more place"},
		"two kinds":      {token + "\n" + key, "Anthropic key in line 2; GitHub token in line 1"},
		"after a private key": {diff("a.go", "@@ -1 +1,6 @@\n x\n+"+strings.ReplaceAll(pem, "\n", "\n+")+"\n+"+key+"\n"),
			"private key in a.go line 2; Anthropic key in a.go line 6"},
		"a removed line":               {diff("a.go", "@@ -4,3 +4,2 @@\n keep\n-"+key+"\n keep\n"), "Anthropic key in a.go removed line 5"},
		"lines that look like headers": {diff("a.go", "@@ -1,2 +1,3 @@\n a\n--- x\n+++ y\n+"+key+"\n"), "Anthropic key in a.go line 3"},
		"a later hunk": {diff("a.go", "@@ -1 +1 @@\n-a\n+b\n\\ No newline at end of file\n@@ -10,2 +20,3 @@ func f() {\n c\n+"+key+"\n d\n"),
			"Anthropic key in a.go line 21"},
		"a second file": {diff("a.go", "@@ -1 +1 @@\n-a\n+b\n") + diff("dir/b.go", "@@ -0,0 +1 @@\n+"+key+"\n"),
			"Anthropic key in dir/b.go line 1"},
		"a deleted file": {"diff --git a/a.go b/a.go\ndeleted file mode 100644\n--- a/a.go\n+++ /dev/null\n@@ -1 +0,0 @@\n-" + key + "\n",
			"Anthropic key in a.go removed line 1"},
		"a name with a space": {"diff --git a/a b.go b/c d.go\nrename from a b.go\nrename to c d.go\n--- a/a b.go\t\n+++ b/c d.go\t\n@@ -0,0 +1 @@\n+" + key + "\n",
			"Anthropic key in c d.go line 1"},
		"a quoted name": {"diff --git \"a/\\303\\251.go\" \"b/\\303\\251.go\"\n--- \"a/\\303\\251.go\"\n+++ \"b/\\303\\251.go\"\n@@ -0,0 +1 @@\n+" + key + "\n",
			"Anthropic key in é.go line 1"},
		"binary data":   {"diff --git a/d.bin b/d.bin\nindex 1111111..2222222 100644\nGIT binary patch\nliteral 90\n" + key + "\n", "Anthropic key in d.bin"},
		"a file's name": {diff(key+".txt", "@@ -0,0 +1 @@\n+x\n"), "Anthropic key in the name of a file"},
		"a file's name and content": {diff(key+".txt", "@@ -0,0 +1 @@\n+"+token+"\n"),
			"Anthropic key in the name of a file; GitHub token in [redacted].txt line 1"},
		"a change": {encoded("Done.\nThe key is "+key, diff("a.go", "@@ -0,0 +1 @@\n+"+token+"\n")),
			"Anthropic key in line 2 of the report; GitHub token in a.go line 1"},
		"both parts of a change": {encoded(key, diff("a.go", "@@ -0,0 +1 @@\n+"+key+"\n")),
			"Anthropic key in a.go line 1, line 1 of the report"},
	} {
		got := NameSecrets([]byte(c.content))
		if got != c.want {
			t.Errorf("%s: %q, want %q", name, Redact([]byte(got)), c.want)
		}
		if strings.Contains(got, mixed) || strings.Contains(got, body) {
			t.Errorf("%s: the key is repeated", name)
		}
	}
	for file, want := range map[string]string{"dir/x.go": "Anthropic key in dir/x.go line 2", key: "Anthropic key in [redacted] line 2",
		"50%.txt": "Anthropic key in 50%.txt line 2"} {
		if got := NameSecretsIn(file, []byte("x\n"+key)); got != want {
			t.Errorf("in a named file: %q, want %q", Redact([]byte(got)), want)
		}
	}
}

// Whatever is found is named, by its kind alone.
func TestNameSecretsNamesEveryKind(t *testing.T) {
	t.Parallel()
	body := strings.Repeat("MIIEvQIBADANBgkqhkiG9w0BAQ", 3)
	mixed := strings.Repeat("aB3d", 10)
	for kind, key := range map[string]string{
		"Anthropic key":      "sk-" + "ant-oat01-" + mixed,
		"API key":            "sk-" + "proj-" + mixed,
		"GitHub token":       "gh" + "p_" + mixed,
		"Slack token":        "xox" + "b-1234567890-" + mixed,
		"AWS access key":     "AK" + "IA" + "ABCDEFGHIJKLMNOP",
		"JSON web token":     "ey" + "J" + mixed + ".ey" + "J" + mixed + "." + mixed,
		"private key":        "-----BEGIN " + "PRIVATE KEY-----\n" + body + "\n-----END " + "PRIVATE KEY-----",
		"GitLab token":       "gl" + "pat-" + mixed,
		"Telegram bot token": "123456789" + ":" + mixed[:35],
	} {
		if got, want := NameSecrets([]byte(key)), kind+" in line 1"; got != want {
			t.Errorf("%s: %q", kind, Redact([]byte(got)))
		}
	}
}

// Only what an edit brings is named, and a private key also where its header stood there before.
func TestAddedSecrets(t *testing.T) {
	t.Parallel()
	token, other := "gh"+"p_"+strings.Repeat("aB3d", 10), "gh"+"p_"+strings.Repeat("cD4e", 10)
	head, foot := "-----BEGIN "+"PRIVATE KEY-----\n", "-----END "+"PRIVATE KEY-----\n"
	body := strings.Repeat("MIIEvQIBADANBgkqhkiG9w0BAQ", 2) + "\n"
	for name, c := range map[string]struct {
		old, next string
		want      []string
	}{
		"nothing":                          {"a\n", "a\nb\n", nil},
		"an old key beside a new line":     {token + "\n", token + "\nb\n", nil},
		"a new key":                        {"a\n", "a\nit is " + token, []string{"GitHub token"}},
		"a second key":                     {token + "\n", token + "\n" + other + "\n", []string{"GitHub token"}},
		"an old key in a line that is new": {token + "\n", "it is " + token + "\n", []string{"GitHub token"}},
		"a body under an old header":       {head + "...\n" + foot, head + body + foot, []string{"private key"}},
		"a part of a body that is new":     {head + body + foot, head + body + strings.ToLower(body) + foot, []string{"private key"}},
		"an old private key":               {head + body + foot + "a\n", head + body + foot + "b\n", nil},
		"an old header":                    {head + "...\n" + foot, "a\n" + head + "...\n" + foot, nil},
	} {
		if got := AddedSecrets([]byte(c.old), []byte(c.next)); !slices.Equal(got, c.want) {
			t.Errorf("%s: %q, want %q", name, got, c.want)
		}
	}
}
