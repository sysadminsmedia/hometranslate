//go:build !linux

package sync

import "errors"

func killAll(int) error { return errors.New("build scripts can only be kept apart on Linux") }
