//go:build !darwin

package prepared

import "errors"

func clone(string, string) error { return errors.ErrUnsupported }
