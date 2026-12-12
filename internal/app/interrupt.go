package app

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strings"
	"syscall"

	"github.com/cloverworks-hq/rumpty-cli/internal/term"
)

type StillRunning struct {
	What  string
	Check string
}

type InterruptedError struct {
	StillRunning
	Signal os.Signal
}

func (e *InterruptedError) Error() string {
	return "stopped waiting: " + e.What
}

func (e *InterruptedError) ExitCode() int {
	if s, ok := e.Signal.(syscall.Signal); ok {
		return 128 + int(s)
	}
	return 130
}

func (e *InterruptedError) Print(w io.Writer) {
	_, _ = fmt.Fprintf(w, "Stopped waiting. %s.\n", e.What)
	if e.Check != "" {
		_, _ = fmt.Fprintln(w, term.Muted(w, "Check with: "+e.Check))
	}
}

func (rt *Runtime) Wait(ctx context.Context, spin *term.Spinner, still StillRunning, wait func(context.Context) error) error {
	sigs := make(chan os.Signal, 1)
	for _, sig := range []os.Signal{os.Interrupt, syscall.SIGTERM} {
		if !signal.Ignored(sig) {
			signal.Notify(sigs, sig)
		}
	}
	defer signal.Stop(sigs)

	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	caught := make(chan os.Signal, 1)
	go func() {
		defer close(caught)
		select {
		case sig := <-sigs:
			signal.Stop(sigs)
			caught <- sig
			cancel()
		case <-ctx.Done():
			select {
			case sig := <-sigs:
				caught <- sig
			default:
			}
		}
	}()

	err := wait(ctx)
	cancel()
	sig, interrupted := <-caught
	if !interrupted || !errors.Is(err, context.Canceled) {
		return err
	}
	spin.Stop()
	if ws := rt.workspace(); ws != "" && still.Check != "" {
		still.Check += " --ws " + ws
	}
	return &InterruptedError{StillRunning: still, Signal: sig}
}

func (rt *Runtime) workspace() string {
	if rt.Config == nil {
		return ""
	}
	return strings.TrimSpace(rt.Config.Workspace)
}
