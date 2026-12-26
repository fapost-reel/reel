package verify_test

import (
	"strings"
	"testing"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/verify"
)

// Only a refusal that opening the ports of this Mac would mend is one of a port.
func TestARefusedPortIsKnown(t *testing.T) {
	t.Parallel()
	for line, want := range map[string]bool{
		"    x_test.go:9: listen tcp 127.0.0.1:0: bind: operation not permitted":               true,
		"    /Users/a/x_test.go:9: listen tcp6 [::1]:0: bind: operation not permitted":         true,
		"Error: listen EPERM: operation not permitted 127.0.0.1":                               true,
		"Error: listen EPERM: operation not permitted 0.0.0.0:3000":                            true,
		"dial tcp 127.0.0.1:5432: connect: operation not permitted":                            true,
		"Error: connect EPERM 127.0.0.1:3306 - Local (0.0.0.0:0)":                              true,
		`connection to server at "localhost" (::1), port 5432 failed: Operation not permitted`: true,
		`Errno::EPERM: Operation not permitted - bind(2) for "127.0.0.1" port 0`:               true,
		"dial tcp 142.250.1.1:443: connect: operation not permitted":                           false,
		"Error: connect EPERM 93.184.216.34:443":                                               false,
		`Get "https://proxy.golang.org/x": dial tcp: lookup proxy.golang.org: no such host`:    false,
		"listen unix /tmp/x.sock: bind: operation not permitted":                               false,
		"Error: listen EPERM: operation not permitted /var/folders/a/T/x.sock":                 false,
		"Error: connect EPERM /var/run/docker.sock":                                            false,
		"dial unix /tmp/x: connect: operation not permitted":                                   false,
		"open /dev/ptmx: operation not permitted":                                              false,
		"mktemp: /tmp/x.1: Operation not permitted":                                            false,
		"open /Users/a/bind/listen.txt: operation not permitted":                               false,
		"sandbox-exec: sandbox_apply: Operation not permitted":                                 false,
		"EPERM: operation not permitted, open '/Users/a/.npmrc'":                               false,
		"want bind to fail": false,
		"    x_test.go:9: listen tcp 127.0.0.1:80: bind: address already in use": false,
	} {
		if got := verify.PortRefusal([]byte(line)); got != want {
			t.Errorf("PortRefusal(%q) = %v", line, got)
		}
	}
}

// The note stands only where a port was refused and opening the ports would help.
func TestTheNoteOfAPort(t *testing.T) {
	t.Parallel()
	refused := verify.Done{Code: 1, Refused: true, Port: true}
	for name, c := range map[string]struct {
		req  verify.Request
		done verify.Done
		want bool
	}{
		"left to CI":          {verify.Request{Access: "closed", ToCI: true}, refused, true},
		"blocked":             {verify.Request{Access: "closed"}, refused, true},
		"a folder":            {verify.Request{Access: "closed", ToCI: true}, verify.Done{Code: 1, Refused: true}, false},
		"open already":        {verify.Request{Access: "open", ToCI: true}, refused, false},
		"closed for a reason": {verify.Request{Access: "closed", ToCI: true, AccessNote: "because"}, refused, false},
		"in a container":      {verify.Request{Access: "closed", Place: verify.InContainer}, refused, false},
		"begun before":        {verify.Request{}, refused, false},
		"it passed":           {verify.Request{Access: "closed"}, verify.Done{Port: true}, false},
	} {
		p := &project{files: map[string]string{".ai/profiles/a/verify.sh": ""}}
		p.answer = func(string) verify.Done { return c.done }
		c.req.Profiles, c.req.FullRun = []string{"a"}, "local"
		report := p.run(t, c.req)
		if got := strings.Contains(report.Section(), artifacts.NeedsPort); got != c.want {
			t.Errorf("%s: %v\n%s", name, got, report.Section())
		}
	}
}
