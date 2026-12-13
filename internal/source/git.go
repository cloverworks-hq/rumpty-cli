package source

import (
	"context"
	"os/exec"
	"strings"
	"time"
)

const gitTimeout = 10 * time.Second

type GitState struct {
	Branch string
	Commit string
	Dirty  bool
}

func Git(ctx context.Context, dir string) *GitState {
	if _, err := exec.LookPath("git"); err != nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, gitTimeout)
	defer cancel()
	run := func(args ...string) (string, bool) {
		base := []string{"-C", dir, "-c", "core.fsmonitor=false", "--no-optional-locks"}
		out, err := exec.CommandContext(ctx, "git", append(base, args...)...).Output() //nolint:gosec // G204: fixed git arguments
		return strings.TrimSpace(string(out)), err == nil
	}
	if inside, ok := run("rev-parse", "--is-inside-work-tree"); !ok || inside != "true" {
		return nil
	}
	state := &GitState{}
	if commit, ok := run("rev-parse", "HEAD"); ok {
		state.Commit = commit
	}
	if branch, ok := run("rev-parse", "--abbrev-ref", "HEAD"); ok && branch != "HEAD" {
		state.Branch = branch
	}
	if status, ok := run("status", "--porcelain"); ok {
		state.Dirty = status != ""
	}
	return state
}
