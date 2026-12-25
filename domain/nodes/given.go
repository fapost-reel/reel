package nodes

import (
	"slices"
	"strconv"
	"strings"

	"github.com/fapost-reel/reel/domain/knowledge"
)

// given are the documents the completed attempts of a run, and of those it replaced, were given, in the
// order they were told, by their real names.
func given(tx Tx, r Run) (out []knowledge.Given, err error) {
	runs, err := chain(tx, r)
	if err != nil {
		return nil, err
	}
	for _, run := range runs {
		events, err := tx.RunEvents(EventFilter{Run: run.ID, Types: []string{knowledgeGiven}})
		if err != nil {
			return nil, err
		}
		for _, ev := range events {
			a, err := tx.Attempt(ev.Attempt)
			if err != nil {
				return nil, err
			}
			// An attempt that did not end may never have read it: the record is written before its start.
			if a.Status != AttemptCompleted {
				continue
			}
			for line := range strings.SplitSeq(ev.Reason, "\n") {
				if fields := strings.Split(line, "\t"); len(fields) == 3 {
					out = append(out, knowledge.Given{Object: fields[0], Path: named(fields[1])})
				}
			}
		}
	}
	return out, nil
}

// named is the name a line of the journal holds, as written made it.
func named(field string) string {
	if strings.HasPrefix(field, `"`) {
		if name, err := strconv.Unquote(field); err == nil {
			return name
		}
	}
	return field
}

// GivenDocuments are the documents a completed attempt of a run, or of those it replaced, was given:
// each path once, as it was given last.
func GivenDocuments(tx Tx, r Run) ([]knowledge.Given, error) {
	all, err := given(tx, r)
	if err != nil {
		return nil, err
	}
	var out []knowledge.Given
	for _, g := range all {
		if i := slices.IndexFunc(out, func(o knowledge.Given) bool { return o.Path == g.Path }); i >= 0 {
			out[i] = g
		} else {
			out = append(out, g)
		}
	}
	return out, nil
}
