package daemon

import (
	"encoding/json"
	"net/http"
)

// openPath is the one command the daemon takes: a link that lets a browser in once.
const openPath = "/open"

type opened struct {
	Link string `json:"link"`
}

// failure is how a command says on the socket why it failed.
type failure struct {
	Error string `json:"error"`
}

// commandsOf serves the socket. It has no door: the data directory let the caller in.
func commandsOf(d *door) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST "+openPath, func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(opened{d.link()})
	})
	return mux
}
