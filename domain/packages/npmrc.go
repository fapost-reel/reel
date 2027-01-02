package packages

import (
	"fmt"
	"regexp"
	"strings"
)

var (
	secret = regexp.MustCompile(`(?i)_auth|_password|token|username|certfile|keyfile|^(cert|key)$|^//`)
	// option is a name that may be told to a person. Any other may be a key put in the wrong place.
	option = regexp.MustCompile(`^[a-z]{2,12}(-[a-z]{2,12}){1,4}$`)
)

// npmrc reads the project's .npmrc, which npm itself never sees: whether it means another registry or a key.
func (l *Lock) npmrc(text string) {
	for i, line := range strings.Split(strings.NewReplacer("\ufeff", "", "\r\n", "\n", "\r", "\n").Replace(text), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || line[0] == ';' || line[0] == '#' {
			continue
		}
		key, value, given := strings.Cut(line, "=")
		key = strings.TrimSuffix(strings.Trim(strings.TrimSpace(key), `"'`), "[]")
		value = strings.TrimSpace(value)
		if cut := strings.IndexAny(value, ";#"); cut >= 0 {
			value = value[:cut]
		}
		value = strings.Trim(strings.TrimSpace(value), `"'`)
		switch {
		case secret.MatchString(key), strings.ContainsAny(key, `[]\$`):
			l.refuse("private registry: .npmrc holds a key of a registry or a name Reel does not read, line %d", i+1)
		case key == "registry" || strings.HasSuffix(key, ":registry"):
			if strings.TrimSuffix(value, "/") != "https://registry.npmjs.org" {
				l.refuse("private registry: .npmrc names another registry than registry.npmjs.org")
			}
		case key == "legacy-peer-deps":
			if given && value != "true" && value != "false" {
				l.refuse("legacy-peer-deps of .npmrc is neither true nor false")
			}
			l.LegacyPeers = !given || value == "true"
		case given && option.MatchString(key):
			l.Ignored = append(l.Ignored, key)
		default:
			l.Ignored = append(l.Ignored, fmt.Sprintf("line %d", i+1))
		}
	}
}
