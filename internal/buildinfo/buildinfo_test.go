package buildinfo

import (
	"runtime/debug"
	"testing"
)

func TestVersionOf(t *testing.T) {
	build := func(version string) *debug.BuildInfo {
		return &debug.BuildInfo{Main: debug.Module{Version: version}}
	}

	tests := []struct {
		name string
		info *debug.BuildInfo
		ok   bool
		want string
	}{
		{"stamped version", build("v1.2.3"), true, "v9.9.9"},
		{"no build information", nil, false, Unknown},
		{"build information not reported as read", build("v1.2.3"), false, Unknown},
		{"nil build information", nil, true, Unknown},
		{"empty version", build(""), true, Unknown},
		{"development build", build("(devel)"), true, Unknown},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := versionOf(tt.info, tt.ok); got != tt.want {
				t.Errorf("versionOf() = %q, want %q", got, tt.want)
			}
		})
	}
}

// A test binary carries no version worth pinning, so only the promise is checked.
func TestVersionIsNeverEmpty(t *testing.T) {
	if Version() == "" {
		t.Error("Version() is empty")
	}
}
