package settings

import (
	"context"
	"testing"
	"time"

	"github.com/fapost-reel/reel/adapters/delivery/laravel/handlers/frame"
	"github.com/fapost-reel/reel/domain/forge"
	"github.com/fapost-reel/reel/domain/workspace"
)

// stuck answers nothing until the test ends, whatever becomes of the context, as a program that
// waits for another question's sandbox does.
type stuck chan struct{}

func (s stuck) ProgramVersion(context.Context, string, []workspace.HomeTool) (string, bool, error) {
	<-s
	return "", false, nil
}

func (s stuck) accounts(context.Context, string) ([]string, forge.Words, error) {
	<-s
	return nil, forge.Words{}, nil
}

func TestTheAnswersAboutProgramsEndWithTheirLimit(t *testing.T) {
	release := make(stuck)
	defer close(release)
	h := &Handler{
		Programs: release, Accounts: release.accounts, Missing: func() []string { return nil },
		Words: func(context.Context, string) forge.Words { return forge.Words{Service: "GitHub"} },
	}
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	got := h.answers(ctx, []frame.Project{{Name: "app", Path: "/app"}})
	if got["gh"] != (programAnswer{Account: notKnown, Project: "app"}) || got["git"] != (programAnswer{}) || len(got) != len(reelPrograms) {
		t.Errorf("%+v", got)
	}
}

// quick answers every question at once.
type quick struct{}

func (quick) ProgramVersion(context.Context, string, []workspace.HomeTool) (string, bool, error) {
	return "x 1.2.3", true, nil
}

// The git of one project that hangs costs the other projects and the versions nothing. It takes the 2 s a
// forge has for its words.
func TestAProjectThatHangsHidesNoAnswer(t *testing.T) {
	h := &Handler{
		Programs: quick{}, Missing: func() []string { return nil },
		Accounts: func(context.Context, string) ([]string, forge.Words, error) { return []string{"ada"}, forge.Words{}, nil },
		Words: func(ctx context.Context, root string) forge.Words {
			if root != "/app" {
				<-ctx.Done()
				return forge.Words{Service: "origin"}
			}
			return forge.Words{Service: "GitHub"}
		},
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	got := h.answers(ctx, []frame.Project{{Name: "a", Path: "/a"}, {Name: "b", Path: "/b"}, {Name: "c", Path: "/c"}, {Name: "app", Path: "/app"}})
	if got["gh"] != (programAnswer{Version: "1.2.3", Account: signedIn, Project: "app"}) || got["git"].Version != "1.2.3" {
		t.Errorf("%+v", got)
	}
}
