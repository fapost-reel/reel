package jig

import "github.com/fapost-reel/reel/domain/process"

// classOf is the class state names; one Jig does not have reads as none.
func classOf(s string) process.Class {
	if c := process.Class(s); c.Valid() {
		return c
	}
	return ""
}
