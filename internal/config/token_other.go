//go:build !unix

package config

import "os"

func openTokenFile(path string) (*os.File, error) { return os.Open(path) }
