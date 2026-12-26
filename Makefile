UI := adapters/delivery/laravel
NOTICES := adapters/desktop/macos

.PHONY: build demo next stable release mac tools

build: tools
	npm --prefix $(UI) ci
	npm --prefix $(UI) run build
	$(if $(filter Darwin,$(shell uname)),$(MAKE) notices)
	go build -trimpath -o bin/reel ./cmd/reel

# What a build needs, named all at once before npm or swiftc fail in their own words.
tools:
	@scripts/build-tools

# The program that shows macOS notifications, and its icon, which go build takes into reel. It is
# signed where it is installed. Without it Reel says on its page that it was built without it.
.PHONY: notices
notices:
	swiftc -O -o $(NOTICES)/built/Reel $(NOTICES)/program/main.swift $(NOTICES)/program/address.swift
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

# A build made in a clone of its own, checked and put among the builds of the data folder. "next" takes
# origin's main, which "reel serve --next" runs. "stable" takes the newest release: the first one is what
# "reel serve" runs from then on, a later one is offered on This Mac. DATA names another data folder than
# the usual one.
DATA ?=

next: tools
	go run ./cmd/reel-build next $(if $(DATA),--data "$(DATA)")

stable: tools
	go run ./cmd/reel-build stable $(if $(DATA),--data "$(DATA)")

# A release: the tag "vX.Y.Z" of VERSION on origin's main, or on its earlier commit COMMIT. It shows what
# would be released and tags only after a person typed the number at the terminal.
release:
	go run ./cmd/reel-build release $(if $(COMMIT),--commit "$(COMMIT)")

# The tests that `jig verify --files` leaves to once before a change is shipped: the heavy ones and
# those Linux does not run (internal/verifymap holds the list). A pass is recorded, and
# .claude/hooks/before-command.sh asks for it before `jig task ship`; so the list cannot be shortened on the command line.
override MAC := ./cmd/reel/ ./adapters/runtime/ship/ ./adapters/runtime/claude-code/ ./adapters/tasks/jig/ ./adapters/project/git/ \
	./adapters/delivery/laravel/handlers/runs/ \
	./adapters/sandbox/seatbelt/ ./adapters/trees/apfs/ ./adapters/secrets/keychain/ ./adapters/desktop/macos/ ./adapters/desktop/launchd/ \
	./cmd/reel-build/ ./internal/turn/

mac:
	@before=$$(scripts/mac-passed hash) && \
	scripts/in-turn go test $(MAC) && \
	scripts/mac-passed record "$$before"
