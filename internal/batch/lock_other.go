//go:build !darwin && !dragonfly && !freebsd && !linux && !netbsd && !openbsd

package batch

import (
	"errors"
	"os"
)

func lockFile(*os.File) error { return errors.New("runner requires Unix advisory file locking") }
