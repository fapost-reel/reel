package jigformat

import (
	"regexp"
	"strconv"
	"strings"
	"time"
)

// A session of Jig that works on a task keeps a record of it in .ai/runtime/taken/<task>/<session>,
// "key: value" lines that it rewrites while it works. The record holds the task while the file was
// written no longer ago than checkout.busy_ttl and no line of it says that the session ended. A
// record that says nothing else readable holds all the same, as it does to Jig.

// Ended reports whether the record says that its session ended.
func Ended(record []byte) bool {
	for line := range strings.SplitSeq(string(record), "\n") {
		if strings.HasPrefix(strings.TrimSuffix(line, "\r"), "ended: ") {
			return true
		}
	}
	return false
}

// RecordValue is what the first "key: value" line of a record says of key, "" when none does.
func RecordValue(record []byte, key string) string {
	for line := range strings.SplitSeq(string(record), "\n") {
		if value, ok := strings.CutPrefix(strings.TrimSuffix(line, "\r"), key+": "); ok {
			return value
		}
	}
	return ""
}

var duration = regexp.MustCompile(`^([0-9]{1,9})([dhms]?)$`)

// Duration reads a duration as Jig does, a number without a unit being days, and reports whether the
// value is one.
func Duration(value string) (time.Duration, bool) {
	m := duration.FindStringSubmatch(value)
	if m == nil {
		return 0, false
	}
	unit := map[string]time.Duration{"h": time.Hour, "m": time.Minute, "s": time.Second}[m[2]]
	if unit == 0 {
		unit = 24 * time.Hour
	}
	// Nine digits of days would overflow, and nobody means a time past this.
	const longest = 100_000 * 24 * time.Hour
	n, _ := strconv.ParseInt(m[1], 10, 64)
	return time.Duration(min(n, int64(longest/unit))) * unit, true
}

// BusyTTL is how long a record holds by a project's config file: its checkout.busy_ttl, read as
// Jig reads a key, or 12 hours when the file sets none or one Jig cannot read.
func BusyTTL(config []byte) time.Duration {
	value, _ := split(config).configValue("checkout.busy_ttl")
	if d, ok := Duration(value); ok {
		return d
	}
	return 12 * time.Hour
}
