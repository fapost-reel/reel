package verify

// Where the checks run: in the sandbox of this Mac, or in the container the project lives in. Here
// is what follows from a container, and the signs of one that Reel cannot run checks in yet, as
// Jig's runenv reads them.

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
)

// InContainer is Request.Place for checks that run in the project's container.
const InContainer = "container"

// Unplaced is the report of checks that could not run where they are to run: nothing ran, or what
// ran says nothing of the change. A person looks.
func Unplaced(reason string) Report {
	// Not by r.line, which would name the check a second time.
	r := &result{profile: "checks", lines: []line{{state: "blocked", text: "checks: blocked (" + reason + ")", check: "checks", note: reason}}}
	return Report{Verdict: Blocked, results: []*result{r}, contained: true}
}

// unanswered are the words of a service that does not answer. In a container the network is open,
// so they are of the set-up and no fault of the change.
var unanswered = []*regexp.Regexp{
	regexp.MustCompile(`SQLSTATE\[\w+\] \[2002\]`),
	regexp.MustCompile(`could not translate host name|Temporary failure in name resolution|getaddrinfo|php_network_getaddresses|dial (tcp|udp).*no such host`),
	regexp.MustCompile(`(?i)(SQLSTATE|mysql|mariadb|postgres|pgsql|redis|mongo|database|connection to server).*Connection refused`),
	regexp.MustCompile(`(?i)Connection refused.*(SQLSTATE|mysql|mariadb|postgres|pgsql|redis|mongo|database)`),
	regexp.MustCompile(`dial tcp [^ ]*:(3306|5432|6379|27017): connect: connection refused`),
}

// ContainerRefusal is Refusal for a command in a container: a service it needs did not answer.
func ContainerRefusal(line []byte) bool {
	return slices.ContainsFunc(unanswered, func(shape *regexp.Regexp) bool { return shape.Match(line) })
}

const (
	unansweredNote     = "a service it needs did not answer in the container"
	lateUnansweredNote = "out of time, and " + unansweredNote
	// scriptNote is of a project's own verify.sh, which reads files that stay on this Mac.
	scriptNote = "Reel does not run a project's own verify.sh in a container yet; choose this Mac for the checks in the project's settings"
	// containedNote is of a test that would be run in a copy of the tree, which the container has not.
	containedNote = "Reel does not run a risk test in a container yet"
)

// refusable says whether something can refuse what a check asks: a sandbox of a known access, or a
// container whose services may be down.
func (c *checks) refusable() bool { return c.req.Access != "" || c.req.Place != "" }

// refusal is the note of a refused check, late that of one that then hung.
func (c *checks) refusal() (note, late string) {
	if c.req.Place != "" {
		return unansweredNote, lateUnansweredNote
	}
	return refusedNote, lateNote
}

// ComposeFiles are the names a compose file of a project has, the first that is there counts.
var ComposeFiles = []string{"compose.yaml", "compose.yml", "docker-compose.yaml", "docker-compose.yml"}

// Signs are the reasons to believe the project lives in a container that Reel cannot run checks in
// yet, "" for none. tree holds the files of a commit, so that no agent changes the answer; of them
// the compose file is read. dbHost is the DB_HOST of the project's .env, "" for none.
func Signs(tree Tree, dbHost string) (string, error) {
	files := tree.Files()
	var signs []string
	if i := slices.IndexFunc(ComposeFiles, func(name string) bool { _, ok := files[name]; return ok }); i >= 0 {
		file := ComposeFiles[i]
		if files[file] {
			signs = append(signs, file+" is a link, which is not read")
		} else {
			content, err := tree.Read(file)
			if err != nil {
				return "", err
			}
			c := composeRead(string(content))
			switch mounted := sorted(c.mounts); {
			case len(mounted) == 1:
				signs = append(signs, fmt.Sprintf("the service %s in %s mounts the project", mounted[0], file))
			case len(mounted) > 1:
				signs = append(signs, fmt.Sprintf("%d services in %s mount the project (%s)", len(mounted), file, strings.Join(mounted, ",")))
			}
			if unread := sorted(c.unread); len(unread) > 0 {
				signs = append(signs, strings.Join(unread, ",")+" in "+file+" mounts the project in a form Reel does not read (long syntax, $PWD or a flow list)")
			}
			if dbHost != "" && slices.Contains(c.services, dbHost) {
				signs = append(signs, fmt.Sprintf(".env sets DB_HOST=%s, a service in %s", quoted(dbHost), file))
			}
		}
	}
	has := func(name, folder string) bool {
		for file := range files {
			if file == name || folder != "" && strings.HasPrefix(file, folder) {
				return true
			}
		}
		return false
	}
	if has(".devcontainer.json", ".devcontainer/") {
		signs = append(signs, "a devcontainer is defined")
	}
	if has(".ddev", ".ddev/") {
		signs = append(signs, "a DDEV project (.ddev/)")
	}
	if has(".lando.yml", "") {
		signs = append(signs, "a Lando project (.lando.yml)")
	}
	return strings.Join(signs, "; "), nil
}

func sorted(names []string) []string {
	names = slices.Clone(names)
	slices.Sort(names)
	return slices.Compact(names)
}

type compose struct {
	services []string
	// mounts are the services with a short volume of the project's folder, unread those with one that
	// seems to mount it in another form.
	mounts, unread []string
}

var (
	composeSkip    = regexp.MustCompile(`^[ \t]*(#|$)`)
	composeTop     = regexp.MustCompile(`^services:[ \t]*(#.*)?$`)
	composeFlow    = regexp.MustCompile(`^volumes:[ \t]*\[`)
	composeFlowDot = regexp.MustCompile(`(["\[, ]\./?:|PWD)`)
	composeKeyEnd  = regexp.MustCompile(`:.*$`)
)

func unquoted(s string) string {
	s = strings.Trim(s, " \t")
	if s != "" && (s[0] == '"' || s[0] == '\'') {
		s = s[1:]
	}
	if s != "" && (s[len(s)-1] == '"' || s[len(s)-1] == '\'') {
		s = s[:len(s)-1]
	}
	return s
}

// composeRead takes from a compose file what the signs need. It reads the subset compose files are
// written in and is no YAML parser: what it cannot read becomes a sign, the cautious side.
func composeRead(text string) (c compose) {
	inServices, inVolumes := false, false
	service, serviceIndent, keyIndent := "", -1, -1
	for full := range strings.SplitSeq(text, "\n") {
		full = strings.TrimSuffix(full, "\r")
		if composeSkip.MatchString(full) {
			continue
		}
		line := strings.TrimLeft(full, " ")
		indent := len(full) - len(line)
		if indent == 0 {
			inServices, inVolumes = composeTop.MatchString(line), false
			service, serviceIndent, keyIndent = "", -1, -1
			continue
		}
		if !inServices {
			continue
		}
		if serviceIndent < 0 {
			serviceIndent = indent
		}
		switch {
		case indent < serviceIndent:
			continue
		case indent == serviceIndent:
			service, keyIndent, inVolumes = unquoted(composeKeyEnd.ReplaceAllString(line, "")), -1, false
			c.services = append(c.services, service)
			continue
		}
		if keyIndent < 0 {
			keyIndent = indent
		}
		if indent == keyIndent && !strings.HasPrefix(line, "- ") {
			inVolumes = strings.HasPrefix(line, "volumes:")
			if inVolumes && composeFlow.MatchString(line) && composeFlowDot.MatchString(line) {
				c.unread = append(c.unread, service)
			}
			continue
		}
		if indent < keyIndent || !inVolumes {
			continue
		}
		if item, ok := strings.CutPrefix(line, "- "); ok {
			v := unquoted(item)
			p := strings.Split(v, ":")
			switch {
			case (p[0] == "." || p[0] == "./") && len(p) >= 2 && p[1] != "":
				c.mounts = append(c.mounts, service)
				continue
			case strings.Contains(p[0], "PWD"):
				c.unread = append(c.unread, service)
				continue
			}
			line = v
		}
		if source, ok := strings.CutPrefix(strings.TrimPrefix(line, "- "), "source:"); ok {
			if v := unquoted(source); v == "." || v == "./" || strings.Contains(v, "PWD") {
				c.unread = append(c.unread, service)
			}
		}
	}
	return c
}
