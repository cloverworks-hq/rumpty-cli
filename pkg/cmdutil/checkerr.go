package cmdutil

import (
	"errors"
	"fmt"
	"os"

	"github.com/cloverworks-hq/rumpty-cli/internal/app"
	"github.com/cloverworks-hq/rumpty-cli/internal/config"
	"github.com/cloverworks-hq/rumpty-cli/internal/term"
)

type ExitError struct {
	Code int
	Err  error
}

func (e *ExitError) Error() string {
	if e.Err != nil {
		return e.Err.Error()
	}
	return fmt.Sprintf("exit status %d", e.Code)
}

func (e *ExitError) Unwrap() error { return e.Err }

func CheckErr(err error) {
	if err == nil {
		return
	}
	var exit *ExitError
	if errors.As(err, &exit) {
		if exit.Err != nil {
			term.PrintError(os.Stderr, exit.Err)
		}
		os.Exit(exit.Code)
	}
	if config.IsUsageError(err) {
		_, _ = fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}
	var stopped *app.InterruptedError
	if errors.As(err, &stopped) {
		stopped.Print(os.Stderr)
		os.Exit(stopped.ExitCode())
	}
	term.PrintError(os.Stderr, err)
	os.Exit(1)
}
