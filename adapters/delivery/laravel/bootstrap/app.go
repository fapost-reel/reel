// Package bootstrap configures the framework application: an environment Reel states itself and
// the middleware around its routes.
package bootstrap

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"html/template"
	"log/slog"
	"strconv"
	"strings"

	laravel "go.laravel.com"
	"go.laravel.com/config"
	"go.laravel.com/inertia"
	"go.laravel.com/middleware"
	"go.laravel.com/routing"
	"go.laravel.com/web"

	"github.com/fapost-reel/reel/adapters/delivery/laravel/resources"
)

// ReverbKey names the one Reverb application. It is not a secret: the page connects with it.
const ReverbKey = "reel"

// Settings is what the application is made from. The zero value of a function or a middleware
// leaves it out.
type Settings struct {
	// Origin is where the page is served, such as http://reel.localhost:4747.
	Origin     string
	ReverbPort int
	Log        *slog.Logger

	// Vite renders the tags of an entry of the built page, Version names the build.
	Vite    func(entry string) (template.HTML, error)
	Version func() string

	// Reverb guards the inner port of Reverb.
	Reverb web.Middleware
	// Share adds props to a page.
	Share    func(*web.Request) (inertia.Props, error)
	Web      func(*routing.Router, *config.Config)
	Channels func(*routing.Channels)
}

// Env is the whole environment of the application. It is stated here so that neither a .env in the
// working directory nor the process environment configures Reel: the daemon may be started inside
// any project. The keys are new on every start and live only in memory.
func Env(origin string, reverbPort int) *config.Env {
	key := make([]byte, 32)
	_, _ = rand.Read(key)
	port := strconv.Itoa(reverbPort)
	// The session is named after the page's port, as the daemon's cookie is: cookies do not tell
	// ports apart, and a second Reel would spoil the first one's token against forged requests.
	_, served, _ := strings.Cut(strings.TrimPrefix(origin, "http://"), ":")
	return config.NewEnv(map[string]string{
		"APP_NAME":  "Reel",
		"APP_ENV":   "production",
		"APP_DEBUG": "false",
		"APP_URL":   origin,
		"APP_KEY":   "base64:" + base64.StdEncoding.EncodeToString(key),
		// Nothing is read from or written to the application's directory, so it has none.
		"APP_BASE_PATH": "/nonexistent",

		"SESSION_DRIVER": "cookie",
		"SESSION_COOKIE": "reel_session_" + served,
		"CACHE_STORE":    "memory",
		// The session holds only the token against forged requests, and a page may stay open for
		// days: the daemon's door is what ends a visit.
		"SESSION_LIFETIME":  "43200",
		"QUEUE_CONNECTION":  "sync",
		"LOG_CHANNEL":       "stderr",
		"OTEL_SDK_DISABLED": "true",

		"BROADCAST_CONNECTION": "reverb",
		"REVERB_APP_ID":        ReverbKey,
		"REVERB_APP_KEY":       ReverbKey,
		"REVERB_APP_SECRET":    rand.Text(),
		"REVERB_HOST":          "127.0.0.1",
		"REVERB_PORT":          port,
		"REVERB_SERVER_HOST":   "127.0.0.1",
		"REVERB_SERVER_PORT":   port,
	})
}

// Options describes the application. It has no database, no queue worker and no health route.
func Options(s Settings) laravel.Options {
	options := laravel.Options{
		Env:    Env(s.Origin, s.ReverbPort),
		Views:  resources.Views,
		Logger: s.Log,
		// The session is a cookie of 4096 bytes. A long form flashed into it as old input would take the
		// errors with it, and a text refused for a key in it would be kept. So nothing of a form is
		// flashed: the page keeps what was typed itself.
		Errors: web.Errors{DontFlash: []string{"*"}},
		Routes: laravel.Routes{Web: s.Web, Channels: s.Channels},
		Middleware: func(m *laravel.Middleware, _ *config.Config) {
			if s.Reverb != nil {
				m.Reverb.Append(s.Reverb)
			}
			// The new text of a document goes out as it was written, its last line break too.
			m.Global.Replace(middleware.TrimStrings{Except: []string{"decisions.*.text"}})
			page := inertia.Middleware{ErrorPage: "Error", Share: s.Share}
			if s.Version != nil {
				page.Version = func(*web.Request) string { return s.Version() }
			}
			m.Web.Append(page)
		},
	}
	if s.Vite != nil {
		options.ViewFuncs = func(context.Context) template.FuncMap { return template.FuncMap{"vite": s.Vite} }
	}
	return options
}
