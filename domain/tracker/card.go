package tracker

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"time"

	"github.com/fapost-reel/reel/domain/artifacts"
)

// A card is what was read of an issue for a task, kept so that a later reading can be compared with
// it. It holds other people's text.

const cardVersion = 1

// Card is one reading of an issue. A part with a Doubt may not be compared: it is why.
type Card struct {
	Version     int       `json:"schema_version"`
	Number      string    `json:"number"`
	ReadAt      time.Time `json:"read_at"`
	Title       Part      `json:"title"`
	Description Part      `json:"description"`
	Comments    []Noted   `json:"comments"`
	Attachments int       `json:"attachments"`
	// Answers is a digest of all the tracker answered, "" when it is not known. The agent has no part in it, so it
	// shows what a copy that left something out does not.
	Answers string `json:"answers"`
	// leaves are the texts the tracker gave in this reading. They are not kept.
	leaves []string
}

type Part struct {
	Text  string `json:"text"`
	Doubt string `json:"doubt,omitempty"`
}

// Noted is a comment on a card: of one with limited visibility only the digest of its text is kept.
type Noted struct {
	Author string `json:"author"`
	At     string `json:"at"`
	// Digest is of the text, blanks aside.
	Digest string `json:"digest"`
	Text   string `json:"text,omitempty"`
	Hidden bool   `json:"hidden,omitempty"`
	Doubt  string `json:"doubt,omitempty"`
}

// textDigest is of a text, blanks aside.
func textDigest(text string) string { return artifacts.Digest([]byte(oneLine(text))) }

// CardOf is the card of an issue as Check gave it, read at a time.
func CardOf(i Issue, at time.Time) Card {
	part := func(key, text string) Part { return Part{Text: text, Doubt: i.Doubts[key]} }
	c := Card{
		Version: cardVersion, Number: i.Number, ReadAt: at.UTC(), Title: part("title", i.Title),
		Description: part("description", i.Text),
		Comments:    []Noted{}, Attachments: i.Attachments, Answers: i.Answers, leaves: i.leaves,
	}
	for n, m := range i.Comments {
		noted := Noted{Author: m.Author, At: m.At, Digest: textDigest(m.Text), Doubt: i.Doubts[fmt.Sprintf("comment %d", n+1)]}
		// As Draft: what is not said to be hidden is taken for what may be shown.
		if m.Restricted == Public || m.Restricted == Unknown {
			noted.Text = m.Text
		} else {
			noted.Hidden = true
		}
		c.Comments = append(c.Comments, noted)
	}
	return c
}

// Encode is the card as it is kept.
func (c Card) Encode() []byte {
	b, err := json.Marshal(c)
	if err != nil {
		// Strings, numbers and a time in our own years: nothing here fails to encode.
		return nil
	}
	return b
}

// ErrNoCard holds no word of the content, which may be anything the store has.
var ErrNoCard = errors.New("this is not the card of an issue")

// ParseCard reads a kept card. The page names one by a digest, so anything else of the store is refused.
func ParseCard(b []byte) (Card, error) {
	var c Card
	decoder := json.NewDecoder(bytes.NewReader(b))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&c) != nil {
		return Card{}, ErrNoCard
	}
	if _, err := decoder.Token(); !errors.Is(err, io.EOF) {
		return Card{}, ErrNoCard
	}
	if c.Version != cardVersion || c.Number == "" || c.Title.Text == "" || c.ReadAt.IsZero() {
		return Card{}, ErrNoCard
	}
	return c, nil
}

// Change is one difference between two readings. Kind is "edited", "new" or "removed". A hidden
// comment's text is in neither Then nor Now.
type Change struct {
	What, Kind, Then, Now string
	Hidden                bool
}

// Comparison is what two readings of an issue say. State is "changed", "unsure" or "same": the last
// only when everything Reel compares stood word for word on both sides and is equal, and the tracker
// answered the very same.
type Comparison struct {
	State   string
	Changes []Change
	Unsure  []string
}

// Compare says what changed from the card of a task to the reading of now.
func Compare(then, now Card) Comparison {
	out := Comparison{Changes: []Change{}, Unsure: []string{}}
	doubtful := func(what, before, after string) bool {
		switch {
		case before != "":
			out.Unsure = append(out.Unsure, what+" was not compared: what was read for the task "+before+".")
		case after != "":
			out.Unsure = append(out.Unsure, what+" was not compared: what is read now "+after+".")
		}
		return before != "" || after != ""
	}
	gives := supplyOf(now)
	stands := func(what string, still bool) bool {
		if still {
			out.Unsure = append(out.Unsure, what+" is not in this reading as it was, though the tracker still gives its old text: the reading may have left it out.")
		}
		return still
	}
	for _, p := range []struct {
		what        string
		then, after Part
	}{{"Title", then.Title, now.Title}, {"Description", then.Description, now.Description}} {
		if !doubtful(p.what, p.then.Doubt, p.after.Doubt) && oneLine(p.then.Text) != oneLine(p.after.Text) && !stands(p.what, gives.cut(p.then.Text, textDigest(p.then.Text), textDigest(p.after.Text))) {
			out.Changes = append(out.Changes, Change{What: p.what, Kind: "edited", Then: p.then.Text, Now: p.after.Text})
		}
	}
	compareComments(&out, then.Comments, now.Comments, doubtful, stands, gives)

	if then.Attachments != now.Attachments {
		out.Unsure = append(out.Unsure, fmt.Sprintf("Reel cannot check the number of attachments, which was %d and is %d now.", then.Attachments, now.Attachments))
	}
	known := then.Answers != "" && now.Answers != ""
	switch answered := known && then.Answers == now.Answers; {
	case !known:
		out.Unsure = append(out.Unsure, "Reel does not have all the tracker answered both times, so a part that a reading left out may be told as gone or new, or not be seen.")
	case !answered && len(out.Changes) == 0:
		out.Unsure = append(out.Unsure, "The tracker's whole answer is not the one of then: something Reel does not compare may have changed, or a reading left something out.")
	case answered && len(out.Changes) > 0:
		out.Changes = []Change{}
		out.Unsure = append(out.Unsure, "The tracker answered the same both times, though what was copied differs: one of the readings left something out or cut it.")
	}
	switch {
	case len(out.Changes) > 0:
		out.State = "changed"
	case len(out.Unsure) > 0:
		out.State = "unsure"
	default:
		out.State = "same"
	}
	return out
}

// supply is what the tracker gave in a reading beside what the agent copied of it. An agent may leave
// out or cut what the tracker still says, and that is no change of the issue.
type supply struct {
	leaves  []string
	copied  []string
	digests map[string]int
}

func supplyOf(c Card) supply {
	g := supply{leaves: c.leaves, copied: []string{oneLine(c.Title.Text), oneLine(c.Description.Text)}, digests: map[string]int{}}
	for _, leaf := range c.leaves {
		g.digests[textDigest(leaf)]++
	}
	for _, n := range c.Comments {
		g.copied = append(g.copied, oneLine(n.Text))
		g.digests[n.Digest]--
	}
	return g
}

// still reports that the tracker gives a text more often than the copy does. Of a hidden comment only
// the digest is known, and it is looked for among the whole texts.
func (g supply) still(text, digest string) bool {
	text = oneLine(text)
	if text == "" {
		return digest != textDigest("") && g.digests[digest] > 0
	}
	n := 0
	for _, leaf := range g.leaves {
		n += strings.Count(leaf, text)
	}
	for _, part := range g.copied {
		n -= strings.Count(part, text)
	}
	return n > 0
}

// cut reports that the new text of a part may be a wrong copy: the old one is still given, and the new
// one is no whole text of the tracker's.
func (g supply) cut(text, old, new string) bool {
	whole := new != textDigest("") && slices.ContainsFunc(g.leaves, func(leaf string) bool { return textDigest(leaf) == new })
	return !whole && g.still(text, old)
}

// compareComments pairs the comments of two readings, each with one at most: those that stand as
// they were first, then those that look edited. What is left is new or removed.
func compareComments(out *Comparison, then, now []Noted, doubtful func(what, before, after string) bool, stands func(what string, still bool) bool, gives supply) {
	pair := make([]int, len(then))
	paired := make([]bool, len(now))
	for n := range pair {
		pair[n] = -1
	}
	match := func(same func(a, b Noted) bool) {
		for n, a := range then {
			if pair[n] >= 0 {
				continue
			}
			for m, b := range now {
				if !paired[m] && same(a, b) {
					pair[n], paired[m] = m, true
					break
				}
			}
		}
	}
	match(func(a, b Noted) bool { return a.Author == b.Author && a.At == b.At && a.Digest == b.Digest })
	match(func(a, b Noted) bool { return a.Author == b.Author && a.Digest == b.Digest })
	// Without a time the same words of another author are another comment.
	match(func(a, b Noted) bool { return a.At != "" && a.At == b.At && a.Digest == b.Digest })
	match(func(a, b Noted) bool { return a.At != "" && a.At == b.At && a.Author == b.Author })

	name := func(c Noted) string {
		s := "Comment by " + c.Author
		if c.Author == "" {
			s = "Comment by somebody"
		}
		if c.At != "" {
			s += ", " + c.At
		}
		return s
	}
	// A comment that may be cut short or reworded may be the other side's missing one.
	mayBe := func(c Noted, others []Noted, left func(int) bool) string {
		for n, o := range others {
			if left(n) && o.Author == c.Author && o.Doubt != "" {
				return o.Doubt
			}
		}
		return ""
	}
	for n, a := range then {
		if m := pair[n]; m >= 0 {
			b := now[m]
			if doubtful(name(a), a.Doubt, b.Doubt) || a.Digest == b.Digest || stands(name(a), gives.cut(a.Text, a.Digest, b.Digest)) {
				continue
			}
			change := Change{What: name(a), Kind: "edited", Then: a.Text, Now: b.Text}
			if a.Hidden || b.Hidden {
				change.Then, change.Now, change.Hidden = "", "", true
			}
			out.Changes = append(out.Changes, change)
			continue
		}
		if !doubtful(name(a), a.Doubt, mayBe(a, now, func(m int) bool { return !paired[m] })) && !stands(name(a), gives.still(a.Text, a.Digest)) {
			out.Changes = append(out.Changes, Change{What: name(a), Kind: "removed", Then: a.Text, Hidden: a.Hidden})
		}
	}
	for m, b := range now {
		unpaired := func(n int) bool { return pair[n] < 0 }
		if !paired[m] && !doubtful(name(b), mayBe(b, then, unpaired), b.Doubt) {
			out.Changes = append(out.Changes, Change{What: name(b), Kind: "new", Now: b.Text, Hidden: b.Hidden})
		}
	}
	// The same words twice in Unsure say nothing more.
	out.Unsure = slices.Compact(out.Unsure)
}
