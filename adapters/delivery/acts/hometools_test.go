package acts_test

import (
	"reflect"
	"strings"
	"testing"

	"github.com/fapost-reel/reel/domain/nodes"
)

// What an agent can do leaves the tools a person allowed as they are: no action it shares with the
// page names them, and doing all there is changes nothing. The set of an agent's tools is closed by
// TestTheSetOfToolsIsClosed.
func TestNoActionMovesTheToolsOfTheHomeFolder(t *testing.T) {
	f := newFixture(t)
	f.must(f.engine.SetHomeTool(f.ctx, f.project, "nvm", "v20.1.0"))
	f.every(f.agent)
	f.must(f.store.Read(f.ctx, func(tx nodes.Tx) error {
		p, err := tx.Project(f.project)
		if p.HomeTools != "nvm/v20.1.0" {
			t.Errorf("now %q", p.HomeTools)
		}
		return err
	}))
	acts := reflect.TypeOf(f.acts)
	for i := range acts.NumMethod() {
		if strings.Contains(acts.Method(i).Name, "Tool") {
			t.Errorf("an action %s", acts.Method(i).Name)
		}
	}
}
