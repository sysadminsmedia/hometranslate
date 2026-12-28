//go:build !linux

package sync

import (
	"errors"
	"time"
)

var killDelay time.Duration

func killAll(int) error { return errors.New("build scripts can only be kept apart on Linux") }
