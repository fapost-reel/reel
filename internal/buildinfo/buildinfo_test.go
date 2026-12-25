package buildinfo

import (
	"runtime/debug"
	"testing"
	"time"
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
		{"stamped version", build("v1.2.3"), true, "v1.2.3"},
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

func TestBuildOf(t *testing.T) {
	info := &debug.BuildInfo{Settings: []debug.BuildSetting{
		{Key: "vcs.revision", Value: "c0ec2d53c39c1de078a6e9623db3f31fde94adc9"},
		{Key: "vcs.time", Value: "2026-12-25T13:40:00Z"},
		{Key: "vcs.modified", Value: "true"},
	}}
	want := Build{Commit: "c0ec2d5", At: time.Date(2026, 12, 25, 13, 40, 0, 0, time.UTC), Changed: true}
	if got, ok := buildOf(info, true); !ok || got != want {
		t.Errorf("buildOf() = %+v, %v", got, ok)
	}
	for _, none := range []*debug.BuildInfo{nil, {}} {
		if got, ok := buildOf(none, true); ok {
			t.Errorf("buildOf(%v) = %+v", none, got)
		}
	}
}
