package settings

import (
	"context"
	"errors"
	"time"

	"go.laravel.com/web"
)

// Login is starting Reel when the person logs in to this Mac, as This Mac shows and changes it. A
// change is a person's press: no tool of an agent reaches it.
type Login interface {
	Login(ctx context.Context) AtLogin
	SetLogin(ctx context.Context, on bool) error
}

// AtLogin is how starting at login stands for the Reel that shows the page.
type AtLogin struct {
	// Unknown says why it cannot be told; nothing else holds then.
	Unknown string `json:"unknown"`
	// On says that it is turned on; Broken that what would be started is not whole.
	On     bool `json:"on"`
	Broken bool `json:"broken"`
	// Mine says that this Reel is the one started at login.
	Mine bool `json:"mine"`
	// Builds says that this Reel has builds: only such a one can be turned on.
	Builds bool `json:"builds"`
	// Folder is the data folder it is on for, where that is another one than this Reel's.
	Folder string `json:"folder"`
	// Loaded is "yes", "no" or "unknown": whether macOS has it.
	Loaded string `json:"loaded"`
	// Pending says that the change holds from the next login.
	Pending bool `json:"pending"`
	// Missing are the tools a Reel started at login does not find, LeftOut the proxy variables it
	// goes without.
	Missing []string `json:"missing"`
	LeftOut []string `json:"leftOut"`
	// GaveUp says that it is started no more until the next login.
	GaveUp  bool          `json:"gaveUp"`
	Failure *LoginFailure `json:"failure"`
	Log     string        `json:"log"`
	// Commit is of the program that is started.
	Commit string `json:"commit"`
}

// LoginFailure is why a start at login did not end well.
type LoginFailure struct {
	Why string    `json:"why"`
	At  time.Time `json:"at"`
}

// login is the row's Login, nil in next, which is not started at login.
func (h *Handler) login() Login {
	if h.Stable != nil {
		return nil
	}
	return h.Login
}

// SetLogin turns starting at login on or off.
func (h *Handler) SetLogin(r *web.Request) *web.Response {
	form, err := r.Bind[struct {
		On *bool `json:"on"`
	}]()
	if err == nil && form.On == nil {
		err = errors.New("the request does not say whether to turn it on or off")
	}
	if err != nil {
		return web.Fail(err)
	}
	login := h.login()
	if login == nil {
		return web.JSON(told{Message: notAtLogin})
	}
	// Files and launchd are changed to the end though the page has gone.
	return said(login.SetLogin(context.WithoutCancel(r), *form.On))
}

const notAtLogin = "This Reel is not started at login: only stable is."
