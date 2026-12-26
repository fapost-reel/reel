package sqlite

import (
	"strings"

	"github.com/fapost-reel/reel/domain/journal"
)

// What stands of a project and of no task or run, which a conversation about it is.

func (t *tx) ProjectEvents(project string, types []string) ([]journal.Event, error) {
	where, args := "project_id = ? and task_id = '' and run_id = ''", []any{project}
	if clause, more := typesOf(types); clause != "" {
		where, args = where+" and ("+clause+")", append(args, more...)
	}
	return list(t, scanEvent, "select seq, "+eventColumns+" from events where "+where+" order by seq", args...)
}

func (t *tx) ClientEvents(project, client string) ([]journal.Event, error) {
	return list(t, scanEvent, "select seq, "+eventColumns+" from events where project_id = ? and client = ? and actor = ? order by seq",
		project, client, journal.Agent)
}

func (t *tx) ProjectObservations(project string) ([]journal.Observation, error) {
	return list(t, scanObservation, "select seq, "+observationColumns+" from observations where project_id = ? and run_id = '' order by seq", project)
}

// typesOf is the condition that picks events of the types, as EventFilter.Types names them, "" for
// every type.
func typesOf(types []string) (string, []any) {
	var clauses []string
	var args []any
	for _, kind := range types {
		// Not "like": "_", which types have, would match any letter.
		if strings.HasSuffix(kind, ".") {
			clauses = append(clauses, "substr(type, 1, length(?)) = ?")
			args = append(args, kind, kind)
		} else {
			clauses = append(clauses, "type = ?")
			args = append(args, kind)
		}
	}
	return strings.Join(clauses, " or "), args
}
