package external

import (
	"context"

	"github.com/fapost-reel/reel/domain/forge"
)

// Asker is the account of a tracker that a token belongs to.
type Asker struct {
	ID, Login string
}

// TrackerAt is a tracker as it is asked for one project: at its address, with the token, about the repository of the
// project where the tracker keeps its places by one.
type TrackerAt struct {
	Address, Owner, Repository string
	Token                      []byte
}

// TrackerWords are what a person has to be told of one kind of tracker, in the words of its module. The page has none of
// its own.
type TrackerWords struct {
	// Kind is what the kind is known by in the records, Title what it is chosen by, and Name who answers.
	Kind  string
	Title string
	Name  string
	// Host is the forge whose repositories have their cards there, "" for a tracker of any.
	Host string
	// Address is the one there is for the repository, "" where a person types their own, such as Example.
	Address string
	Example string
	// Program holds the token, "" for one a person types. Rights are those the token needs.
	Program string
	Rights  string
	// Noun is what a place is called there, such as project, and None is said where there is none to choose from.
	Noun string
	None string
	// Site is where a person makes a place and its columns themselves, "" where the page sends nobody.
	Site string
	// Short is an example of the short id of a place, "" where it has none. The number of an issue there is that id, a
	// hyphen and digits. ShortForm is the regular expression one to be made has to match, as the page and Go both read it,
	// and ShortSays the same in words.
	Short     string
	ShortForm string
	ShortSays string
	// Templates are what a new place can be made by, none where there is no choice, and Templated what each brings.
	Templates []PlaceTemplate
	Templated string
	// Where ends "a new project Bookshelf": where it is to be and whose. {host} stands for the one of the address. It is
	// "" where Reel makes no place, and Check refuses every draft then.
	Where string
	// Issues says how the issues get their cards, "" where each has one.
	Issues string
	// Fieldless says why no column can be chosen where a place has no fit field.
	Fieldless string
	// Columns says what the columns are and in which order, with {field} for the name of the field.
	Columns string
	// Effect is what a move does there besides moving the card, "" for nothing. It is said before every yes.
	Effect string
}

// PlaceTemplate is one of them: what the tracker knows it by, and what a person does.
type PlaceTemplate struct {
	Value string `json:"value"`
	Name  string `json:"name"`
}

// Numbers are how the issues of a place are counted: one of them, and the text of task.issue_pattern that knows each.
type Numbers struct{ Example, Pattern string }

// TrackerPlace is where the cards of a board stand in a tracker: a project of YouTrack or of GitHub, a board of GitLab. Short is what the
// numbers of its issues begin with, "" where they are numbers alone, Page where a person opens it, and By the id of the
// account that made it, "" where the tracker does not say.
type TrackerPlace struct {
	ID, Name, Short, Page, By string
}

// PlaceDraft is a place to be made. Leader is the id of the account that leads it.
type PlaceDraft struct {
	Name, Short, Template, Leader string
}

// StateField is a field of a place whose value is the column of a card.
type StateField struct {
	ID, Name string
	Columns  []StateColumn
	// Unfit are the values that no column of Reel can be named by.
	Unfit []string
}

// StateColumn is one value of it, in the tracker's order. Resolved says that an issue there counts as done and may be no
// step of the way, so the page begins without the column. A tracker with one column for the end does not say it of that.
type StateColumn struct {
	ID, Name string
	Resolved bool
}

// SectionDraft is what a person chose for the section board: the columns in their order, and what leads to them. Field
// is its ID where it has one, else its name. IDs are those of the columns.
type SectionDraft struct {
	Address, Field string
	Columns        []string
	Policy         Policy
	Moves          BoardMoves

	// Owner and Repository are the project's own, as TrackerAt has them.
	Owner, Repository string
	Place, Page       string
	IDs               map[string]string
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
	// Status is that of the answer, or what a named error inside it amounts to, 0 where none came.
	Status int
	// Left says that the request may have reached the tracker. What it asked for may be done then, whatever Status is.
	Left bool
	// Right says that the token lacks a right its owner may give it.
	Right bool
}

func (e *TrackerError) Error() string { return e.Why }

// Connector knows one kind of tracker well enough to describe its board for a person: it lists the places, reads the
// columns of one, makes a place, and writes the section. It moves no card and keeps no token.
//
// Each method that takes a TrackerAt makes one request, once, or fails before it; Who may make one more for the rights of
// the token, and Create may read once before the one that makes. The token goes to the given address alone. Every text it returns is fit to be shown, no error holds a word
// of the tracker or the token, and a request that failed is a TrackerError. It never deletes, never changes a column, and
// never repeats Create.
type Connector interface {
	// Words are those of this kind, for the repository of a project. An empty one gives those that hold for any.
	Words(repository forge.Repository) TrackerWords
	// Numbers are those of the place with that short id, "" for one without.
	Numbers(short string) Numbers
	// Who is whose the token is. A tracker that answers as to a guest did not take it. A right that the token is known to
	// lack is an error with what to do.
	Who(ctx context.Context, at TrackerAt) (Asker, error)
	// Places are those a person may choose from, by a search in their names; more says that there are others.
	Places(ctx context.Context, at TrackerAt, search string) (places []TrackerPlace, more bool, err error)
	// Fields are the state fields of the place with that ID. There may be none.
	Fields(ctx context.Context, at TrackerAt, place string) ([]StateField, error)
	// Check says what of a draft Create would not ask for: of every one where Reel makes no place there.
	Check(draft PlaceDraft) error
	// Create makes a place. An error whose Left is false says that nothing was asked for.
	Create(ctx context.Context, at TrackerAt, draft PlaceDraft) (TrackerPlace, error)
	// Find is the place that was made by the draft: known by its short id, or by its name and Leader where places have
	// none, then the newest and never one that is said to be another's. Without a Leader it is anybody's.
	Find(ctx context.Context, at TrackerAt, draft PlaceDraft) (place TrackerPlace, found bool, err error)
	// Try reads the card of an issue as the section what says. It fails where a card of that kind cannot be moved.
	Try(ctx context.Context, at TrackerAt, what Setup, issue string) (column string, err error)
	// Sample is a choice a person could make for the repository, to try a file with before anything is chosen.
	Sample(owner, repository string) SectionDraft
	// Section describes the board. It is not checked yet: BuildBoard does that.
	Section(draft SectionDraft) (DeclaredBoard, error)
}
