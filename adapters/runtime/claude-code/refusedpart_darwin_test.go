package claudecode

import (
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/fapost-reel/reel/domain/artifacts"
)

// What the real sandbox refuses one check of a script is no excuse for the others: a fault that says why,
// and one that says nothing, stay red, though the middle of the output, where all three lines are, is not kept.
func TestAFaultBesideARefusalStaysRed(t *testing.T) {
	t.Parallel()
	library, err := os.ReadFile(filepath.Join("..", "..", "..", ".ai", "scripts", "lib", "profile.sh"))
	if err != nil {
		t.Fatal(err)
	}
	f := checking(t, "own", map[string]string{
		".ai/scripts/lib/profile.sh":    string(library),
		".ai/profiles/own/profile.yaml": "name: own\nchecks: [types]\n",
		"types.sh":                      "yes 'reading a file of the page' | head -n 2000\necho 'Board.vue(35,7): error TS6133'\nexit 1\n",
		"tests.sh":                      `exec /usr/bin/perl -MIO::Socket::IP -e 'IO::Socket::IP->new(LocalHost=>"127.0.0.1",LocalPort=>0,Listen=>1) or die "listen: $!\n"'` + "\n",
		"build.sh":                      "yes 'built a file of the page' | head -n 2000\n",
		".ai/profiles/own/verify.sh": `
			set -u
			. "$(dirname "$0")/../../scripts/lib/profile.sh"
			jp_begin own
			jp_run "types" "" sh types.sh
			jp_fail "shape" "no table of it"
			jp_run "tests" "" sh tests.sh
			jp_run "build" "" sh build.sh
			jp_end
		`,
	}, "")
	f.request.Checks.Access, f.request.Checks.ToCI = "closed", true
	res := verdict(t, f, "own: tests: left to CI", "failed")
	red := artifacts.RedChecks(res.Artifact)
	if got := artifacts.LeftToCI(res.Artifact); !slices.Equal(got, []string{"own: tests"}) || !slices.Equal(red, []string{"own: types: fail", "own: shape: fail (no table of it)"}) {
		t.Errorf("left %q, red %q", got, red)
	}
	if strings.Contains(string(res.Artifact), "error TS6133") {
		t.Error("the whole output was kept, so the cut is not shown")
	}
}

// So it is with a port that somebody holds, where the person opened this Mac's ports.
func TestAFaultBesideABusyPortStaysRed(t *testing.T) {
	t.Parallel()
	held, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Skip("this machine lets nobody listen, so nothing would be proved")
	}
	defer held.Close()
	_, port, _ := net.SplitHostPort(held.Addr().String())
	f := checking(t, "own", map[string]string{".ai/profiles/own/verify.sh": `
		echo 'Board.vue(35,7): error TS6133'
		echo 'own: types: fail'
		/usr/bin/perl -MIO::Socket::IP -e 'IO::Socket::IP->new(LocalHost=>"127.0.0.1",LocalPort=>` + port + `,Listen=>1) or die "listen: $!\n"' ||
			echo 'own: tests: fail'
		exit 1
	`}, "")
	f.runtime.OwnPorts = func() []int { return []int{1} }
	f.request.Checks.Access, f.request.Checks.ToCI = "open", true
	res := verdict(t, f, "own: tests: blocked (a port it needs is busy)", "failed")
	if red := artifacts.RedChecks(res.Artifact); !slices.Equal(red, []string{"own: types: fail"}) {
		t.Errorf("red %q", red)
	}
}
