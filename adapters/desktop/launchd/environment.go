package launchd

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
)

var (
	// added are searched after the folders of whoever turned it on, where they are not among them.
	// Those that begin with "~/" are the person's own.
	added = []string{"~/.local/bin", "/opt/homebrew/bin", "/usr/local/bin", "/usr/bin", "/bin", "/usr/sbin", "/sbin"}
	// folders are variables that name a folder, and go along only as an absolute path.
	folders = []string{"GH_CONFIG_DIR", "GLAB_CONFIG_DIR", "XDG_CONFIG_HOME"}
	proxies = []string{"HTTPS_PROXY", "HTTP_PROXY", "NO_PROXY", "https_proxy", "http_proxy", "no_proxy"}
	// tools are the programs Reel finds in its PATH.
	tools = []string{"claude", "git", "gh", "glab"}
)

// Environment is what a Reel started at login is given, of the environment getenv reads. A folder
// of PATH under one of temps is left out: it is gone by the next login. leftOut names the proxy
// variables that may hold a password, which a file is not to keep.
func Environment(getenv func(string) string, home string, temps []string) (env map[string]string, leftOut []string) {
	var path []string
	take := func(dir string) {
		if !slices.Contains(path, dir) {
			path = append(path, dir)
		}
	}
	for _, dir := range filepath.SplitList(getenv("PATH")) {
		if !filepath.IsAbs(dir) || slices.ContainsFunc(temps, func(temp string) bool { return under(dir, temp) }) {
			continue
		}
		if info, err := os.Stat(dir); err != nil || !info.IsDir() {
			continue
		}
		take(filepath.Clean(dir))
	}
	for _, dir := range added {
		if rest, own := strings.CutPrefix(dir, "~/"); own {
			dir = filepath.Join(home, rest)
		}
		take(dir)
	}
	env = map[string]string{"PATH": strings.Join(path, string(filepath.ListSeparator))}
	if lang := getenv("LANG"); lang != "" {
		env["LANG"] = lang
	}
	for _, name := range folders {
		if value := getenv(name); filepath.IsAbs(value) {
			env[name] = value
		}
	}
	for _, name := range proxies {
		switch value := getenv(name); {
		case value == "":
		case strings.Contains(value, "@"):
			leftOut = append(leftOut, name)
		default:
			env[name] = value
		}
	}
	return env, leftOut
}

// under reports whether dir is temp or lies in it, through links too.
func under(dir, temp string) bool {
	real := func(path string) string {
		if to, err := filepath.EvalSymlinks(path); err == nil {
			return to
		}
		return filepath.Clean(path)
	}
	rel, err := filepath.Rel(real(temp), real(dir))
	return err == nil && filepath.IsLocal(rel)
}

// Missing are the tools Reel runs that are not found in path.
func Missing(path string) []string {
	var out []string
	for _, tool := range tools {
		if !slices.ContainsFunc(filepath.SplitList(path), func(dir string) bool {
			info, err := os.Stat(filepath.Join(dir, tool))
			return err == nil && info.Mode().IsRegular() && info.Mode().Perm()&0o111 != 0
		}) {
			out = append(out, tool)
		}
	}
	return out
}
