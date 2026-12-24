package workspace

import "context"

// ScriptPrefix starts the id of every start of a script of a project: it marks its processes and
// names its tree, which only the one who started it removes.
const ScriptPrefix = "hook-"

// ScriptFile is a file as a person allowed it.
type ScriptFile struct {
	Path       string
	Executable bool
	Content    []byte
}

// Script is a start of one script that a person allowed. It runs with the person's own rights, so it
// is a type of its own: no field of Limits, and nothing a runtime holds, starts one.
type Script struct {
	// ID marks every process of the start.
	ID string
	// Dir is the root of the script's tree, its working directory.
	Dir string
	// Files are all that Folder of the tree is to hold, as they were allowed: what a checkout made of
	// them is not run. Path is the one that is started.
	Folder, Path string
	Files        []ScriptFile
	// Env are the script's own variables. The runner adds the person's HOME, USER, LOGNAME, SHELL,
	// LANG, TMPDIR, SSH_AUTH_SOCK and PATH, and nothing else of Reel's environment.
	Env []string
	// Keep is how many of the last bytes it prints are kept.
	Keep int
}

// ScriptProcess is a started script.
type ScriptProcess interface {
	// Done is closed when the script itself has ended. Descendants may still run until Stop.
	Done() <-chan struct{}
	// Code is the exit code once Done is closed, -1 when a signal ended it or nobody knows.
	Code() int
	// Output is the end of what was printed so far; after Stop, all that will be.
	Output() []byte
}

// Scripts runs the scripts a person allowed.
//
// A script may read and write all the person may, and reaches the network. Its processes carry the
// mark of its id, so that Alive and Stop find every one, a detached one and one that outlived Reel
// too. Nothing else is started this way: no agent, no project's check and no script of a gate.
type Scripts interface {
	StartScript(context.Context, Script) (ScriptProcess, error)
	// Alive reports whether a process of the start runs.
	Alive(ctx context.Context, id string) (bool, error)
	// Stop kills every process of the start. It returns nil only when none is left.
	Stop(ctx context.Context, id string) error
}
