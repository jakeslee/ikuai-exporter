//go:build unix

package config

import (
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

func TestTokenFIFOIsRejectedWithoutBlocking(t *testing.T) {
	path := filepath.Join(t.TempDir(), "token-pipe")
	if err := syscall.Mkfifo(path, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := ReadToken("", path); err == nil {
		t.Fatal("FIFO accepted as token file")
	}
	// Verify the open itself is nonblocking, including a replacement after pre-stat.
	done := make(chan error, 1)
	go func() {
		f, err := openTokenFile(path)
		if f != nil {
			f.Close()
		}
		done <- err
	}()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(time.Second):
		t.Fatal("FIFO open blocks without a writer")
	}
}
