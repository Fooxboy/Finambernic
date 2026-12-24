//go:build !linux

package resume

import "errors"

func Supported() bool       { return false }
func Load() (string, error) { return "", nil }
func Save(string) error     { return errors.ErrUnsupported }
func Forget() error         { return nil }
