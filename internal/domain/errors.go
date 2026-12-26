package domain

import (
	"errors"
	"time"
)

// ErrorKind tells the model what it can do about a failure.
type ErrorKind string

// The kinds of failure.
const (
	KindInvalidInput      ErrorKind = "invalid_input"      // malformed, out of range or in the future
	KindNotFound          ErrorKind = "not_found"          // the source answered and has no such record
	KindNotSupported      ErrorKind = "not_supported"      // valid, but the source can't look it up yet
	KindSourceUnavailable ErrorKind = "source_unavailable" // the source failed or answered something unusable
	KindBusy              ErrorKind = "busy"               // this server is at its own limit towards the source
	KindInternal          ErrorKind = "internal"           // a bug
)

// Error is a failure that a tool reports to the model.
type Error struct {
	Kind       ErrorKind
	Message    string        // written for the model
	Source     string        // the institution, if one is involved
	RetryAfter time.Duration // zero if there is nothing to wait for
}

// Error returns the message only.
func (e *Error) Error() string {
	return e.Message
}

// KindOf returns the kind of the *Error in err's chain. Any other error is
// KindInternal, and no error has no kind.
func KindOf(err error) ErrorKind {
	if err == nil {
		return ""
	}
	var e *Error
	if errors.As(err, &e) {
		return e.Kind
	}
	return KindInternal
}
