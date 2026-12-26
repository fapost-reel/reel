package main

import (
	"os/user"
	"strings"
)

// systemName is how a fault report names the system: "macOS 15", from the product version that the
// system itself gives ("15.2"). Anything else is "", which the report writes as unknown.
func systemName(productVersion string) string {
	major, _, _ := strings.Cut(strings.TrimSpace(productVersion), ".")
	if major == "" || len(major) > 2 || strings.Trim(major, "0123456789") != "" {
		return ""
	}
	return "macOS " + major
}

// userName is the name of the system's user, or "" where it is not known.
func userName() string {
	u, err := user.Current()
	if err != nil {
		return ""
	}
	return u.Username
}
