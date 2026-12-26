package jigformat

import (
	"slices"
	"strings"
)

// SetTitle puts title into the first "# " heading of a brief, which it adds where there is none.
// Every other line stays.
func SetTitle(brief []byte, title string) []byte {
	ls := split(brief)
	i := slices.IndexFunc(ls, func(l line) bool { return strings.HasPrefix(l.text, "# ") })
	if i < 0 {
		ls.insert(0, "# "+title)
		return ls.bytes()
	}
	ls[i].text = "# " + title
	return ls.bytes()
}

// SetSection puts body under the "## name" heading of a brief, up to the next heading of its level
// or above, and adds the section at the end where there is none. Every other line stays, and the new
// ones end as the file's do.
func SetSection(brief []byte, name, body string) []byte {
	ls := split(brief)
	end := "\n"
	if len(ls) > 0 && ls[0].end != "" {
		end = ls[0].end
	}
	var said []line
	if body = strings.TrimSpace(strings.ReplaceAll(body, "\r\n", "\n")); body != "" {
		for _, text := range strings.Split(body, "\n") {
			said = append(said, line{text, end})
		}
	}
	at := slices.IndexFunc(ls, func(l line) bool {
		rest, ok := strings.CutPrefix(l.text, "##")
		return ok && rest != "" && strings.IndexByte(blanks, rest[0]) >= 0 && strings.Trim(rest, blanks) == name
	})
	blank := line{"", end}
	if at < 0 {
		if len(ls) > 0 {
			if ls[len(ls)-1].end == "" {
				ls[len(ls)-1].end = end
			}
			if ls[len(ls)-1].text != "" {
				ls = append(ls, blank)
			}
		}
		ls = append(ls, line{"## " + name, end}, blank)
		return append(ls, said...).bytes()
	}
	next := at + 1
	for next < len(ls) && !strings.HasPrefix(ls[next].text, "# ") && !strings.HasPrefix(ls[next].text, "## ") {
		next++
	}
	if ls[at].end == "" {
		ls[at].end = end
	}
	section := []line{blank}
	section = append(section, said...)
	if next < len(ls) && len(said) > 0 {
		section = append(section, blank)
	}
	return append(ls[:at+1:at+1], append(section, ls[next:]...)...).bytes()
}

// AddSpecLine puts "Spec: <value>" under the first "# " heading of a brief, a blank line between, or at
// the top of one without a title. Every other line stays, and the new ones end as the file's do.
func AddSpecLine(brief []byte, value string) []byte {
	ls := split(brief)
	at := slices.IndexFunc(ls, func(l line) bool { return strings.HasPrefix(l.text, "# ") })
	if at < 0 {
		ls.insert(0, "")
		ls.insert(0, "Spec: "+value)
		return ls.bytes()
	}
	ls.insert(at+1, "")
	ls.insert(at+2, "Spec: "+value)
	return ls.bytes()
}
