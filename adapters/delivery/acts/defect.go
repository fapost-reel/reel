package acts

import (
	"time"

	"github.com/fapost-reel/reel/domain/nodes"
)

// Whether a person marked a merged run. No mark says that nobody has said the run broke anything, never
// that it broke nothing.
const (
	Marked    = "marked"
	NotMarked = "not marked"
)

// Defects is what a person said a merged run broke, for the page and the tools alike.
type Defects struct {
	// State is Marked while at least one mark stands, else NotMarked.
	State string `json:"state"`
	// Marks are those that stand.
	Marks []Defect `json:"marks"`
	// TakenBack are those withdrawn, which are no defects.
	TakenBack []Defect `json:"takenBack"`
}

// Defect is one mark. Its text is a person's words.
type Defect struct {
	Mark   int64     `json:"mark"`
	Text   string    `json:"text"`
	By     string    `json:"by"`
	Client string    `json:"client,omitempty"`
	At     time.Time `json:"at"`
	// TakenBackAt is when it was withdrawn, null while it stands.
	TakenBackAt *time.Time `json:"takenBackAt,omitempty"`
	// Task is the newest task filed to mend it, null where none was.
	Task *DefectTask `json:"task"`
}

// DefectTask is a task filed to mend a defect: its newest run, "" while it has none, and how that stands.
type DefectTask struct {
	Task   string `json:"task"`
	Run    string `json:"run"`
	Open   bool   `json:"open"`
	Merged bool   `json:"merged"`
}

// ReadDefects are the defects of a run, nil where its pull request is not merged.
func ReadDefects(tx nodes.Tx, run nodes.Run) (*Defects, error) {
	merged, list, err := nodes.DefectsOf(tx, run)
	if err != nil || !merged {
		return nil, err
	}
	out := &Defects{State: NotMarked, Marks: []Defect{}, TakenBack: []Defect{}}
	for _, d := range list {
		shown := Defect{Mark: d.Mark, Text: d.Text, By: string(d.By), Client: ClientName(d.Client), At: d.At, TakenBackAt: d.TakenBack}
		if d.Task != nil {
			shown.Task = new(DefectTask(*d.Task))
		}
		if d.TakenBack != nil {
			out.TakenBack = append(out.TakenBack, shown)
			continue
		}
		out.State, out.Marks = Marked, append(out.Marks, shown)
	}
	return out, nil
}
