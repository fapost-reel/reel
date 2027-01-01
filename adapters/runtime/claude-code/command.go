package claudecode

import (
	"bytes"
	"cmp"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"slices"
	"strings"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/workspace"
)

// arguments are the CLI's. No instructions, skills, hooks or MCP servers of the project or the
// person reach it. Its permission checks are off: with reading closed it would refuse to write
// and still exit 0. That is only ever said to a CLI started by the sandbox.
func arguments(model, out string) []string {
	return append(append([]string{"-p", "--output-format", "stream-json", "--verbose", "--no-session-persistence"},
		confined(model)...), "--tools", tools, "--add-dir", out)
}

// tools are what an agent is offered, in a stage and in a conversation alike.
const tools = "Bash,Read,Edit,Write,Glob,Grep"

// readingTools are those of a conversation that changes no file.
const readingTools = "Bash,Read,Glob,Grep"

// confined are the flags of every start of the CLI.
func confined(model string) []string {
	return []string{
		"--model", model, "--setting-sources", "", "--strict-mcp-config", "--disable-slash-commands",
		"--permission-mode", "bypassPermissions",
	}
}

// personalEnv is built from nothing: whatever else the person's shell holds stays with it.
func personalEnv(program, home string, bins ...string) []string {
	name := os.Getenv("USER")
	if current, err := user.Current(); err == nil {
		name = current.Username
	}
	return []string{
		"HOME=" + home, "USER=" + name, "LOGNAME=" + name, "SHELL=/bin/zsh",
		"LANG=en_US.UTF-8", "TERM=dumb",
		"PATH=" + searchPath(program, bins...),
		"DISABLE_AUTOUPDATER=1", "CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC=1",
		// Else the CLI may swap a model the person cannot use for another without a word.
		"CLAUDE_CODE_DISABLE_MODEL_ACCESS_FALLBACK=1",
		"GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1", "GIT_TERMINAL_PROMPT=0",
	}
}

// searchPath is where a node's tools are found. bins, those of the tools a person chose, come first.
func searchPath(program string, bins ...string) string {
	return strings.Join(append(slices.Clone(bins), ""), ":") + filepath.Dir(program) + ":/opt/homebrew/bin:/opt/homebrew/sbin:/usr/bin:/bin:/usr/sbin:/sbin"
}

// loginFile is read by a login shell after the system's own start file, which on macOS puts the
// directories of /etc/paths first: an old tool there would win over the one a node was given. They
// are still searched, after the node's own.
const loginFile = "shell/.zprofile"

func loginText(program string, bins ...string) []byte {
	return []byte("export PATH='" + strings.ReplaceAll(searchPath(program, bins...), "'", `'\''`) + "':\"$PATH\"\n")
}

// nodeEnv keeps what a node's tools write for themselves in its state directory.
func nodeEnv(program, home, state string, bins ...string) []string {
	tmp := filepath.Join(state, "tmp")
	// zsh names its temporary files, a here-document's among them, from TMPPREFIX and never reads
	// TMPDIR for them. It is the beginning of a file's name, not a directory.
	return append(personalEnv(program, home, bins...),
		// Where Apple's git, clang, python3 and ruby in /usr/bin remember which tool each name stands for.
		// Their own place is closed to a node, and without one every start searches again, for 1 to 3 seconds.
		"xcrun_db="+filepath.Join(tmp, "xcrun_db"),
		"TMPDIR="+tmp, "CLAUDE_CODE_TMPDIR="+tmp, "TMPPREFIX="+filepath.Join(tmp, "zsh"),
		"ZDOTDIR="+filepath.Join(state, filepath.Dir(loginFile)),
		"XDG_CONFIG_HOME="+filepath.Join(state, "config"), "GOCACHE="+filepath.Join(state, "gocache"))
}

// env is nodeEnv for this attempt.
func (a *attempt) env() []string { return nodeEnv(a.program, a.home, a.limits.State, a.bins...) }

// homeDir is the person's home. A daemon may be started without HOME.
func homeDir() (string, error) {
	home := os.Getenv("HOME")
	if home == "" {
		current, err := user.Current()
		if err != nil {
			return "", err
		}
		home = current.HomeDir
	}
	return filepath.EvalSymlinks(home)
}

// override sets the named variables, leaving each name in the environment once: which of two
// wins is up to the reader.
func override(env []string, set ...string) []string {
	for _, pair := range set {
		name, _, _ := strings.Cut(pair, "=")
		env = slices.DeleteFunc(env, func(old string) bool { return strings.HasPrefix(old, name+"=") })
	}
	return append(env, set...)
}

// ownDir is what the CLI needs of its own installation.
func ownDir(program, home string) string {
	// An installed CLI lies in <its directory>/versions/<version>.
	own := filepath.Dir(program)
	if filepath.Base(own) == "versions" {
		own = filepath.Dir(own)
	}
	// A program put straight into the home directory must not open all of it.
	if own == home || own == string(filepath.Separator) {
		own = program
	}
	return own
}

// hosts are what the CLI reaches.
func (r *Runtime) hosts() []string {
	if len(r.Hosts) == 0 {
		return []string{"api.anthropic.com"}
	}
	return r.Hosts
}

// sealed are files that git as a rule ignores and that start programs of the person's: Claude Code's
// hooks, git hooks of lefthook, and what mise and direnv read.
var sealed = []string{
	"settings.local.json", "lefthook-local.", ".lefthook-local.", "mise.local.toml", ".mise.local.toml",
	".envrc.local", ".envrc.private",
}

// ignorable are places of such files that teams sometimes share, where a change is seen: they are closed
// where git ignores them. One that ends in a slash is a folder, closed whole where all of it is ignored.
var ignorable = []string{
	".claude/", ".claude/settings.json", ".mcp.json", ".husky/", ".lefthook-local/",
	".idea/", ".idea/workspace.xml", ".idea/watcherTasks.xml", ".idea/startup.xml", ".idea/runConfigurations/",
	".vscode/", ".vscode/tasks.json", ".vscode/launch.json", ".vscode/settings.json", ".cursor/", ".zed/",
	".mise/config.local.toml", ".config/mise/config.local.toml",
}

// notForNodes are the places that only Jig, a person and Reel itself write.
var notForNodes = []string{".ai/workspace", ".reel"}

// frozen is what of the tree is not written, and the links that stay. The person's own places are closed
// by their path too, so that their folder is not moved away and a file they linked is not written by
// its other name.
func frozen(tree string) (paths, links []string) {
	names := []string{".claude/settings.local.json"}
	// husky stands in the root or in a folder of a repository of several packages.
	for _, pattern := range []string{".husky", "*/.husky", "*/*/.husky"} {
		found, _ := fs.Glob(os.DirFS(tree), pattern)
		for _, dir := range found {
			if !strings.HasPrefix(dir, "node_modules/") && !strings.HasPrefix(dir, "vendor/") {
				names = append(names, dir+"/_")
			}
		}
	}
	paths = slices.Clone(notForNodes)
	for _, name := range names {
		at, passed := lies(tree, name)
		if at != "" {
			paths = append(paths, at)
		}
		links = append(links, passed...)
	}
	return paths, links
}

// lies is where a file of the tree really lies, or would, and the links that lead there: the sandbox
// refuses an attempt that names a file through one. It is "" outside the tree.
func lies(tree, name string) (at string, links []string) {
	at = "."
	for rest := strings.Split(name, "/"); len(rest) > 0; {
		part := rest[0]
		rest = rest[1:]
		next := filepath.Join(at, part)
		if !filepath.IsLocal(next) {
			return "", links
		}
		info, err := os.Lstat(filepath.Join(tree, next))
		switch {
		case errors.Is(err, fs.ErrNotExist):
		case err != nil:
			return "", links
		case info.Mode()&fs.ModeSymlink != 0:
			target, err := os.Readlink(filepath.Join(tree, next))
			if filepath.IsAbs(target) && err == nil {
				at = "."
				target, err = filepath.Rel(tree, target)
			}
			// A link that stands here twice leads round in a circle.
			if err != nil || slices.Contains(links, next) {
				return "", links
			}
			links = append(links, next)
			rest = append(strings.Split(target, "/"), rest...)
			continue
		case !info.IsDir() && len(rest) > 0:
			return "", links
		}
		at = next
	}
	if at == "." {
		return "", links
	}
	return at, links
}

// closeIgnored closes those of ignorable that git ignores as the attempt begins.
func (a *attempt) closeIgnored(git gitRun) error {
	var names []string
	for _, name := range ignorable {
		at, links := lies(a.limits.Tree, strings.TrimSuffix(name, "/"))
		if at == "" {
			continue
		}
		a.limits.Links = append(a.limits.Links, links...)
		// The slash has git take a folder that is not there for one.
		if strings.HasSuffix(name, "/") {
			at += "/"
		}
		names = append(names, at)
	}
	// A folder that is not there is closed with what would lie in it, or one built aside could take its place.
	shut := func(at string) {
		at = strings.TrimSuffix(at, "/")
		for dir := filepath.Dir(at); dir != "."; dir = filepath.Dir(dir) {
			if _, err := os.Lstat(filepath.Join(a.limits.Tree, dir)); errors.Is(err, fs.ErrNotExist) {
				at = dir
			}
		}
		a.limits.Frozen = append(a.limits.Frozen, at)
	}
	// ignored asks about names. code is 1 where it ignores none, 128 where one lies in a submodule.
	ignored := func(names ...string) (code int, err error) {
		out, err := git(append([]string{"-c", "core.quotePath=false", "check-ignore", "--"}, names...)...)
		var exit *exec.ExitError
		if errors.As(err, &exit) {
			code = exit.ExitCode()
		}
		if err != nil && code != 1 {
			return code, fmt.Errorf("%w: %w", errTree, err)
		}
		for at := range strings.Lines(string(out)) {
			shut(strings.TrimSuffix(at, "\n"))
		}
		return code, nil
	}
	code, err := ignored(names...)
	if code != 128 {
		return err
	}
	// What lies in a submodule is in no diff of the project either.
	for _, name := range names {
		switch code, err := ignored(name); {
		case code == 128:
			shut(name)
		case err != nil:
			return err
		}
	}
	return nil
}

// limits are what the CLI and everything it starts may touch, but for the provider's hosts, which are
// the CLI's alone.
func (r *Runtime) limits(attempt, program, home, tree, state string) workspace.Limits {
	read := []string{ownDir(program, home)}
	for _, place := range r.Read {
		// One that is not there is left out: the sandbox refuses an attempt that names it.
		if _, err := os.Lstat(place); !errors.Is(err, fs.ErrNotExist) {
			read = append(read, place)
		}
	}
	paths, links := frozen(tree)
	return workspace.Limits{
		Attempt: attempt, Tree: tree, State: state, Own: r.hosts(),
		Read:   read,
		Hidden: []string{".ai/config.local.yaml"}, Frozen: paths, Links: links,
		Sealed: slices.Clone(sealed),
	}
}

// prompt is the stage's instruction, the languages the person chose, then what only this request knows, then the project's
// knowledge. The instruction and the knowledge go in as they are. checks is the file with the output
// of the checks Reel ran, "" when it ran none.
func prompt(req executors.Request, state string, inputs []string, checks string) []byte {
	var p bytes.Buffer
	endLine := func() {
		if !bytes.HasSuffix(p.Bytes(), []byte("\n")) {
			p.WriteByte('\n')
		}
	}
	p.Write(req.Instruction)
	endLine()
	p.Write(req.Language)
	fmt.Fprintf(&p, "\n## This request\n\nStage: %s\n", req.Stage)
	if len(inputs) > 0 {
		p.WriteString("\nInput artifacts:\n")
		for i, path := range inputs {
			fmt.Fprintf(&p, "- %s: %s\n", req.Inputs[i].Kind, path)
		}
	}
	if checks != "" {
		fmt.Fprintf(&p, "\nReel ran the project's checks on this tree, now or, where their output says that it is carried, before. Their output: %s\n", checks)
	}
	out := filepath.Join(state, "out")
	fmt.Fprintf(&p, "\nResult file: %s\nQuestions file: %s\n", filepath.Join(out, resultFile(req.Output)), filepath.Join(out, questionsFile))
	if patched(req.Output) {
		p.WriteString("Reel adds the patch to the result file: describe the change there and include no diff.\n")
	}
	if len(req.Knowledge) > 0 {
		p.WriteString("\n<project-knowledge>\n")
		p.Write(req.Knowledge)
		endLine()
		p.WriteString("</project-knowledge>\n")
	}
	return p.Bytes()
}

const questionsFile = "questions.json"

func resultFile(kind artifacts.Kind) string { return cmp.Or(string(kind), "result") + ".md" }
