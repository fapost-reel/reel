package main

import (
	"errors"
	"fmt"
	"testing"

	"github.com/fapost-reel/reel/adapters/delivery/laravel/handlers/runs"
	"github.com/fapost-reel/reel/adapters/runtime/ship"
	"github.com/fapost-reel/reel/domain/lead"
	"github.com/fapost-reel/reel/domain/nodes"
)

// A Reel that leads no runs refuses every press, so the look says so of each task.
func TestALostLeaderHoldsEveryStart(t *testing.T) {
	t.Parallel()
	s := &starter{}
	s.lost.Store(true)
	_, press := s.StartManual(t.Context(), "p", "a")
	got, err := s.TaskStarts(t.Context(), "p", []string{"a", "b"})
	if err != nil || len(got) != 2 || got[1].Task != "b" {
		t.Fatalf("%+v %v", got, err)
	}
	for _, at := range got {
		if press == nil || at.Err == nil || at.Err.Error() != press.Error() {
			t.Errorf("%s: %v; the press: %v", at.Task, at.Err, press)
		}
	}
}

// The page knows an account to choose by its own type, as the leader wraps what ship says.
func TestAnAccountToChooseIsKnownInALook(t *testing.T) {
	t.Parallel()
	several := fmt.Errorf("%w: the work could not be sent: %w", nodes.ErrRefused, &ship.ChooseAccount{Logins: []string{"ada", "bob"}, Service: "GitHub"})
	got := choosingEach([]lead.TaskStart{{Task: "a", Err: several}, {Task: "b"}, {Task: "c", Err: nodes.ErrRefused}})
	var choose *runs.ChooseAccount
	if !errors.As(got[0].Err, &choose) || len(choose.Logins) != 2 {
		t.Errorf("%v", got[0].Err)
	}
	if got[1].Err != nil || errors.As(got[2].Err, &choose) {
		t.Errorf("%+v", got)
	}
}
