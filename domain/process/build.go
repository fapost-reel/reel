package process

import (
	"cmp"
	"encoding/json"
	"fmt"
	"maps"
	"regexp"
	"slices"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/external"
)

var stageName = regexp.MustCompile(`^[a-z][a-z0-9-]*$`)

// StageName reports whether a name has the form of a stage's.
func StageName(name string) bool { return stageName.MatchString(name) }

// layered is the merge of the files, with the file each stage and route was last named by.
type layered struct {
	maxAttempts *int
	executor    *ExecutorFile
	stages      map[string]StageFile
	routes      map[string][]string
	stageFrom   map[string]string
	routeFrom   map[string]string
	// ownExecutor says that the project's file named the general executor, and ownStages of which
	// stages it named one.
	ownExecutor bool
	ownStages   map[string]bool
}

func invalid(file, format string, args ...any) error {
	return fmt.Errorf("%w: %s: %s", ErrInvalid, file, fmt.Sprintf(format, args...))
}

// lay puts a file over what is there: a field it names replaces that field, a list and an
// executor whole.
func (l *layered) lay(name string, f File) error {
	if f.Schema == nil || *f.Schema != 1 {
		return invalid(name, "schema has to be 1")
	}
	// Not passed over: the person would believe that it still holds.
	if f.Autopilot != nil && f.Autopilot.Parallel != nil {
		return invalid(name, "autopilot.parallel is no longer read here: it stands in Reel's settings of the project, Tasks at a time; take the line out")
	}
	if err := check(name, "", f.Executor, f.MaxAttempts); err != nil {
		return err
	}
	if f.Executor != nil && f.Executor.Runtime == executors.Reel {
		return invalid(name, "executor: the runtime %s is for the stage %s alone", executors.Reel, Ship)
	}
	if f.Executor != nil {
		l.executor, l.ownExecutor = f.Executor, name == ProjectPath
	}
	if f.MaxAttempts != nil {
		l.maxAttempts = f.MaxAttempts
	}
	for _, stage := range slices.Sorted(maps.Keys(f.Stages)) {
		s := f.Stages[stage]
		at := "stages." + stage + "."
		// The contract has the name of a file among the instructions.
		if !stageName.MatchString(stage) || stage == contractName {
			return invalid(name, "stages: %q cannot be the name of a stage", stage)
		}
		if stage == Ship && name == ProjectPath {
			if field := fixed(s); field != "" {
				return invalid(name, "%s%s: the stage %s is Reel's and this is not changed", at, field, Ship)
			}
		}
		if err := check(name, at, s.Executor, s.MaxAttempts); err != nil {
			return err
		}
		if s.Executor != nil && (stage == Ship) != (s.Executor.Runtime == executors.Reel) {
			return invalid(name, "%sexecutor: the runtime %s is the stage %s's and no other's", at, executors.Reel, Ship)
		}
		for _, in := range s.Inputs {
			if !artifacts.Kind(in).Known() {
				return invalid(name, "%sinputs: there is no artifact %q", at, in)
			}
		}
		if s.Output != nil && !artifacts.Kind(*s.Output).Known() {
			return invalid(name, "%soutput: there is no artifact %q", at, *s.Output)
		}
		merged := l.stages[stage]
		if s.Inputs != nil {
			merged.Inputs = s.Inputs
		}
		if s.Output != nil {
			merged.Output = s.Output
		}
		if s.Executor != nil {
			merged.Executor = s.Executor
			l.ownStages[stage] = name == ProjectPath
		}
		if s.MaxAttempts != nil {
			merged.MaxAttempts = s.MaxAttempts
		}
		if s.ActsOutside != nil {
			merged.ActsOutside = s.ActsOutside
		}
		if s.Signal != nil {
			merged.Signal = s.Signal
		}
		l.stages[stage], l.stageFrom[stage] = merged, name
	}
	for _, class := range slices.Sorted(maps.Keys(f.Routes)) {
		if !Class(class).Valid() {
			return invalid(name, "routes.%s: a class is T0 to T4", class)
		}
		l.routes[class], l.routeFrom[class] = f.Routes[class], name
	}
	return nil
}

// sends reports whether a route of one of the classes, as written, has the stage ship.
func (l *layered) sends(classes ...Class) bool {
	return slices.ContainsFunc(classes, func(c Class) bool { return slices.Contains(l.routes[string(c)], Ship) })
}

// ownBeforeT4 reports whether the file describes a stage of its own under a name that Reel took for
// T4 alone, and names no inputs: in the project's routes it reads nothing, as it did before.
func (f *File) ownBeforeT4(name string) bool {
	s, described := f.Stages[name]
	return described && (name == "specify" || name == "alternatives") && s.Output != nil && s.Inputs == nil
}

// fixed names the first field, the inputs aside, that a file sets: for the stage ship a project may
// set none of them.
func fixed(s StageFile) string {
	switch {
	case s.Executor != nil:
		return "executor"
	case s.MaxAttempts != nil:
		return "max_attempts"
	case s.ActsOutside != nil:
		return "acts_outside"
	case s.Output != nil:
		return "output"
	}
	return ""
}

// external checks the stages with a signal, in a route or not: one that nothing ends would wait for
// ever. base is Reel's own file, whose stages all run in Reel.
func (l *layered) external(base File, instructions map[string][]byte) error {
	for _, name := range slices.Sorted(maps.Keys(l.stages)) {
		s, from, at := l.stages[name], l.stageFrom[name], "stages."+name+"."
		if s.Signal == nil {
			continue
		}
		if _, own := base.Stages[name]; own {
			return invalid(from, "%ssignal: the stage %s is Reel's own and does not happen outside it", at, name)
		}
		if !external.Signal(*s.Signal).Known() {
			return invalid(from, "%ssignal: there is no signal %q, only %s and %s", at, *s.Signal, external.Person, external.Approved)
		}
		if field := besideSignal(s); field != "" {
			return invalid(from, "%s%s: a stage with a signal happens outside Reel and has no other field", at, field)
		}
		for _, file := range []string{name + ".md", name + sectionsSuffix} {
			if _, ok := instructions[file]; ok {
				return invalid(InstructionsDir+"/"+file, "the stage %s happens outside Reel and takes no instruction", name)
			}
		}
	}
	return nil
}

// besideSignal names the first field that a stage has beside its signal.
func besideSignal(s StageFile) string {
	if s.Inputs != nil {
		return "inputs"
	}
	return fixed(s)
}

func check(name, at string, e *ExecutorFile, maxAttempts *int) error {
	switch {
	case e == nil:
	case e.Runtime == executors.Reel:
		if e.Provider != "" || e.Model != "" {
			return invalid(name, "%sexecutor: the runtime %s has no provider and no model", at, executors.Reel)
		}
	case e.Runtime == "" || e.Provider == "" || e.Model == "":
		return invalid(name, "%sexecutor needs a runtime, a provider and a model", at)
	}
	if maxAttempts != nil && *maxAttempts < 1 {
		return invalid(name, "%smax_attempts is below 1", at)
	}
	return nil
}

// Build lays the project's file and instructions over Reel's defaults and checks the result.
// base is the decoded DefaultFile; project is nil when the project has no file. instructions are
// the files of InstructionsDir by their names.
func Build(base File, project *File, instructions map[string][]byte) (Process, error) {
	l := &layered{stages: map[string]StageFile{}, routes: map[string][]string{}, stageFrom: map[string]string{}, routeFrom: map[string]string{}, ownStages: map[string]bool{}}
	if err := l.lay(DefaultPath, base); err != nil {
		return Process{}, err
	}
	if project != nil {
		if err := l.lay(ProjectPath, *project); err != nil {
			return Process{}, err
		}
	}
	// Reel's own T4 beside routes that send nothing sends nothing either: the project makes no pull
	// requests, and one route that does would have the forge asked for every task without a class.
	reels := l.routeFrom[string(T4)] == DefaultPath && project != nil
	if reels && !l.sends(T0, T1, T2, T3) {
		l.routes[string(T4)] = slices.DeleteFunc(slices.Clone(l.routes[string(T4)]), func(name string) bool { return name == Ship })
	}
	if err := l.external(base, instructions); err != nil {
		return Process{}, err
	}
	// Every name a route or a description gives needs a text, used or not.
	outputs := map[string]artifacts.Kind{}
	for name, s := range l.stages {
		if s.Signal != nil {
			continue
		}
		outputs[name] = ""
		if s.Output != nil {
			outputs[name] = artifacts.Kind(*s.Output)
		}
	}
	texts, err := assemble(outputs, instructions)
	if err != nil {
		return Process{}, err
	}
	p := Process{Routes: Routes{}, Depths: map[Depth]Routes{Lean: {}, Hotfix: {}}, Instructions: map[string][]byte{}}
	versions := map[string]string{}
	for name, text := range texts {
		versions[name] = artifacts.Digest(text)
		p.Instructions[versions[name]] = text
	}
	// The routes as written, which also say what a route may do without.
	written, blame := Routes{}, map[Class]string{}
	for _, class := range slices.Sorted(maps.Keys(l.routes)) {
		from := l.routeFrom[class]
		route := Route{Class: Class(class)}
		for _, name := range l.routes[class] {
			if name == ReReview {
				return Process{}, invalid(from, "routes.%s: Reel adds the stage %s itself, take it out", class, name)
			}
			s, ok := l.stages[name]
			if !ok {
				return Process{}, invalid(from, "routes.%s: the stage %q is not described", class, name)
			}
			if s.Signal != nil {
				stage := external.Stage{Name: name, Signal: external.Signal(*s.Signal)}
				// A pull request is approved once, and what would the second one wait for?
				if at := slices.IndexFunc(route.External, func(e external.Stage) bool { return e.Name != name && e.Signal == stage.Signal }); at >= 0 && stage.Signal == external.Approved {
					return Process{}, invalid(ProjectPath, "routes.%s: the stages %s and %s both wait for the signal %s, and one of a route may", class, route.External[at].Name, name, stage.Signal)
				}
				route.External = append(route.External, stage)
				from = ProjectPath
				continue
			}
			if n := len(route.External); n > 0 {
				return Process{}, invalid(from, "routes.%s: the stage %s stands after %s, which happens outside Reel: such stages come last, after %s", class, name, route.External[n-1].Name, Ship)
			}
			if l.routeFrom[class] == ProjectPath && project.ownBeforeT4(name) {
				s.Inputs = nil
			}
			stage, err := l.stage(name, s)
			if err != nil {
				return Process{}, err
			}
			stage.InstructionVersion = versions[name]
			// Reel's own routes hold, so what a project's stage breaks is the project's.
			if l.stageFrom[name] == ProjectPath {
				from = ProjectPath
			}
			route.Stages = append(route.Stages, stage)
		}
		written[route.Class], blame[route.Class] = route, from
	}
	// Reel's own routes count too, as shipped: a project that replaced one, or that has another use
	// for a stage's name, still gets by without what Reel's stages would read there.
	known := slices.Collect(maps.Values(written))
	for _, names := range base.Routes {
		var route Route
		for _, name := range names {
			s := base.Stages[name]
			stage := Stage{Name: name}
			if s.Output != nil {
				stage.Output = artifacts.Kind(*s.Output)
			}
			route.Stages = append(route.Stages, stage)
		}
		known = append(known, route)
	}
	for _, class := range slices.Sorted(maps.Keys(written)) {
		for _, depth := range []Depth{Full, Lean, Hotfix} {
			if DepthFor(depth, "", class) != depth {
				continue
			}
			route := Route{Class: class, Stages: readable(trimmed(class, depth, written[class].Stages), known), External: written[class].External}
			if class == T4 {
				route.Stages = widened(route.Stages, func(name string) bool { return project != nil && project.Stages[name].Inputs != nil })
			}
			if depth != Full {
				route.Depth = depth
			}
			if err := l.addReReview(&route, versions[ReReview]); err != nil {
				return Process{}, err
			}
			stages := []*Stage{&route.ReReview}
			for i := range route.Stages {
				stages = append(stages, &route.Stages[i])
			}
			for _, s := range stages {
				if add := words(class, depth, *s); s.Name != "" && add != "" {
					text := []byte(string(texts[s.Name]) + "\n" + add)
					s.InstructionVersion = artifacts.Digest(text)
					p.Instructions[s.InstructionVersion] = text
				}
			}
			route.Version = version(route)
			if err := route.Validate(); err != nil {
				// A project that wrote no route for T4 did not ask for Reel's. Where its stages do not
				// fit that one, it has none, and its other classes go on.
				if class == T4 && reels {
					delete(p.Routes, T4)
					for _, trimmed := range p.Depths {
						delete(trimmed, T4)
					}
					break
				}
				return Process{}, invalid(blame[class], "routes.%s: %v", class, err)
			}
			if depth == Full {
				p.Routes[class] = route
			} else {
				p.Depths[depth][class] = route
			}
		}
	}
	if err := p.release(l, texts, versions, known); err != nil {
		return Process{}, err
	}
	if err := p.unclassed(l, base, texts); err != nil {
		return Process{}, err
	}
	p.ProjectExecutors = l.projects()
	return p, nil
}

// projects are the stages whose executor comes from the project's file: named for the stage, or
// generally where the stage names none.
func (l *layered) projects() map[string]bool {
	out := map[string]bool{}
	for name, s := range l.stages {
		switch {
		case s.Executor == nil && l.ownExecutor, s.Executor != nil && l.ownStages[name]:
			out[name] = true
		}
	}
	return out
}

// addReReview gives a route that writes a change the reader of a repair, with those of its inputs
// that are there by the first change.
func (l *layered) addReReview(route *Route, version string) error {
	described, ok := l.stages[ReReview]
	if !ok || route.last(artifacts.Change) < 0 {
		return nil
	}
	s, err := l.stage(ReReview, described)
	if err != nil {
		return err
	}
	s.InstructionVersion = version
	made := route.madeByChange()
	s.Inputs = slices.DeleteFunc(s.Inputs, func(in artifacts.Kind) bool { return !slices.Contains(made, in) })
	route.ReReview = s
	return nil
}

// stage is a merged description with what it leaves to the general fields.
func (l *layered) stage(name string, s StageFile) (Stage, error) {
	executor, attempts := s.Executor, s.MaxAttempts
	if executor == nil {
		executor = l.executor
	}
	if attempts == nil {
		attempts = l.maxAttempts
	}
	if executor == nil || attempts == nil {
		return Stage{}, invalid(l.stageFrom[name], "stages.%s has no executor or no max_attempts", name)
	}
	out := Stage{Name: name, MaxAttempts: *attempts, Executor: executor.executor()}
	for _, in := range s.Inputs {
		out.Inputs = append(out.Inputs, artifacts.Kind(in))
	}
	if s.Output != nil {
		out.Output = artifacts.Kind(*s.Output)
	}
	out.Checks = out.Output == artifacts.Verification
	out.Evidence = out.Checks
	out.Stacks = out.Checks
	out.Inert = out.Checks
	out.Access = out.Checks
	out.Place = out.Checks
	out.Covers = out.Checks
	out.Proves = out.Checks
	out.Carries = out.Checks
	out.Compares = out.Checks
	out.Grounds = out.Output == artifacts.Verification
	out.Named = out.Grounds
	out.Knowledge = out.Checks
	out.Hooks = slices.Contains([]artifacts.Kind{artifacts.Verification, artifacts.Knowledge, artifacts.PullRequest}, out.Output)
	out.Settles = out.Output == artifacts.Knowledge
	if s.ActsOutside != nil {
		out.ActsOutside = *s.ActsOutside
	}
	return out, nil
}

// version names a finished route: its class and a digest of everything a run would follow, so
// that a comment or another order in a file changes nothing.
func version(r Route) string {
	type stage struct {
		Name                     string
		Inputs                   []artifacts.Kind
		Output                   artifacts.Kind
		MaxAttempts              int
		Runtime, Provider, Model string
		Instruction              string
		ActsOutside              bool
		Checks                   bool            `json:",omitempty"`
		Evidence                 bool            `json:",omitempty"`
		Hooks                    bool            `json:",omitempty"`
		Settles                  bool            `json:",omitempty"`
		Knowledge                bool            `json:",omitempty"`
		Stacks                   bool            `json:",omitempty"`
		Inert                    bool            `json:",omitempty"`
		Access                   bool            `json:",omitempty"`
		Covers                   bool            `json:",omitempty"`
		Proves                   bool            `json:",omitempty"`
		Carries                  bool            `json:",omitempty"`
		Place                    bool            `json:",omitempty"`
		Compares                 bool            `json:",omitempty"`
		Grounds                  bool            `json:",omitempty"`
		Named                    bool            `json:",omitempty"`
		Signal                   external.Signal `json:",omitempty"`
	}
	var stages []stage
	all := r.Stages
	if r.HasReReview() {
		all = append(slices.Clone(all), r.ReReview)
	}
	for _, s := range all {
		stages = append(stages, stage{s.Name, s.Inputs, s.Output, s.MaxAttempts,
			s.Executor.Runtime, s.Executor.Provider, s.Executor.Model, s.InstructionVersion, s.ActsOutside, s.Checks, s.Evidence, s.Hooks, s.Settles, s.Knowledge, s.Stacks, s.Inert, s.Access, s.Covers, s.Proves, s.Carries, s.Place, s.Compares, s.Grounds, s.Named, ""})
	}
	for _, s := range r.External {
		stages = append(stages, stage{Name: s.Name, Signal: s.Signal})
	}
	encoded, err := json.Marshal(stages)
	if err != nil {
		panic(err) // strings, numbers and booleans always encode
	}
	return cmp.Or(string(r.Class), "unclassed") + "/" + artifacts.Digest(encoded)[:12]
}
