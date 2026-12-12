//go:build unix

package config

import (
	"os"
	"syscall"
)

// Nonblocking open closes the stat/open race if a regular secret is replaced by
// a FIFO. Regular files and Kubernetes-style symlinked secret files still work.
func openTokenFile(path string) (*os.File, error) {
	return os.OpenFile(path, os.O_RDONLY|syscall.O_NONBLOCK, 0)
}
