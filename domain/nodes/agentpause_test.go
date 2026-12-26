package nodes_test

import (
	"errors"
	"testing"

	"github.com/fapost-reel/reel/domain/nodes"
)

// A pause written over a conversation's is the run's only pause, and an agent lifts its own: so an
// agent writes none there, or it would lift the conversation's with it.
func TestAnAgentDoesNotPauseOverAConversation(t *testing.T) {
	h, r := analysed(t)
	h.open(r.ID, "analyze")
	agent := h.agentCtx()
	if err := h.engine.Pause(agent, r.ID, ""); !refused(err) {
		t.Errorf("an agent paused over a conversation: %v", err)
	}
	delete(h.live, r.ID)
	if err := h.engine.Resume(agent, r.ID, ""); !errors.Is(err, nodes.ErrPersonsPause) {
		t.Errorf("an agent resumed what a conversation holds: %v", err)
	}
}
