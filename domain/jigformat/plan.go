package jigformat

import (
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// The waves of a roadmap, as `jig spec plan` reads and decides them (_spec_plan_parse and
// _spec_plan_decide).

var (
	wavesTitle = regexp.MustCompile(`^Waves` + space + `*$`)
	waveEntry  = regexp.MustCompile(`^[0-9]+\.` + space)
	waveLead   = regexp.MustCompile(`^[0-9]+\.` + space + `*`)
	afterMark  = regexp.MustCompile(space + `\(after:`)
	dash       = regexp.MustCompile(space + `(—|--|-)` + space)
	anyFiled   = regexp.MustCompile("^`[^`]*`" + space + `+(—|--|-)` + space + `+`)
)

// mayDo is what an item of a reached wave may do, by the state of its task; any other is running.
var mayDo = map[string]string{"fog": "fog", "not-filed": "file", "no-workspace": "find", "not-started": "start",
	"abandoned": "abandoned", "archived": "unarchive"}

// Plan is a roadmap's "## Waves" list against its items. Waves are the numbers it has, lowest
// first.
type Plan struct {
	HasWaves bool
	Waves    []int
	Items    []Planned
	Problems []Problem
}

// Planned is an item as the plan sees it. Phase is -1 outside a phase, Wave -1 for one that no
// entry names, or two do. Kind is "filed", "fog" or "plain".
type Planned struct {
	Line, Phase, Wave int
	Checked           bool
	Task, Kind, Title string
}

// Problem is a wave entry that cannot be placed: "unmatched", "ambiguous" or "repeated". Its wave
// holds those after it.
type Problem struct {
	Wave       int
	Why, Entry string
}

// cut splits an item into its task id, its kind and what follows them.
func cut(text string) (task, kind, rest string) {
	kind = "plain"
	switch {
	case countFiled.MatchString(text):
		// The same grammar as a task's id: no leading dot or dash.
		if id := countFiled.FindStringSubmatch(text)[1]; id[0] != '.' && id[0] != '-' {
			return id, "filed", anyFiled.ReplaceAllString(text, "")
		}
	case strings.HasPrefix(text, "fog:"):
		return "", "fog", fogLead.ReplaceAllString(text, "")
	}
	return "", kind, text
}

// clean is a title as a row holds it.
func clean(s string) string {
	if t := strings.Trim(strings.ReplaceAll(s, "\t", " "), asciiBlanks); t != "" {
		return t
	}
	return "-"
}

// Parts are what a person reads of an item: its title, what follows the title's dash, and the names
// its "(after: …)" gives.
func Parts(text string) (title, goal string, waits []string) {
	title, goal, waits = parts(text)
	return clean(title), goal, waits
}

// parts is Parts with the title as written: an empty one stays empty, since a wave entry is compared
// with that and never with the "-" shown for it.
func parts(text string) (title, goal string, waits []string) {
	_, _, rest := cut(text)
	if at := afterMark.FindStringIndex(rest); at != nil {
		for _, part := range strings.Split(rest[at[1]:], "after:") {
			if end := dash.FindStringIndex(part); end != nil {
				part = part[:end[0]]
			}
			if name := strings.Trim(part, asciiBlanks+"`;)"); name != "" {
				waits = append(waits, name)
			}
		}
		rest = rest[:at[0]]
	}
	if at := dash.FindStringIndex(rest); at != nil {
		rest, goal = rest[:at[0]], strings.Trim(rest[at[1]:], asciiBlanks)
	}
	return rest, goal, waits
}

// norm is how a wave entry and a title are compared: no backticks, one space, A to Z folded.
func norm(s string) string {
	b := []byte(strings.Trim(spaces.ReplaceAllString(strings.ReplaceAll(s, "`", ""), " "), asciiBlanks))
	for i, c := range b {
		if c >= 'A' && c <= 'Z' {
			b[i] = c + 'a' - 'A'
		}
	}
	return string(b)
}

// Plan reads the waves and the items they name.
func (r *Roadmap) Plan() Plan {
	type raw struct {
		line, phase int
		checked     bool
		text        string
	}
	type entry struct {
		wave int
		text string
	}
	var p Plan
	var items []raw
	var entries []entry
	phase, inWaves := -1, false
	// What a continuation line goes on: an item, or a wave's text.
	item, wave, waveText := false, -1, ""
	end := func() {
		item = false
		if wave < 0 {
			return
		}
		for part := range strings.SplitSeq(waveText, ";") {
			e := strings.Trim(part, asciiBlanks)
			e = strings.Trim(strings.TrimSuffix(e, "."), asciiBlanks)
			if e != "" && !strings.HasPrefix(e, "<") {
				entries = append(entries, entry{wave, e})
			}
		}
		wave = -1
	}
	for n, line := range r.lines.awk() {
		switch {
		case section.MatchString(line):
			end()
			var title string
			phase, title = sectionHead(line)
			inWaves = phase < 0 && wavesTitle.MatchString(title)
			p.HasWaves = p.HasWaves || inWaves
		case itemLead.MatchString(line):
			end()
			if text := itemLead.ReplaceAllString(line, ""); !strings.HasPrefix(text, "<") {
				items, item = append(items, raw{n, phase, mark.MatchString(line), text}), true
			}
		case inWaves && waveEntry.MatchString(line):
			end()
			wave, _ = strconv.Atoi(line[:strings.IndexByte(line, '.')])
			waveText = waveLead.ReplaceAllString(line, "")
			if !slices.Contains(p.Waves, wave) {
				p.Waves = append(p.Waves, wave)
			}
		case continues(line) && item:
			items[len(items)-1].text += " " + strings.Trim(line, asciiBlanks)
		case continues(line) && wave >= 0:
			waveText += " " + strings.Trim(line, asciiBlanks)
		default:
			end()
		}
	}
	end()
	slices.Sort(p.Waves)
	titles := make([]string, len(items))
	for i, it := range items {
		task, kind, _ := cut(it.text)
		title, _, _ := Parts(it.text)
		written, _, _ := parts(it.text)
		titles[i] = norm(written)
		p.Items = append(p.Items, Planned{Line: it.line, Phase: it.phase, Wave: -1, Checked: it.checked, Task: task, Kind: kind, Title: title})
	}
	// The entry that named each item first, and the items two entries name.
	first, repeated := map[int]int{}, map[int]bool{}
	for k, e := range entries {
		id, name := strings.Trim(strings.ReplaceAll(e.text, "`", ""), asciiBlanks), norm(e.text)
		hit, hits := 0, 0
		for i, it := range p.Items {
			if it.Task != "" && id == it.Task || titles[i] != "" && name == titles[i] {
				hit, hits = i, hits+1
			}
		}
		switch {
		case hits == 0:
			p.Problems = append(p.Problems, Problem{e.wave, "unmatched", clean(e.text)})
		case hits > 1:
			p.Problems = append(p.Problems, Problem{e.wave, "ambiguous", clean(e.text)})
		default:
			f, named := first[hit]
			if !named {
				first[hit] = k
				continue
			}
			if !repeated[hit] {
				repeated[hit] = true
				p.Problems = append(p.Problems, Problem{entries[f].wave, "repeated", clean(entries[f].text)})
			}
			p.Problems = append(p.Problems, Problem{e.wave, "repeated", clean(e.text)})
		}
	}
	for i, k := range first {
		if !repeated[i] {
			p.Items[i].Wave = entries[k].wave
		}
	}
	return p
}

// Decide is where each wave stands, "merged", "open" or "waiting", and what each item of the plan
// waits for or may do next: "done", "unscheduled", "wait", "fog", "file", "find", "start",
// "abandoned", "unarchive" or "running". of says what the files and the records know of an item's
// task: "fog", "not-filed", "done", "no-workspace", "not-started" or its status, and whether its
// work has merged. A checked item has merged whatever it says.
func (p Plan) Decide(of func(Planned) (state string, merged bool)) (waves map[int]string, next []string) {
	states, unmerged := make([]string, len(p.Items)), map[int]bool{}
	for _, x := range p.Problems {
		unmerged[x.Wave] = true
	}
	merged := make([]bool, len(p.Items))
	for i, it := range p.Items {
		states[i], merged[i] = of(it)
		if merged[i] = merged[i] || it.Checked; !merged[i] && it.Wave >= 0 {
			unmerged[it.Wave] = true
		}
	}
	// A merged wave after an unmerged one is shown merged, but what is left in it still waits.
	waves, reached, open := map[int]string{}, map[int]bool{}, true
	for _, w := range p.Waves {
		reached[w] = open
		switch {
		case !unmerged[w]:
			waves[w] = "merged"
		case open:
			waves[w] = "open"
		default:
			waves[w] = "waiting"
		}
		open = open && !unmerged[w]
	}
	for i, it := range p.Items {
		word := "running"
		switch {
		case merged[i]:
			word = "done"
		case it.Wave < 0:
			word = "unscheduled"
		case !reached[it.Wave]:
			word = "wait"
		default:
			if w, ok := mayDo[states[i]]; ok {
				word = w
			}
		}
		next = append(next, word)
	}
	return waves, next
}
