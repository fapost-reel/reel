package release

import (
	"regexp"
	"strings"
)

// Section is what the change log says of one version.
type Section struct {
	Version string `json:"version"`
	Text    string `json:"text"`
}

var headed = regexp.MustCompile(`^## ([0-9]+\.[0-9]+\.[0-9]+)[ \t]*$`)

// Notes are the sections "## X.Y.Z" of a change log that say something, in its order. Any other
// heading of that level ends a section, so nothing written ahead of a release gets into one.
func Notes(changelog []byte) (out []Section) {
	version, text := "", []string{}
	end := func() {
		if said := strings.TrimSpace(strings.Join(text, "\n")); version != "" && said != "" {
			out = append(out, Section{Version: version, Text: said})
		}
		version, text = "", text[:0]
	}
	for line := range strings.SplitSeq(string(changelog), "\n") {
		line = strings.TrimSuffix(line, "\r")
		if !strings.HasPrefix(line, "## ") {
			text = append(text, line)
			continue
		}
		end()
		if m := headed.FindStringSubmatch(line); m != nil && Valid(m[1]) {
			version = m[1]
		}
	}
	end()
	return out
}
