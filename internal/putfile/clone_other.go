//go:build !darwin

package putfile

import "errors"

// clone is APFS's; elsewhere the file is copied.
func clone(string, string) error { return errors.ErrUnsupported }
