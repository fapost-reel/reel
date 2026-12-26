package verify

// The swift profile without a script of the project's, as Jig's module runs it (profiles/swift.ts): swift build
// and swift test, never narrowed, since swift test selects by the name of a test and not by a changed file.

import (
	"context"
	"regexp"
	"strings"
)

// swiftScript runs the words of the table, which are its arguments. It was tried in the sandbox as it is, and
// what it does is changed only with a new trial: how macOS moves these folders Apple does not document.
const swiftScript = `# What Swift writes outside goes into the folder of this command, which holds only what Reel put there:
# nothing of the sandbox is opened.
own=$REEL_SWIFT
stop() { echo "reel: swift is not set up: $1" >&2; exit 1; }
mkdir -p "$own/user" "$own/build" "$own/usr/bin" || stop "no folder of its own"
# xcrun, clang and SwiftPM each take the place of their cache from a variable of their own, and Foundation the home folder.
export xcrun_db="$own/xcrun_db" CFFIXED_USER_HOME="$HOME"
export CLANG_MODULE_CACHE_PATH="$own/clang" SWIFTPM_MODULECACHE_OVERRIDE="$own/modules"
# Foundation and the build system write into the temporary folder of macOS whatever TMPDIR says. This suffix
# of the folder leads them here; one .. for each of its folders, and more do no harm at the root.
export DIRHELPER_USER_DIR_SUFFIX="../../../../../../../..$own/user"
# /usr/bin/swift asks xcrun for the toolchain again, so the toolchain it stands for is taken.
swift=$(command -v swift) || stop "no swift"
case $swift in
/usr/bin/swift) swiftc=$(/usr/bin/xcrun --find swiftc) || stop "xcrun finds no swiftc" ;;
*) swiftc=$(readlink -f "$swift") && swiftc=${swiftc%/*}/swiftc ;;
esac
[ -x "$swiftc" ] || stop "no swiftc beside swift"
# The state lies under Application Support, so its paths are quoted.
quoted() { printf "'"; printf %s "$1" | sed "s/'/'\\\\''/g"; printf "'"; }
# A toolchain that holds, of each tool, a wrapper which starts it: the build system starts the compilers, the linker
# and the rest with the environment cleared, and the wrapper gives the variables back.
bin=${swiftc%/*}
wrapper=$(
	echo '#!/bin/sh'
	echo "export TMPDIR=$(quoted "$TMPDIR") DIRHELPER_USER_DIR_SUFFIX=$(quoted "$DIRHELPER_USER_DIR_SUFFIX")"
	echo "exec $(quoted "$bin")/\"\${0##*/}\" \"\$@\""
)
for f in "$bin"/* "${bin%/*}"/*; do
	if [ "$f" = "$bin" ]; then
		continue
	elif [ "${f%/*}" != "$bin" ]; then
		ln -s "$f" "$own/usr/" || stop "a link"
	elif [ -f "$f" ] && [ -x "$f" ]; then
		printf '%s\n' "$wrapper" > "$own/usr/bin/${f##*/}" || stop "a wrapper of a tool"
	else
		ln -s "$f" "$own/usr/bin/" || stop "a link"
	fi
done
chmod +x "$own/usr/bin/swiftc" && find "$own/usr/bin" -type f -exec chmod +x {} + || stop "a wrapper of a tool"
[ ! -x "$own/usr/bin/clang" ] || export CC="$own/usr/bin/clang"
export SWIFT_EXEC="$own/usr/bin/swiftc" PATH="$bin:$PATH"
# Of .build what SwiftPM fetched, binary artifacts among it: what the project built there is not believed.
for f in checkouts repositories registry artifacts prebuilts; do
	[ ! -d ".build/$f" ] || cp -R ".build/$f" "$own/build/" || stop "the packages of .build"
done
# Its state names by absolute paths of the folder it was made in the binary artifacts, which lead to the copy, and
# the packages inside the project, which lead to the tree: SwiftPM asks the network about all when one has moved.
# The project itself it names by its folder, in small letters, and downloads its binaries again under another name.
if [ -f .build/workspace-state.json ]; then
	to=$(printf %s "$own/build" | sed 's/[&#\\]/\\&/g')
	grep -oE '"/[^"]+"' .build/workspace-state.json | tr -d '"' | sort -u | while IFS= read -r old; do
		case $old in */.build/*) continue ;; esac
		here=${old#/}
		while [ ! -f "$here/Package.swift" ] && [ "$here" != "${here#*/}" ]; do here=${here#*/}; done
		[ ! -f "$here/Package.swift" ] || printf 's#"%s"#"%s"#\n' "$(printf %s "$old" | sed 's/[].[\*^$+?(){}|#]/\\&/g')" \
			"$(printf %s "$(pwd -P)/$here" | sed 's/[&#\\]/\\&/g')"
	done > "$own/moved" || stop "the packages of .build"
	root=$(pwd -P | tr '[:upper:]' '[:lower:]' | sed 's/.*\///; s/[&#\]/\\&/g')
	sed -E -f "$own/moved" -e '/"identity" : /N' -e "s#\"identity\" : \"[^\"]*\"(,\n *\"kind\" : \"root\")#\"identity\" : \"$root\"\1#" -e "s#\"/[^\"]*/\\.build/(artifacts|prebuilts)/#\"$to/\\1/#" .build/workspace-state.json > "$own/build/workspace-state.json" || stop "the packages of .build"
fi
# SwiftPM's own sandbox does not start inside Reel's, which closes the process already. A command of the table
# that is not swift's gets no flags. The index is for an editor, and clang is refused when it writes one.
case "$1 $2" in
"swift build" | "swift test" | "swift run" | "swift package")
	verb=$2
	shift 2
	set -- swift "$verb" --disable-sandbox --disable-index-store --scratch-path "$own/build" "$@"
	;;
esac
# SwiftPM writes the file where there is none, which would fail the check as a file the checks changed. One
# that is out of date is rewritten and does: the change has to hold it.
[ -e Package.resolved ] || new=1
"$@"
code=$?
[ -z "$new" ] || rm -f Package.resolved
exit $code
`

// swiftTools asks xcrun where the tools and the SDKs are that a build asks it for, and prints the file
// xcrun keeps the answers in. A command starts with a folder of its own, where xcrun would search anew, for
// seconds each time. Nothing of the project runs here. One question after another: side by side they lose
// answers. A question that fails is left out, which only costs that time.
const swiftTools = `export xcrun_db="$REEL_SWIFT/xcrun_db"
for tool in swift swiftc xctest metal vtool git; do /usr/bin/xcrun --find "$tool"; done >/dev/null 2>&1
for sdk in iphoneos appletvos watchos xros; do /usr/bin/xcrun --sdk "$sdk" --show-sdk-platform-path; done >/dev/null 2>&1
cat "$xcrun_db" 2>/dev/null
exit 0
`

// swiftAnswered runs its arguments where xcrun finds the answers Reel gave.
const swiftAnswered = `export xcrun_db="$REEL_SWIFT/xcrun_db"; exec "$@"`

var (
	// swiftSetUpFailed is what the script says of a step of its own.
	swiftSetUpFailed = regexp.MustCompile(`(?m)^reel: swift is not set up: .*`)
	swiftNoPackage   = regexp.MustCompile(`Failed to clone repository|fetch updates from remote repositories|` +
		`org\.swift\.swiftpm/repositories/|failed downloading '|failed (fetching|downloading) \S+ (releases list|version \S+ .{1,40}) from `)
	swiftOtherSwift    = regexp.MustCompile(`is using Swift tools version .{1,40}? but the installed version is`)
	swiftNoTests       = regexp.MustCompile(`no such module '(XCTest|Testing)'`)
	swiftNoBuildSystem = regexp.MustCompile(`Could not initialize build system`)
	swiftNoTools       = regexp.MustCompile(`You have not agreed to the Xcode license|invalid active developer path|unable to find utility`)
	// swiftSetUp are the lines of a long output that may hold any of these.
	swiftSetUp = regexp.MustCompile(swiftSetUpFailed.String() + "|" + swiftNoPackage.String() + "|" + swiftOtherSwift.String() +
		"|" + swiftNoTests.String() + "|" + swiftNoBuildSystem.String() + "|" + swiftNoTools.String())
)

// swiftLacks says why swift could not build for want of what a check does not bring, "" for a failure that is
// the change's.
func swiftLacks(output string) string {
	output = plain(output)
	switch {
	case swiftSetUpFailed.MatchString(output):
		return strings.TrimPrefix(swiftSetUpFailed.FindString(output), "reel: ")
	case swiftOtherSwift.MatchString(output):
		return "the project asks for another version of Swift than the one installed"
	case swiftNoPackage.MatchString(output):
		return "the packages the project asks for are not in the tree; a check installs nothing and goes to no network: " +
			"swift package resolve in the project's folder puts them into .build, which comes into a run's tree only by worktree.carry"
	case swiftNoTests.MatchString(output):
		return "the tests need Xcode, which this Mac's tools are not"
	case swiftNoBuildSystem.MatchString(output):
		return "the build system of the installed tools does not start"
	case swiftNoTools.MatchString(output):
		return "Xcode or its Command Line Tools are not set up"
	}
	return ""
}

// swiftReaches is what a changed path asks to run, by Jig's rule: anything but documentation may reach a build.
func swiftReaches(name string) []string {
	if matches(name, "*.md", "docs/*") {
		return nil
	}
	return []string{all}
}

func (c *checks) swiftModule(ctx context.Context, r *result, rows []row, s *scope) error {
	m := &module{checks: c, ctx: ctx, r: r, rows: rows, s: s, keep: swiftSetUp, cause: swiftLacks,
		// What is built and cached lies outside the tree, in a folder of each command.
		dirs: []string{"REEL_SWIFT"},
		wrap: func(args []string) []string { return append([]string{"/bin/sh", "-c", swiftScript, "sh"}, args...) }}
	documents := false
	if s != nil {
		filters, _ := s.selected(swiftReaches)
		documents = len(filters) == 0
	}

	// Each question is put once, when the first check would start.
	var version Done
	found, looked, asked, answered := false, false, false, false
	// swift says whether a check may go on: its version is the line's note.
	swift := func(label string) (string, bool) {
		if !looked {
			there, ok := m.found(label, "swift")
			if !ok {
				return "", false
			}
			found, looked = there, true
		}
		if !found {
			// Jig skips: a green profile beside it would hide that nothing ran.
			m.unmet = "swift not found in $PATH; what is installed in the home folder the sandbox does not read"
			return "", true
		}
		// A plan starts no tool.
		if c.explain {
			return "", true
		}
		if !asked {
			// Reel keeps the answers and gives each command a copy. They are never read back from a command
			// that ran code of the project, so nothing it wrote reaches the next.
			if tools, ok := m.ask("/bin/sh", "-c", swiftTools, "sh"); ok && tools.Code == 0 && len(tools.Output) > 0 {
				m.given = map[string]map[string][]byte{"REEL_SWIFT": {"xcrun_db": tools.Output}}
			}
			version, answered = m.ask("/bin/sh", "-c", swiftAnswered, "sh", "swift", "--version")
			asked = true
		}
		switch {
		case !answered:
			m.unanswered(label, "the question which swift this is")
			return "", false
		case version.Code != 0:
			// /usr/bin/swift is on every Mac, so this is how a missing Swift shows.
			m.unmet = "swift does not start here: Xcode or its Command Line Tools are missing or not set up"
			return "", true
		}
		return firstLine(version.Output), true
	}

	for _, check := range []struct{ role, label string }{{"build", "build (swift build)"}, {"tests", "tests (swift test)"}} {
		m.unmet = ""
		switch {
		case m.dropped(check.role, check.label):
		case documents:
			r.skip(check.label, "scope: only documentation changed")
		case s != nil:
			m.wide(check.label, "not narrowable")
		default:
			if note, ok := swift(check.label); ok {
				m.check(check.role, check.label, note, []string{"swift"}, nil)
			}
		}
	}
	return m.err
}
