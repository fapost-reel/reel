package claudecode

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

// swiftProfile is the profile.yaml of Jig's swift profile.
const swiftProfile = `name: swift
detect: [Package.swift]
scope: [changed, map, explain, environment]
checks: [build, tests]
checks.build.command: swift
checks.build.full: build
checks.tests.command: swift
checks.tests.full: test
`

// swiftBuilds bounds the builds of these cases that run side by side: each takes a machine.
var swiftBuilds = make(chan struct{}, 2)

// swiftPackage is a package with a library, a program and a test of each kind. want is what both tests
// expect two() to give.
func swiftPackage(manifest, library, want string) map[string]string {
	if manifest == "" {
		manifest = `let package = Package(name: "Tiny", targets: [.target(name: "Tiny"),
    .executableTarget(name: "tiny-tool", dependencies: ["Tiny"]), .testTarget(name: "TinyTests", dependencies: ["Tiny"])])`
	}
	return map[string]string{
		".ai/profiles/swift/profile.yaml": swiftProfile, ".gitignore": ".build\n",
		"Package.swift":                "// swift-tools-version:5.9\nimport PackageDescription\n" + manifest + "\n",
		"Sources/Tiny/Tiny.swift":      library,
		"Sources/tiny-tool/main.swift": "import Tiny\nprint(two())\n",
		"Tests/TinyTests/T.swift": "import XCTest\nimport Testing\n@testable import Tiny\n" +
			"final class T: XCTestCase { func testTwo() { XCTAssertEqual(two(), " + want + ") } }\n" +
			"@Test func twoIsTwo() { #expect(two() == " + want + ") }\n",
	}
}

const twoLibrary = "public func two() -> Int { 2 }\n"

// swiftCommand is the profile with another command for a role, which the script passes on as it is. With
// true a case builds only in the role it asserts.
func swiftCommand(profile, role, command string) string {
	return strings.Replace(profile, "checks."+role+".command: swift", "checks."+role+".command: "+command, 1)
}

// needsSwift skips where a node finds no swift or this Mac has no Xcode, whose XCTest a package's tests need.
func needsSwift(t *testing.T) {
	t.Helper()
	installed(t, "swift")
	if err := exec.Command("/usr/bin/xcrun", "--find", "xctest").Run(); err != nil {
		t.Skip("this Mac has no Xcode")
	}
}

// xcrunPath is where the state of an attempt holds the answers of xcrun that Reel gave a command.
const xcrunPath = "checks/REEL_SWIFT/xcrun_db"

// xcrunAsked are the answers of xcrun of xcrunAnswers, and who finds them.
var xcrunAsked struct {
	sync.Once
	ok bool
}

// xcrunAnswers is the file of answers that Reel itself asks xcrun for. The first case to ask runs a check in
// the real sandbox, which goes red when Reel gave its command no answers, and it has to pass. Nothing is
// compiled there.
func xcrunAnswers(t *testing.T) string {
	t.Helper()
	answers := filepath.Join(builtDir, "xcrun_db")
	xcrunAsked.Do(func() {
		files := swiftPackage("", twoLibrary, "2")
		files[".ai/profiles/swift/profile.yaml"] = swiftCommand(swiftCommand(swiftProfile, "build", "/bin/sh look.sh"), "tests", "true")
		// The keys of two questions that the script of a command does not ask by itself.
		files["look.sh"] = `grep -aq 'metal|' "$xcrun_db" && grep -aq 'xros|' "$xcrun_db" || { echo "no answers of xcrun came"; exit 1; }
`
		f := stacking(t, files, "swift")
		f.runtime.Sandbox = &copying{Sandbox: f.runtime.Sandbox, path: xcrunPath, to: answers}
		verdict(t, f, "swift: tests (swift test): pass (", "passed")
		xcrunAsked.ok = true
	})
	if !xcrunAsked.ok {
		t.Fatal("a check did not find the answers of xcrun")
	}
	return answers
}

// swiftRun is a verification of the files whose commands find xcrun's answers ready, so that Reel's own
// question of them is answered at once.
func swiftRun(t *testing.T, files map[string]string) *fixtureRun {
	t.Helper()
	needsSwift(t)
	// Asked for before a place among the builds is taken: the one who asks would otherwise wait for it.
	answers := xcrunAnswers(t)
	f := swiftRunCold(t, files)
	f.runtime.Sandbox = warmed{f.runtime.Sandbox, xcrunPath, answers}
	return f
}

// swiftRunCold is swiftRun where nothing is ready, as on a node.
func swiftRunCold(t *testing.T, files map[string]string) *fixtureRun {
	t.Helper()
	needsSwift(t)
	swiftBuilds <- struct{}{}
	t.Cleanup(func() { <-swiftBuilds })
	return stacking(t, files, "swift")
}

// untouched fails a test whose checks left something in the tree.
func untouched(t *testing.T, f *fixtureRun, names ...string) {
	t.Helper()
	for _, name := range names {
		if _, err := os.Lstat(filepath.Join(f.request.Tree, name)); !os.IsNotExist(err) {
			t.Errorf("%s is in the tree: %v", name, err)
		}
	}
	if left := git(t, f.request.Tree, "status", "--porcelain"); left != "" {
		t.Errorf("the tree was changed: %s", left)
	}
}

// primed puts a .build into the tree as a person's `swift package resolve` leaves it and worktree.carry
// copies it: made in another folder, which is gone when the checks run. The package is a repository of
// this machine, which git is told to take for the address the manifest names.
func primed(t *testing.T, f *fixtureRun, address string) {
	t.Helper()
	dep, _ := repository(t, map[string]string{
		"Package.swift": "// swift-tools-version:5.9\nimport PackageDescription\nlet package = Package(name: \"dep\", " +
			"products: [.library(name: \"Dep\", targets: [\"Dep\"])], targets: [.target(name: \"Dep\")])\n",
		"Sources/Dep/Dep.swift": "public func one() -> Int { 1 }\n",
	})
	git(t, dep, "tag", "1.0.0")
	other, own := realDir(t), realDir(t)
	for _, name := range strings.Split(git(t, f.request.Tree, "ls-files", "*.swift"), "\n") {
		text, err := os.ReadFile(filepath.Join(f.request.Tree, name))
		if err != nil {
			t.Fatal(err)
		}
		write(t, filepath.Join(other, name), string(text))
	}
	resolve := exec.Command("/usr/bin/swift", "package", "resolve", "--cache-path", filepath.Join(own, "cache"),
		"--config-path", filepath.Join(own, "config"), "--security-path", filepath.Join(own, "security"))
	resolve.Dir = other
	resolve.Env = []string{"PATH=/usr/bin:/bin", "HOME=" + own, "CFFIXED_USER_HOME=" + own, "GIT_CONFIG_NOSYSTEM=1",
		"GIT_CONFIG_COUNT=1", "GIT_CONFIG_KEY_0=url.file://" + dep + ".insteadOf", "GIT_CONFIG_VALUE_0=" + address}
	if out, err := resolve.CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	if out, err := exec.Command("/bin/cp", "-cR", filepath.Join(other, ".build"), filepath.Join(f.request.Tree, ".build")).CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	if err := os.RemoveAll(other); err != nil {
		t.Fatal(err)
	}
}

func TestASwiftProjectInTheRealSandbox(t *testing.T) {
	t.Parallel()
	const build, tests = "swift: build (swift build): ", "swift: tests (swift test): "
	const address = "https://dep.invalid/dep.git"
	outside := `let package = Package(name: "Tiny", dependencies: [.package(url: "` + address + `", from: "1.0.0")],
    targets: [.target(name: "Tiny", dependencies: [.product(name: "Dep", package: "dep")]),
    .executableTarget(name: "tiny-tool", dependencies: ["Tiny"]), .testTarget(name: "TinyTests", dependencies: ["Tiny"])])`

	t.Run("a red test of each kind", func(t *testing.T) {
		t.Parallel()
		files := swiftPackage("", twoLibrary, "3")
		files[".ai/profiles/swift/profile.yaml"] = swiftCommand(swiftProfile, "build", "true")
		f := swiftRun(t, files)
		res := verdict(t, f, tests+"fail (", "failed")
		for _, want := range []string{"XCTAssertEqual failed", "Expectation failed"} {
			if !strings.Contains(string(res.Artifact), want) {
				t.Errorf("no %q:\n%s", want, res.Artifact)
			}
		}
	})

	t.Run("an error of the compiler", func(t *testing.T) {
		t.Parallel()
		f := swiftRun(t, swiftPackage("", "public func two() -> Int { \"two\" }\n", "2"))
		res := verdict(t, f, tests+"fail (", "failed")
		if !strings.Contains(string(res.Artifact), build+"fail (") {
			t.Errorf("%s", res.Artifact)
		}
	})

	t.Run("a release build", func(t *testing.T) {
		t.Parallel()
		files := swiftPackage("", twoLibrary, "2")
		files[".ai/profiles/swift/profile.yaml"] = strings.Replace(swiftCommand(swiftProfile, "tests", "true"),
			"checks.build.full: build", "checks.build.full: build -c release", 1)
		verdict(t, swiftRun(t, files), build+"pass (", "passed")
	})

	// The build system starts clang too with the environment cleared, and the assembler's step writes a
	// temporary file. The state lies under Application Support, so its path holds a space. This is the cold
	// case: it finds no answers of xcrun ready, as a run on a node does not, so that a build which needs
	// what only a cold one writes is seen.
	t.Run("C, C++ and assembler", func(t *testing.T) {
		t.Parallel()
		files := swiftPackage(`let package = Package(name: "Tiny", targets: [.target(name: "C"), .target(name: "Tiny", dependencies: ["C"]),
    .executableTarget(name: "tiny-tool", dependencies: ["Tiny"]), .testTarget(name: "TinyTests", dependencies: ["Tiny"])])`,
			"import C\npublic func two() -> Int { Int(one() + size() + zero()) }\n", "2")
		files["Sources/C/include/c.h"] = "#ifdef __cplusplus\nextern \"C\" {\n#endif\nint one(void);\nint size(void);\nint zero(void);\n" +
			"#ifdef __cplusplus\n}\n#endif\n"
		files["Sources/C/one.c"] = "#include \"c.h\"\nint one(void) { return 1; }\n"
		files["Sources/C/size.cpp"] = "#include \"c.h\"\n#include <vector>\nint size(void) { return (int)std::vector<int>{7}.size(); }\n"
		files["Sources/C/zero.S"] = ".globl _zero\n.p2align 2\n_zero:\n#ifdef __arm64__\n mov w0, #0\n#else\n xorl %eax, %eax\n#endif\n ret\n"
		f := swiftRunCold(t, files)
		f.runtime.Data = filepath.Join(realDir(t), "Application Support", "a b'$x")
		res := verdict(t, f, tests+"pass (", "passed")
		if !strings.Contains(string(res.Artifact), build+"pass (") {
			t.Errorf("%s", res.Artifact)
		}
		untouched(t, f, ".build", "Package.resolved")
	})

	t.Run("a package that is not there", func(t *testing.T) {
		t.Parallel()
		f := swiftRun(t, swiftPackage(outside, "import Dep\npublic func two() -> Int { one() + one() }\n", "2"))
		res := verdict(t, f, tests+"blocked (the packages the project asks for are not in the tree", "blocked")
		for _, want := range []string{".build", "worktree.carry", build + "blocked ("} {
			if !strings.Contains(string(res.Artifact), want) {
				t.Errorf("no %q:\n%s", want, res.Artifact)
			}
		}
		untouched(t, f, ".build", "Package.resolved")
	})

	// The packages come from the carried .build and nothing it built does. The build role is a command
	// of the project's own, which looks at what the script set up and gets no flags of swift's.
	t.Run("carried packages", func(t *testing.T) {
		t.Parallel()
		// SwiftPM's state names the package by path as it was in the other folder.
		files := swiftPackage(strings.NewReplacer(`dependencies: [.package(url`, `dependencies: [.package(path: "In (a)/Local"), .package(url`,
			`[.product(name: "Dep", package: "dep")]`, `[.product(name: "Dep", package: "dep"), .product(name: "Local", package: "Local")]`).Replace(outside),
			"import Dep\nimport Local\npublic func two() -> Int { one() + here() }\n", "2")
		files["In (a)/Local/Package.swift"] = "// swift-tools-version:5.9\nimport PackageDescription\nlet package = Package(name: \"Local\", " +
			"products: [.library(name: \"Local\", targets: [\"Local\"])], targets: [.target(name: \"Local\")])\n"
		files["In (a)/Local/Sources/Local/L.swift"] = "public func here() -> Int { 1 }\n"
		files[".ai/profiles/swift/profile.yaml"] = swiftCommand(swiftProfile, "build", "/bin/sh look.sh")
		files["look.sh"] = `[ "$*" = build ] || { echo "it was given: $*"; exit 1; }
[ -x "$SWIFT_EXEC" ] || { echo "nothing was set up"; exit 1; }
[ -d "$REEL_SWIFT/build/checkouts/dep" ] || { echo "the packages did not come"; exit 1; }
[ ! -e "$REEL_SWIFT/build/out" ] && [ ! -e "$REEL_SWIFT/build/debug.yaml" ] || { echo "what was built came along"; exit 1; }
`
		f := swiftRun(t, files)
		primed(t, f, address)
		write(t, filepath.Join(f.request.Tree, ".build", "out", "planted"), "")
		write(t, filepath.Join(f.request.Tree, ".build", "debug.yaml"), "")
		res := verdict(t, f, tests+"pass (", "passed")
		if !strings.Contains(string(res.Artifact), build+"pass (") {
			t.Errorf("%s", res.Artifact)
		}
		untouched(t, f, "Package.resolved", filepath.Join(".build", "arm64-apple-macosx", "debug"))
	})

	// SwiftPM knows the project by the name of its folder, and a run's is another. A binary comes by https
	// alone, so the state is written here as SwiftPM leaves it.
	t.Run("a carried binary of the project's own", func(t *testing.T) {
		t.Parallel()
		const url, sum = "https://dep.invalid/B.zip", "73d48693ae5a942c5866c95d9bd31131879406092450c92205d39c45087de069"
		files := swiftPackage(`let package = Package(name: "Tiny", targets: [.binaryTarget(name: "B", url: "`+url+`", checksum: "`+sum+`"),
    .target(name: "Tiny"), .executableTarget(name: "tiny-tool", dependencies: ["Tiny"]), .testTarget(name: "TinyTests", dependencies: ["Tiny"])])`,
			twoLibrary, "2")
		files[".ai/profiles/swift/profile.yaml"] = swiftCommand(swiftProfile, "build", "true")
		f := swiftRun(t, files)
		write(t, filepath.Join(f.request.Tree, ".build", "artifacts", "myapp", "B", "B.xcframework", "Info.plist"), `<?xml version="1.0" encoding="UTF-8"?>
<plist version="1.0"><dict><key>AvailableLibraries</key><array/><key>CFBundlePackageType</key><string>XFWK</string>
<key>XCFrameworkFormatVersion</key><string>1.0</string></dict></plist>
`)
		write(t, filepath.Join(f.request.Tree, ".build", "workspace-state.json"), `{
  "object" : {
    "artifacts" : [
      {
        "kind" : {
          "xcframework" : {

          }
        },
        "packageRef" : {
          "identity" : "myapp",
          "kind" : "root",
          "location" : "/Users/x/MyApp",
          "name" : "Tiny"
        },
        "path" : "/Users/x/MyApp/.build/artifacts/myapp/B/B.xcframework",
        "source" : {
          "checksum" : "`+sum+`",
          "type" : "remote",
          "url" : "`+url+`"
        },
        "targetName" : "B"
      }
    ],
    "dependencies" : [

    ],
    "prebuilts" : [

    ]
  },
  "version" : 7
}`)
		verdict(t, f, tests+"pass (", "passed")
	})

	t.Run("the set-up fails", func(t *testing.T) {
		t.Parallel()
		f := swiftRun(t, swiftPackage("", twoLibrary, "2"))
		closed := filepath.Join(f.request.Tree, ".build", "checkouts", "x")
		write(t, closed, "")
		if err := os.Chmod(closed, 0); err != nil {
			t.Fatal(err)
		}
		verdict(t, f, tests+"blocked (swift is not set up: the packages of .build)", "blocked")
	})
}
