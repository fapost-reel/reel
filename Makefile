UI := adapters/delivery/laravel
NOTICES := adapters/desktop/macos

.PHONY: build program demo rehearse-release next main follow stable mac tools

build: tools
	npm --prefix $(UI) ci
	npm --prefix $(UI) run build
	$(if $(filter Darwin,$(shell uname)),$(MAKE) notices)
	go build -trimpath -o bin/reel ./cmd/reel

# What CI makes of a release, in bin/release/: the program of "build" with the licences, its checksum,
# and a try of the archive. Nothing is published by it. Both programs are built for the oldest macOS that
# scripts/install.sh admits, not for the one of this Mac.
LEAST := $(shell sed -n 's/^least=//p' scripts/install.sh)
program: export MACOSX_DEPLOYMENT_TARGET := $(LEAST).0
# Go links and compiles C anew for another oldest macOS only where these flags say it.
program: export CGO_CFLAGS := -O2 -g -mmacosx-version-min=$(LEAST).0
program: export CGO_LDFLAGS := -O2 -g -mmacosx-version-min=$(LEAST).0
program: build
	scripts/pack-program

# What a build needs, named all at once before npm or swiftc fail in their own words.
tools:
	@scripts/build-tools

# The program that shows macOS notifications, and its icon, which go build takes into reel. It is
# signed where it is installed. swiftc does not read MACOSX_DEPLOYMENT_TARGET by itself. Without it Reel says on its page that it was built without it.
.PHONY: notices
notices:
	swiftc $${MACOSX_DEPLOYMENT_TARGET:+-target arm64-apple-macosx$$MACOSX_DEPLOYMENT_TARGET} -O -o $(NOTICES)/built/Reel $(NOTICES)/program/main.swift $(NOTICES)/program/address.swift
	mkdir -p bin
	swift $(NOTICES)/icon/icon.swift bin/Reel.iconset
	iconutil -c icns -o $(NOTICES)/built/Reel.icns bin/Reel.iconset

# A daemon on a directory of its own, the browser on it, and runs of a fake executor that appear one
# step at a time. The file "demo" keeps the daemon from carrying those runs out itself. Its port is not
# the usual one, so a Reel already running is left alone. Ctrl+C stops it.
PORT ?= 4748
DELAY ?= 400ms

demo: build
	@dir=$$(mktemp -d /tmp/reel-demo.XXXXXX) || exit 1; \
	touch "$$dir/demo"; \
	bin/reel serve --data "$$dir" --port $(PORT) & pid=$$!; \
	trap 'kill $$pid 2>/dev/null' EXIT; \
	sleep 1; kill -0 $$pid || exit 1; \
	go run ./cmd/reel-demo --data "$$dir" --delay $(DELAY) && wait $$pid

# The next release tried on temporary records before it is merged: the last one starts, switches to this
# tree, goes back and switches again. KEEP=1 leaves the folder; OLD= and NEW= take programs already built.
rehearse-release:
	@scripts/rehearse-release

# A build made in a clone of its own and put among the builds of the data folder. "next" takes origin's
# main, which "reel serve --next" runs, and runs no tests. "stable" takes the newest release and checks
# it: the first one is what "reel serve" runs from then on, a later one is offered on This Mac. DATA names
# stable's data folder where it is not the usual one.
DATA ?=

next: tools
	go run ./cmd/reel-build next $(if $(DATA),--data "$(DATA)")

stable: tools
	go run ./cmd/reel-build stable $(if $(DATA),--data "$(DATA)")

# The newest commit of main that passed its check on GitHub, for the Mac Reel is developed on: a person switches to it on This Mac.
main: tools
	go run ./cmd/reel-build main $(if $(DATA),--data "$(DATA)")

# Keeps next running on origin's main: builds what it moved to and restarts next once nothing is under
# way there. Ctrl+C stops both. To try it on temporary folders: DATA is next's data folder here, BESIDE
# stable's, WORK where the builds go, NEXT_PORT the port.
follow: tools
	go run ./cmd/reel-build follow $(if $(DATA),--data "$(DATA)") $(if $(BESIDE),--beside "$(BESIDE)") $(if $(WORK),--work "$(WORK)") $(if $(NEXT_PORT),--port $(NEXT_PORT))

# The tests that `jig verify --files` leaves to once before a change is shipped: the heavy ones and
# those Linux does not run (internal/verifymap holds the lists). `make mac` runs, of the packages of MAC,
# what the change against origin's main reaches and CI does not check, and whole a package whose own file
# changed, as `jig verify` runs it: scripts/mac-passed run says which and why. `make mac ALL=1` runs every package of MAC whole. A pass is recorded, and
# .claude/hooks/before-command.sh asks for it before `jig task ship`; so the lists cannot be shortened on the command line.
# Where only test files changed since a pass, `scripts/mac-passed tests` runs those alone and records them.
override MAC := ./cmd/reel/ ./adapters/board/mcp/ ./adapters/runtime/ship/ ./adapters/runtime/claude-code/ ./adapters/tasks/jig/ ./adapters/project/git/ \
	./adapters/delivery/laravel/handlers/runs/ \
	./adapters/sandbox/seatbelt/ ./adapters/trees/apfs/ ./adapters/secrets/keychain/ ./adapters/desktop/macos/ ./adapters/desktop/launchd/ \
	./cmd/reel-build/ ./internal/turn/
# Of MAC, the packages whose every test CI runs on Linux.
override BY_CI := ./adapters/runtime/ship/ ./adapters/tasks/jig/ ./adapters/project/git/ ./adapters/delivery/laravel/handlers/runs/ ./cmd/reel-build/
# Tests that Linux builds and skips, or takes another way, as package:test. Those of the files that
# Linux does not build are found by scripts/mac-passed.
override MAC_TESTS := ./cmd/reel/:TestRealJigReadsAProjectConnectedWithoutIt \
	./adapters/runtime/claude-code/:TestAPackageRefusedOnTheHomeIsNotAFault \
	./adapters/runtime/claude-code/:TestCpFailsOnAFileThatIsGone \
	./adapters/desktop/launchd/:TestThePlistIsOneLaunchdReads \
	./adapters/desktop/macos/:TestTheProgramOpensOnlyThisMachine
# Tests that read a package which theirs does not import, as package:test:package it reads.
override MAC_READS := ./adapters/runtime/claude-code/:TestTheCLIUsesReelsTools:./cmd/reel/

.PHONY: mac-lists
mac-lists:
	@echo $(MAC)
	@echo $(BY_CI)
	@echo $(MAC_TESTS)
	@echo $(MAC_READS)

mac:
	@before=$$(scripts/mac-passed hash) && \
	$(if $(ALL),scripts/in-turn go test $(MAC),scripts/mac-passed run) && \
	scripts/mac-passed record "$$before"
