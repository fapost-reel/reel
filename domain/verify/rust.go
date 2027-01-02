package verify

// The rust profile without a script of the project's, as Jig's module runs it (profiles/rust.ts):
// cargo fmt, clippy and test, narrowed to the crates the changed paths belong to.

import (
	"context"
	"encoding/json"
	"maps"
	"path"
	"regexp"
	"slices"
	"strings"
)

var (
	// cargoWide can change every crate: the lockfile, cargo's own settings, the toolchain pin.
	cargoWide = []string{"Cargo.lock", ".cargo/*", "rust-toolchain*"}
	crateLine = regexp.MustCompile(`^\s*name\s*=\s*(?:"([^"]*)"|'([^']*)')`)

	// What cargo says of a set-up that no repair mends, in a text without line ends.
	cargoNoCrate = regexp.MustCompile("attempting to make an HTTP request, but \\S+ was specified|you are in the offline mode|" +
		"can't check for updates in offline mode|note: offline mode \\(via|you're using offline mode")
	// cargoOwnPath is a dependency by a path, and no registry: the change wrote it.
	cargoOwnPath = regexp.MustCompile("location searched: (?:<tree>|/)|help: package `[^`]+` exists at `")
	cargoNoTool  = regexp.MustCompile("The system library .{1,100}? required by crate|linker `cc` not found|" +
		`ld: library '?[^ ']+'? not found|ld: library not found for|invalid active developer path`)
	cargoOtherRust = regexp.MustCompile("is not supported by the following package|cannot be built because it requires rustc|" +
		"this version of Cargo is older than the|not stabilized in this version of Cargo|does not understand this lock file|" +
		"requires `-Znext-lockfile-bump`")
	// cargoSettings are the files that name a component, as ruff.toml names ruff.
	cargoSettings = map[string][]string{"rustfmt": {"rustfmt.toml", ".rustfmt.toml"}, "clippy": {"clippy.toml", ".clippy.toml"}}
	// cargoSetUp are the lines of a long output that may hold a part of any of these.
	cargoSetUp = regexp.MustCompile(cargoNoCrate.String() + "|" + cargoOtherRust.String() +
		"|location searched:|help: package `|The system library|linker `cc` not found|ld: library|invalid active developer path")
)

// cargoLacks says why cargo could not build for want of what a check does not bring, "" for a failure
// that is the change's.
func cargoLacks(output string) string {
	output = strings.Join(strings.Fields(plain(output)), " ")
	switch {
	case cargoOtherRust.MatchString(output):
		return "the project asks for another version of Rust than the one installed"
	case cargoNoCrate.MatchString(output) && !cargoOwnPath.MatchString(output):
		return "a crate the project asks for is not in the tree; a check installs nothing, and what cargo keeps in the home folder " +
			"it does not read: cargo vendor puts the crates into the project, and a folder git does not keep comes into a run's tree only by worktree.carry"
	case cargoNoTool.MatchString(output):
		return "the build misses a library or a tool of this Mac"
	}
	return ""
}

// vendored says whether a path lies in a folder of other people's crates.
func vendored(name string) bool {
	return strings.HasPrefix(name, "vendor/") || strings.Contains(name, "/vendor/")
}

// cargoManifest is a manifest of a crate or a workspace of the project.
func cargoManifest(name string) bool { return path.Base(name) == "Cargo.toml" && !vendored(name) }

// crateName is the name a manifest declares in its [package] section; ok is false for one without it,
// a bare root of a workspace.
func crateName(manifest string) (name string, ok bool) {
	in := false
	for line := range strings.SplitSeq(manifest, "\n") {
		if strings.HasPrefix(line, "[") {
			in = strings.HasPrefix(line, "[package]")
			ok = ok || in
		} else if found := crateLine.FindStringSubmatch(line); in && name == "" && found != nil {
			name = found[1] + found[2]
		}
	}
	return name, ok
}

// crates are the names of the crates the project declares, by their folders.
func (c *checks) crates() (map[string]string, error) {
	out := map[string]string{}
	for name, link := range c.files {
		if link || !cargoManifest(name) {
			continue
		}
		text, err := c.read(name)
		if err != nil {
			return nil, err
		}
		if crate, ok := crateName(text); ok {
			out[path.Dir(name)] = crate
		}
	}
	return out, nil
}

// cargoTests is what a changed path reaches: the crate it lies in, all of them for a file of the
// workspace or one outside any crate.
func cargoTests(crates map[string]string) func(string) []string {
	return func(name string) []string {
		switch {
		case matches(name, docFiles...):
			return nil
		case matches(name, cargoWide...) || vendored(name):
			return []string{all}
		}
		for dir := path.Dir(name); ; dir = path.Dir(dir) {
			if crate, ok := crates[dir]; ok && crate != "" {
				return []string{crate}
			} else if ok || dir == "." {
				return []string{all}
			}
		}
	}
}

// cargoMembers are the crates of the workspace of the root as cargo tells them, nil when it cannot:
// its own words then say what is wrong. A crate of the tree may be of another workspace.
func cargoMembers(answer []byte) (names []string) {
	var said struct{ Packages []struct{ Name string } }
	if json.Unmarshal(answer, &said) != nil {
		return nil
	}
	for _, p := range said.Packages {
		names = append(names, p.Name)
	}
	return names
}

func (c *checks) rustModule(ctx context.Context, r *result, rows []row, s *scope) error {
	crates, err := c.crates()
	if err != nil {
		return err
	}
	// selected are the crates a narrowed run passes to cargo; nothing and whole say why it has none.
	var selected []string
	note, nothing, whole := "", "", ""
	if s != nil {
		filters, more := s.selected(cargoTests(crates))
		names := slices.Collect(maps.Values(crates))
		unknown := slices.IndexFunc(filters, func(f string) bool { return !slices.Contains(names, f) })
		switch {
		case len(filters) == 0:
			nothing = "no changed file affects this check"
		case slices.Equal(filters, []string{all}):
			whole = "full (root manifest, lockfile, toolchain pin or a file outside any crate changed)"
		case unknown >= 0:
			whole = "crate '" + quoted(filters[unknown]) + "' not declared"
		default:
			selected, note = filters, more
		}
	}

	m := &module{checks: c, ctx: ctx, r: r, rows: rows, s: s, keep: cargoSetUp,
		// cargo and rustup fetch nothing.
		env: []string{"CARGO_NET_OFFLINE=true", "RUSTUP_AUTO_INSTALL=0"},
		// What is built lies outside the tree, where the agent could have put it.
		dirs: []string{"CARGO_TARGET_DIR"}}
	m.cause = cargoLacks

	// Each question of cargo is put once, when the first check would start.
	type answer struct {
		done Done
		ok   bool
	}
	answers := map[string]answer{}
	ask := func(args ...string) answer {
		key := strings.Join(args, " ")
		a, asked := answers[key]
		if !asked {
			a.done, a.ok = m.ask(args...)
			answers[key] = a
		}
		return a
	}
	found, looked := false, false
	// cargo says whether a check may go on: its version is the line's note.
	cargo := func(label, component, question string) (version string, ok bool) {
		if !looked {
			there, ok := m.found(label, "cargo")
			if !ok {
				return "", false
			}
			found, looked = there, true
		}
		if !found {
			m.unmet = "cargo not found in $PATH; what is installed in the home folder the sandbox does not read"
			return "", true
		}
		// A plan starts no tool.
		if !c.explain {
			switch a := ask("cargo", "--version"); {
			case !a.ok:
				m.unanswered(label, "the question which cargo this is")
				return "", false
			case a.done.Code != 0:
				m.unmet = "cargo does not start here: rustup finds no toolchain; what it keeps in the home folder a check does not read"
				return "", true
			case component == "":
				return firstLine(a.done.Output), true
			}
		} else if component == "" {
			return "", true
		}
		a := ask("cargo", question, "--version")
		switch {
		case !a.ok:
			m.unanswered(label, "the question whether "+component+" is installed")
			return "", false
		case a.done.Code != 0:
			for _, file := range slices.Sorted(maps.Keys(c.files)) {
				if !vendored(file) && slices.Contains(cargoSettings[component], path.Base(file)) {
					m.unmet = "the project has " + quoted(file) + ", but " + component + " is not installed and a check installs nothing"
					return "", true
				}
			}
			// Its question may fail for another reason, so this is no proof that it is not there.
			m.lacking(label, component+" not installed", false)
			return "", false
		}
		return firstLine(a.done.Output), true
	}

	// packages are the arguments for the selected crates that the workspace of the root holds, and the
	// line's note; ok is false when the check has its line.
	packages := func(label string) (args []string, more string, ok bool) {
		if selected == nil {
			return nil, "", true
		}
		members := selected
		if !c.explain && m.unmet == "" {
			a := ask("cargo", "metadata", "--no-deps", "--format-version", "1")
			if !a.ok {
				m.unanswered(label, "the question which crates the workspace has")
				return nil, "", false
			}
			if told := cargoMembers(a.done.Output); a.done.Code == 0 && told != nil {
				members = told
			}
		}
		var in []string
		outside := ""
		for _, crate := range selected {
			if slices.Contains(members, crate) {
				in, args = append(in, crate), append(args, "-p", crate)
			} else if outside == "" {
				outside = "crate '" + quoted(crate) + "' is not of the root workspace"
			}
		}
		if len(in) == 0 {
			m.wide(label, outside)
			return nil, "", false
		}
		more = ", scope: crates " + strings.Join(in, ",")
		if outside != "" {
			return args, more + ", " + outside + ", full set left to CI", true
		}
		return args, more + note, true
	}

	for _, check := range []struct{ role, label, component, question string }{
		{"style", "style (cargo fmt)", "rustfmt", "fmt"},
		{"lint", "lint (cargo clippy)", "clippy", "clippy"},
		{"tests", "tests (cargo test)", "", ""},
	} {
		m.unmet = ""
		switch {
		case m.dropped(check.role, check.label):
		case nothing != "":
			r.skip(check.label, "scope: "+nothing)
		case whole != "":
			m.wide(check.label, whole)
		default:
			version, ok := cargo(check.label, check.component, check.question)
			if !ok {
				continue
			}
			if args, more, ok := packages(check.label); ok {
				m.check(check.role, check.label, version+more, []string{"cargo"}, args)
			}
		}
	}
	return m.err
}
