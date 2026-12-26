package release

import "testing"

// A number is one step from the last: of its first part, its second or its third, or none of these.
func TestStep(t *testing.T) {
	for _, c := range [][3]string{
		{"0.1.0", "0.2.0", "minor"}, {"0.1.0", "0.1.1", "patch"}, {"0.1.3", "1.0.0", "major"},
		{"0.1.3", "0.2.0", "minor"}, {"0.1.0", "0.3.0", ""}, {"0.1.0", "0.2.1", ""}, {"0.1.0", "0.1.0", ""},
		{"0.1.0", "soon", ""}, {"", "0.1.0", ""}, {"1.9.0", "1.10.0", "minor"},
	} {
		if got := Step(c[0], c[1]); got != c[2] {
			t.Errorf("%s to %s: %q, not %q", c[0], c[1], got, c[2])
		}
	}
}
