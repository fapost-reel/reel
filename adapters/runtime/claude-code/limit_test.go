package claudecode

import (
	"strings"
	"testing"
	"time"

	"github.com/fapost-reel/reel/domain/artifacts"
	"github.com/fapost-reel/reel/domain/executors"
)

// When a limit ends is the provider's word alone: a refusal of the requests, not of one window.
func TestTheResetOfALimitThatRefusedIsKept(t *testing.T) {
	t.Parallel()
	limit := func(status, resets string) string {
		return `{"type":"rate_limit_event","rate_limit_info":{"status":"` + status + `","rateLimitType":"five_hour","resetsAt":` + resets +
			`,"unifiedWindows":{"seven_day":{"status":"rejected","resetsAt":1900000000}}}}`
	}
	const (
		refused = `{"type":"result","is_error":true,"api_error_status":429,"result":"no"}`
		vague   = `{"type":"result","is_error":true,"result":"stopped"}`
		cut     = `{"type":"result","is_error":true,"terminal_reason":"api_error","result":"no"}`
		login   = `{"type":"result","is_error":true,"api_error_status":401,"result":"no"}`
		done    = `{"type":"result","is_error":false,"result":"done"}`
	)
	reset := time.Unix(1800000000, 0)
	for name, c := range map[string]struct {
		stream []string
		kind   executors.ErrorKind
		resets time.Time
	}{
		"a refusal":              {[]string{limit("rejected", "1800000000"), refused}, executors.ProviderLimit, reset},
		"of no known kind":       {[]string{limit("rejected", "1800000000"), vague}, executors.ProviderLimit, reset},
		"cut on the way":         {[]string{limit("rejected", "1800000000"), cut}, executors.ProviderLimit, reset},
		"the newest refusal":     {[]string{limit("rejected", "1700000000"), limit("rejected", "1800000000"), refused}, executors.ProviderLimit, reset},
		"allowed again":          {[]string{limit("rejected", "1800000000"), limit("allowed", "1800000000"), refused}, executors.ProviderLimit, time.Time{}},
		"one window alone":       {[]string{limit("allowed_warning", "1800000000"), vague}, executors.Unknown, time.Time{}},
		"paid past the limit":    {[]string{strings.Replace(limit("rejected", "1800000000"), `"status":"rejected",`, `"status":"rejected","overageStatus":"allowed",`, 1), vague}, executors.Unknown, time.Time{}},
		"a login that failed":    {[]string{limit("rejected", "1800000000"), login}, executors.Authentication, time.Time{}},
		"a turn that ended well": {[]string{limit("rejected", "1800000000"), done}, "", time.Time{}},
	} {
		f := newRun(t, lines(c.stream...), artifacts.Specification)
		f.sandbox.act = outputs(t, map[string]string{"specification.md": "# Spec\n"})
		res := result(t, f.start(t))
		if res.Failure.Kind != c.kind || !res.ResetsAt.Equal(c.resets) {
			t.Errorf("%s: %q reset at %v, want %q at %v", name, res.Failure.Kind, res.ResetsAt, c.kind, c.resets)
		}
	}
}
