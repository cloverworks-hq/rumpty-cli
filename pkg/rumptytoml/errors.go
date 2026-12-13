package rumptytoml

import (
	"errors"
	"fmt"
	"strings"
)

// ErrNotFound is returned by Load when the directory has no rumpty.toml.
var ErrNotFound = errors.New(FileName + " not found")

// Error is one problem in a rumpty.toml. Line and Column are 1-based; 0 means unknown.
type Error struct {
	Line    int
	Column  int
	Message string
}

func (e *Error) Error() string {
	if e.Line <= 0 {
		return FileName + ": " + e.Message
	}
	return fmt.Sprintf("%s:%d: %s", FileName, e.Line, e.Message)
}

// Errors lists every problem found in a rumpty.toml, sorted by position.
type Errors []*Error

func (es Errors) Error() string {
	lines := make([]string, len(es))
	for i, e := range es {
		lines[i] = e.Error()
	}
	return strings.Join(lines, "\n")
}

// Unwrap lets errors.As find each *Error.
func (es Errors) Unwrap() []error {
	out := make([]error, len(es))
	for i, e := range es {
		out[i] = e
	}
	return out
}
