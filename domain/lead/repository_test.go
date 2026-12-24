package lead

import "testing"

// A script is told the repository by the address of what was merged, whichever forge it is on.
func TestTheRepositoryIsReadFromTheAddressOfWhatWasMerged(t *testing.T) {
	t.Parallel()
	for path, want := range map[string]string{
		"/owner/name/pull/12":                     "owner/name",
		"/group/sub/name/-/merge_requests/3":      "group/sub/name",
		"/group/pull/requests/-/merge_requests/3": "group/pull/requests",
		"/owner/name":                             "",
	} {
		if got := repositoryOf(path); got != want {
			t.Errorf("%s: %q, want %q", path, got, want)
		}
	}
}
