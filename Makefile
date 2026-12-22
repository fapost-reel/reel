UI := adapters/delivery/laravel

.PHONY: build demo

build:
	npm --prefix $(UI) ci
	npm --prefix $(UI) run build
	go build -o bin/reel ./cmd/reel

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
