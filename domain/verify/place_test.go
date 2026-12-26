package verify_test

import (
	"context"
	"strings"
	"testing"

	"github.com/fapost-reel/reel/domain/verify"
)

// boxed runs the fake's commands as in a container: a line is refused by the words of a silent service.
type boxed struct{ *project }

func (b boxed) Run(ctx context.Context, c verify.Command) (verify.Done, error) {
	done, err := b.project.Run(ctx, c)
	done.Refused = verify.ContainerRefusal(done.Output)
	return done, err
}

// A database that does not answer in a container is no fault of the change: the check is blocked and a
// person looks. It is never left to CI, which is the advice of a sandbox alone.
func TestASilentServiceInAContainerIsNotTheTasksError(t *testing.T) {
	said := "SQLSTATE[HY000] [2002] Connection refused\n"
	if !verify.ContainerRefusal([]byte(said)) || verify.ContainerRefusal([]byte("Failed asserting that false is true.\n")) {
		t.Fatal("the words of a silent service are not told from a failing test")
	}
	p := goProject(nil)
	p.answer = func(line string) verify.Done {
		if line == "go test ./..." {
			return verify.Done{Code: 1, Output: []byte(said)}
		}
		return verify.Done{}
	}
	// The adapter marks these words in a container, where the sandbox refused nothing.
	report, err := verify.Run(context.Background(), verify.Request{Root: root, Base: strings.Repeat("a", 40), Profiles: []string{"go"},
		Place: verify.InContainer}, p, boxed{p})
	if err != nil {
		t.Fatal(err)
	}
	if report.Verdict != verify.Blocked || strings.Contains(report.Section(), "verify.full_run: ci") {
		t.Errorf("%v\n%s", report.Verdict, report.Section())
	}
	if unplaced := verify.Unplaced("no container"); unplaced.Verdict != verify.Blocked || strings.Contains(unplaced.Section(), "verify.full_run: ci") ||
		!strings.Contains(unplaced.Section(), "checks: blocked (no container)") {
		t.Errorf("%s", unplaced.Section())
	}
}

// A project with no container has no sign of one, whatever its .env names and its compose file, which
// runs a database alone, declares.
func TestAProjectWithoutAContainerHasNoSigns(t *testing.T) {
	database := "services:\n  db:\n    image: mysql\n    volumes:\n      - data:/var/lib/mysql\n"
	for name, c := range map[string]struct {
		files map[string]string
		host  string
		want  string
	}{
		"plain":                      {host: "127.0.0.1"},
		"a database in compose":      {files: map[string]string{"compose.yaml": database}, host: "127.0.0.1"},
		"the app talks to compose":   {files: map[string]string{"compose.yaml": database}, host: "db", want: "DB_HOST"},
		"compose mounts the project": {files: map[string]string{"docker-compose.yml": "services:\n  app:\n    volumes:\n      - .:/app\n"}, want: "mounts the project"},
		"ddev":                       {files: map[string]string{".ddev/config.yaml": "x"}, want: "DDEV"},
		"lando":                      {files: map[string]string{".lando.yml": "x"}, want: "Lando"},
		"devcontainer":               {files: map[string]string{".devcontainer/devcontainer.json": "{}"}, want: "devcontainer"},
	} {
		got, err := verify.Signs(&project{files: c.files}, c.host)
		if err != nil || (got == "") != (c.want == "") || !strings.Contains(got, c.want) {
			t.Errorf("%s: %q %v", name, got, err)
		}
	}
}
