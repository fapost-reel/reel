package nodestest

import (
	"slices"
	"strings"

	"github.com/fapost-reel/reel/domain/journal"
)

func (r *records) ProjectEvents(project string, types []string) ([]journal.Event, error) {
	all, err := r.Events(0, 0)
	return slices.DeleteFunc(all, func(e journal.Event) bool {
		return e.Project != project || e.Task != "" || e.Run != "" || len(types) > 0 && !slices.ContainsFunc(types, func(kind string) bool {
			return e.Type == kind || strings.HasSuffix(kind, ".") && strings.HasPrefix(e.Type, kind)
		})
	}), err
}

func (r *records) ClientEvents(project, client string) ([]journal.Event, error) {
	all, err := r.Events(0, 0)
	return slices.DeleteFunc(all, func(e journal.Event) bool {
		return e.Project != project || e.Client != client || e.Actor != journal.Agent
	}), err
}

func (r *records) ProjectObservations(project string) ([]journal.Observation, error) {
	return keep(r.observations, func(o journal.Observation) bool { return o.Project == project && o.Run == "" }), nil
}
