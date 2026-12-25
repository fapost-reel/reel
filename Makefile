UI := adapters/delivery/laravel
NOTICES := adapters/desktop/macos

.PHONY: build demo next stable

build:
	npm --prefix $(UI) ci
	npm --prefix $(UI) run build
	$(if $(filter Darwin,$(shell uname)),$(MAKE) notices)
	go build -o bin/reel ./cmd/reel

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

# A build of origin's main, made in a clone of its own, checked and put among the builds of the data
# folder. "next" offers it on This Mac; "stable" makes the first one, which "reel serve" runs from then
# on. DATA names another data folder than the usual one.
DATA ?=

next:
	go run ./cmd/reel-build next $(if $(DATA),--data "$(DATA)")

stable:
	go run ./cmd/reel-build stable $(if $(DATA),--data "$(DATA)")
