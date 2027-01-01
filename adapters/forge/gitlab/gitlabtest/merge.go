package gitlabtest

import (
	"encoding/json"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"time"
)

// Pipeline is one of the project. A child has the source "parent_pipeline".
type Pipeline struct {
	ID                                int
	SHA, Ref, Status, Source, Created string
	// Updated is when it changed last, which for one that is over is its end; none is given when empty.
	Updated string
	Jobs    []Job
}

// Job is one of a pipeline. A trigger starts another pipeline, a retried one was run again.
type Job struct {
	Name, Status                   string
	Trigger, Retried, AllowFailure bool
}

// Version is one push a merge request has seen.
type Version struct{ SHA, Created string }

// Now is a time later than every one given before.
func (s *Server) Now() string {
	s.minutes++
	return time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC).Add(time.Duration(s.minutes) * time.Minute).Format("2006-01-02T15:04:05.000Z07:00")
}

// MergeRef is the ref of the pipelines of the merged result of a merge request.
func MergeRef(iid int) string { return "refs/merge-requests/" + strconv.Itoa(iid) + "/merge" }

// AddPipeline places a pipeline and, unless it is a child, makes it the stored head pipeline of the
// merge requests it runs for.
func (s *Server) AddPipeline(p Pipeline) Pipeline {
	p.ID = 500 + len(s.Pipelines)
	if p.Created == "" {
		p.Created = s.Now()
	}
	s.Pipelines = append(s.Pipelines, p)
	for i := range s.Merges {
		if m := &s.Merges[i]; p.Source != "parent_pipeline" && (p.SHA == m.SHA || p.Ref == MergeRef(m.IID)) {
			m.HeadPipeline = p.ID
		}
	}
	return p
}

// Push moves the branch of a merge request. Its head pipeline stays until a new one comes.
func (s *Server) Push(iid int, sha string) {
	m := &s.Merges[iid-1]
	m.SHA = sha
	m.Versions = append(m.Versions, Version{sha, s.Now()})
}

func described(p Pipeline) map[string]any {
	out := map[string]any{"id": p.ID, "sha": p.SHA, "ref": p.Ref, "status": p.Status, "source": p.Source, "created_at": p.Created}
	if p.Updated != "" {
		out["updated_at"] = p.Updated
	}
	return out
}

// one is a merge request asked alone, which alone shows its head pipeline.
func (s *Server) one(m Merge) map[string]any {
	out := shown(m)
	out["head_pipeline"] = nil
	if at := slices.IndexFunc(s.Pipelines, func(p Pipeline) bool { return p.ID == m.HeadPipeline }); at >= 0 {
		out["head_pipeline"] = described(s.Pipelines[at])
	}
	if value, set := m.Set["head_pipeline"]; set {
		out["head_pipeline"] = value
	}
	return out
}

// ofCommit lists the pipelines of a commit, without children unless they are asked for.
func (s *Server) ofCommit(sha, source string) (found []map[string]any) {
	for _, p := range slices.Backward(s.Pipelines) {
		if (sha == "" || p.SHA == sha) && (source == "" && p.Source != "parent_pipeline" || source == p.Source) {
			found = append(found, described(p))
		}
	}
	return found
}

// ofMerge lists the pipelines of a merge request: those of its refs and of its branch, of earlier
// commits too.
func (s *Server) ofMerge(m Merge) (found []map[string]any) {
	head := "refs/merge-requests/" + strconv.Itoa(m.IID) + "/head"
	for _, p := range slices.Backward(s.Pipelines) {
		if p.Source != "parent_pipeline" && (p.Ref == m.Source || p.Ref == head || p.Ref == MergeRef(m.IID)) {
			found = append(found, described(p))
		}
	}
	return found
}

// jobs lists builds alone: no triggers and none that was run again.
func jobs(p Pipeline, scope []string) (found []map[string]any) {
	for i, j := range p.Jobs {
		if !j.Trigger && !j.Retried && (len(scope) == 0 || slices.Contains(scope, j.Status)) {
			found = append(found, map[string]any{"id": p.ID*100 + i, "name": j.Name, "status": j.Status, "allow_failure": j.AllowFailure})
		}
	}
	return found
}

func paged(w http.ResponseWriter, query url.Values, found []map[string]any) []map[string]any {
	size, _ := strconv.Atoi(query.Get("per_page"))
	if size <= 0 || size > 100 {
		size = 20
	}
	page, _ := strconv.Atoi(query.Get("page"))
	from := min((max(page, 1)-1)*size, len(found))
	to := min(from+size, len(found))
	next := ""
	if to < len(found) {
		next = strconv.Itoa(max(page, 1) + 1)
	}
	w.Header().Set("X-Next-Page", next)
	return append([]map[string]any{}, found[from:to]...)
}

// merge merges as GitLab does: whatever the pipelines say, and whatever the branch holds when no
// commit is named.
func (s *Server) merge(r *http.Request, m *Merge, reply func(int, any), no func(int, string)) {
	s.MergeCalls++
	var body map[string]any
	if json.NewDecoder(r.Body).Decode(&body) != nil {
		body = map[string]any{}
	}
	s.Asked = append(s.Asked, body)
	if s.OnMerge != "" {
		s.Push(m.IID, s.OnMerge)
		s.OnMerge = ""
	}
	now := shown(*m)
	switch {
	case s.MayNotMerge:
		no(401, "401 Unauthorized")
	case m.State != "opened" || now["draft"] == true || now["has_conflicts"] == true:
		no(405, "405 Method Not Allowed")
	case body["sha"] != nil && body["sha"] != m.SHA:
		if s.AnotherCommit == 0 {
			no(409, "SHA does not match HEAD of source branch: "+m.SHA)
		} else {
			no(s.AnotherCommit, "Branch cannot be merged")
		}
	default:
		option := s.Info["squash_option"]
		m.Squashed = option == "always" || option != "never" && (body["squash"] == true || m.Squash)
		remove, told := body["should_remove_source_branch"]
		m.Deleted = remove == true || !told && m.RemoveSource
		m.State, m.MergedAt = "merged", s.Now()
		if s.Underway {
			s.Underway, m.State = false, "locked"
		}
		reply(200, s.one(*m))
	}
}
