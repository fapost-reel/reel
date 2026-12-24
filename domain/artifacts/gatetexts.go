package artifacts

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"unicode/utf8"

	"github.com/fapost-reel/reel/domain/jigformat"
)

// GateTexts are what stands at a gate: a design with the report of its check and, where the route
// lays them out, the specification and the alternatives it stands on.
type GateTexts struct{ Specification, Alternatives, Design []byte }

type gateRecord struct {
	Specification string `json:"specification"`
	Alternatives  string `json:"alternatives"`
	Design        string `json:"design"`
}

// Encode is the one block the texts are kept and named by. A gate without alternatives is its design
// alone, byte for byte. No design reads as the other form: one is refused without a section of
// questions, and in JSON no line of a text stands by itself.
func (g GateTexts) Encode() []byte {
	if len(g.Alternatives) == 0 {
		return g.Design
	}
	out, err := json.Marshal(gateRecord{string(g.Specification), string(g.Alternatives), string(g.Design)})
	if err != nil {
		panic(err) // strings always encode
	}
	return out
}

// DecodeGate reads such a block back. What is not exactly that form is a design alone.
func DecodeGate(content []byte) GateTexts {
	var r gateRecord
	d := json.NewDecoder(bytes.NewReader(content))
	d.DisallowUnknownFields()
	if d.Decode(&r) != nil || r.Alternatives == "" || r.Design == "" {
		return GateTexts{Design: content}
	}
	if _, err := d.Token(); err != io.EOF {
		return GateTexts{Design: content}
	}
	return GateTexts{[]byte(r.Specification), []byte(r.Alternatives), []byte(r.Design)}
}

// CheckShown holds a document to the form of one a person reads at its gate: there is something to
// read after the front matter, and no block of code is left open, which may be a text cut short.
func CheckShown(kind Kind, content []byte) error {
	body := jigformat.ParseDocument(content).Body()
	if !utf8.Valid(content) || len(bytes.TrimSpace(body)) == 0 {
		return fmt.Errorf("artifacts: the %s is empty or not text", kind)
	}
	for _, l := range markdown(string(body)) {
		if !l.fenced && opensCode(l.text) {
			return fmt.Errorf("artifacts: the %s has a block of code that is never closed", kind)
		}
	}
	return nil
}
