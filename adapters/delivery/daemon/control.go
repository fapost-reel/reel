package daemon

import (
	"context"
	"encoding/json"
	"net/http"
)

// openPath is the command for a link that lets a browser in once.
const openPath = "/open"

type opened struct {
	Link string `json:"link"`
}

// stopPath is the follower's command: stop, unless something is under way.
const stopPath = "/stop"

type stopped struct {
	// UnderWay names what is in the way; empty, the daemon ends.
	UnderWay []string `json:"underWay"`
}

// backPath is the command of "reel back": go back to the build before.
const backPath = "/back"

// failure is how a command says on the socket why it failed.
type failure struct {
	Error string `json:"error"`
}

// commandsOf serves the socket. It has no door: the data directory let the caller in.
func commandsOf(d *door, about func(context.Context) (About, error), stop func(context.Context) ([]string, error), back func(context.Context) error) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST "+openPath, func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(opened{d.link()})
	})
	if stop != nil {
		mux.HandleFunc("POST "+stopPath, func(w http.ResponseWriter, r *http.Request) {
			underWay, err := stop(r.Context())
			w.Header().Set("Content-Type", "application/json")
			if err != nil {
				w.WriteHeader(http.StatusInternalServerError)
				_ = json.NewEncoder(w).Encode(failure{err.Error()})
				return
			}
			_ = json.NewEncoder(w).Encode(stopped{append([]string{}, underWay...)})
		})
	}
	if back != nil {
		mux.HandleFunc("POST "+backPath, func(w http.ResponseWriter, r *http.Request) {
			if err := back(r.Context()); err != nil {
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusConflict)
				_ = json.NewEncoder(w).Encode(failure{err.Error()})
				return
			}
			w.WriteHeader(http.StatusNoContent)
		})
	}
	if about != nil {
		mux.HandleFunc("POST "+aboutPath, func(w http.ResponseWriter, r *http.Request) {
			said, err := about(r.Context())
			w.Header().Set("Content-Type", "application/json")
			if err != nil {
				w.WriteHeader(http.StatusInternalServerError)
				_ = json.NewEncoder(w).Encode(failure{err.Error()})
				return
			}
			_ = json.NewEncoder(w).Encode(said)
		})
	}
	return mux
}
