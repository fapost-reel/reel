package external

import "context"

// Asker is the account of a tracker that a token belongs to.
type Asker struct {
	ID, Login string
}

// TrackerPlace is where the cards of a board stand in a tracker: a project of YouTrack. Short is what the numbers of
// its issues begin with, and By the id of the account that made it, "" where the tracker does not say.
type TrackerPlace struct {
	ID, Name, Short, By string
}

// PlaceDraft is a place to be made. Leader is the id of the account that leads it.
type PlaceDraft struct {
	Name, Short, Template, Leader string
}

// StateField is a field of a place whose value is the column of a card.
type StateField struct {
	Name    string
	Columns []StateColumn
	// Unfit are the values that no column of Reel can be named by.
	Unfit []string
}

// StateColumn is one value of it, in the tracker's order. Resolved says that an issue there counts as done.
type StateColumn struct {
	Name     string
	Resolved bool
}

// SectionDraft is what a person chose for the section board: the columns in their order, and what leads to them.
type SectionDraft struct {
	Address, Field string
	Columns        []string
	Policy         Policy
	Moves          BoardMoves
}

// BoardFile is the process file of a commit, for a section board to be added to.
type BoardFile struct {
	Content []byte
	// Had is false where the commit has no such file.
	Had bool
	// Outside are the external stages it declares, which may lead to columns.
	Outside []string
}

// UnwrittenError is a section that cannot stand at the end of the file and leave the rest of it as it was. Section is
// its text, for a person to put where it fits.
type UnwrittenError struct{ Section string }

func (*UnwrittenError) Error() string {
	return "Reel cannot add the section board to the end of .reel/process.yaml without changing the rest of the file: " +
		"write the file as plain lines from the left edge, with no ... at its end, or add the section by hand"
}

// TrackerError is a request to a tracker that gave nothing. Why is Reel's own words, with none of the tracker's.
type TrackerError struct {
	Why string
	// Status is that of the answer, 0 where none came.
	Status int
	// Left says that the request may have reached the tracker. What it asked for may be done then, whatever Status is.
	Left bool
}

func (e *TrackerError) Error() string { return e.Why }

// Connector knows one kind of tracker well enough to describe its board for a person: it lists the places, reads the
// columns of one, makes a place, and writes the section. It moves no card and keeps no token.
//
// Each method but Check and Section makes one request, once, or fails before it. The token goes to the given address
// alone. Every text it returns is fit to be shown, no error holds a word of the tracker or the token, and a request
// that failed is a TrackerError. It never deletes, never changes a column, and never repeats Create.
type Connector interface {
	// Who is whose the token is. A tracker that answers as to a guest did not take it.
	Who(ctx context.Context, address string, token []byte) (Asker, error)
	// Places are those a person may choose from, by a search in their names; more says that there are others.
	Places(ctx context.Context, address string, token []byte, search string) (places []TrackerPlace, more bool, err error)
	// Fields are the state fields of the place with that ID. There may be none.
	Fields(ctx context.Context, address string, token []byte, place string) ([]StateField, error)
	// Check says what of a draft Create would not ask for.
	Check(draft PlaceDraft) error
	Create(ctx context.Context, address string, token []byte, draft PlaceDraft) (TrackerPlace, error)
	// Find is the place whose issues begin with short.
	Find(ctx context.Context, address string, token []byte, short string) (place TrackerPlace, found bool, err error)
	// Try reads the card of an issue as the section what says. It fails where a card of that kind cannot be moved.
	Try(ctx context.Context, what Setup, token []byte, issue string) (column string, err error)
	// Section describes the board. It is not checked yet: BuildBoard does that.
	Section(draft SectionDraft) (DeclaredBoard, error)
}
