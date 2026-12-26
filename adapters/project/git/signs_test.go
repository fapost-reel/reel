package git

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The signs are the commit's, whatever lies in the checkout. Of the project's .env DB_HOST alone is
// read, and no link leads the reading elsewhere.
func TestTheSignsAreOfTheCommitAndTheHostOfTheEnv(t *testing.T) {
	t.Parallel()
	const compose = "services:\n  db:\n    image: mariadb\n"
	for name, c := range map[string]struct {
		env  string
		link bool
		sign bool
	}{
		"a service":             {env: "DB_PASSWORD=lantern\nDB_HOST=db\n", sign: true},
		"quoted, exported":      {env: "export DB_HOST=\"db\" # local\r\n", sign: true},
		"the last one counts":   {env: "DB_HOST=db\nDB_HOST=127.0.0.1\n"},
		"with a comment":        {env: "DB_HOST=db # the service\n", sign: true},
		"another host":          {env: "DB_HOST=mysql.example\n"},
		"only in a comment":     {env: "#DB_HOST=db\n"},
		"behind a link":         {env: "DB_HOST=db\n", link: true},
		"no .env in the folder": {},
	} {
		r, _ := newRepo(t, map[string]string{"compose.yaml": compose})
		commit := r.commit()
		// An agent's edit of the checkout changes nothing.
		r.write("compose.yaml", "services:\n  app:\n    volumes:\n      - .:/app\n")
		switch {
		case c.link:
			real := filepath.Join(t.TempDir(), "env")
			if err := os.WriteFile(real, []byte(c.env), 0o600); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(real, filepath.Join(r.root, ".env")); err != nil {
				t.Fatal(err)
			}
		case c.env != "":
			r.write(".env", c.env)
		}
		got, err := Source{}.Signs(context.Background(), r.root, commit)
		if err != nil || (got != "") != c.sign || strings.Contains(got, "lantern") {
			t.Errorf("%s: %q %v", name, got, err)
		}
	}
}
