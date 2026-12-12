package ikuaiapi

import (
	"errors"
	"fmt"
)

// ErrTruncated indicates a configured page or client limit prevented a complete result.
var ErrTruncated = errors.New("API pagination exceeded configured limit")

// Error contains only bounded classifications, never response bodies, URLs or credentials.
type Error struct {
	Endpoint   string
	Kind       string
	StatusCode int
	cause      error
}

func (e *Error) Error() string {
	if e.StatusCode != 0 {
		return fmt.Sprintf("API %s: %s (HTTP %d)", e.Endpoint, e.Kind, e.StatusCode)
	}
	return fmt.Sprintf("API %s: %s", e.Endpoint, e.Kind)
}

func (e *Error) Unwrap() error { return e.cause }

func protocolError(endpoint string) error { return &Error{Endpoint: endpoint, Kind: "protocol_error"} }
