package app_test

import (
	"bytes"
	"os"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/cloverworks-hq/rumpty-cli/internal/app"
	"github.com/cloverworks-hq/rumpty-cli/internal/term"
)

func TestRuntimeErrOut_usesTheErrorStream(t *testing.T) {
	var buf bytes.Buffer
	rt := &app.Runtime{Streams: term.Streams{ErrOut: &buf}}
	assert.Same(t, &buf, rt.ErrOut())
}

func TestRuntimeErrOut_fallsBackToStderr(t *testing.T) {
	rt := &app.Runtime{}
	assert.Same(t, os.Stderr, rt.ErrOut())
}
