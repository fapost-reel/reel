package main

import "testing"

func TestTheSystemIsNamedByItsMajorVersionAlone(t *testing.T) {
	for in, want := range map[string]string{"15.2": "macOS 15", "26": "macOS 26", " 14.7.1\n": "macOS 14",
		"": "", "x.1": "", "123.4": "", "15 ann": ""} {
		if got := systemName(in); got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
}
