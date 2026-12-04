package update

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/cloverworks-hq/rumpty-cli/internal/credentials"
)

const (
	EnvDisable    = "RUMPTY_NO_UPDATE_NOTIFIER"
	checkInterval = 24 * time.Hour
	fetchTimeout  = 2 * time.Second
	exitWait      = 200 * time.Millisecond
	stateFileName = "update-check.json"
	installHint   = "curl -fsSL https://get.rumptycloud.com | sh"
)

// checking tracks background checks so tests can wait for them.
var checking sync.WaitGroup

var LatestReleaseURL = "https://api.github.com/repos/cloverworks-hq/rumpty-cli/releases/latest"

type state struct {
	CheckedAt time.Time `json:"checked_at"`
	Latest    string    `json:"latest,omitempty"`
}

// Start checks for a newer release at most once a day and returns a function
// that prints a one-line notice to w on that day's run when a newer release is
// known. The check runs in the background and is recorded as soon as it starts,
// so it is not retried every run. The returned function waits for it for at
// most exitWait; if it has not finished by then, the notice uses the release
// found by the previous check, and this one's result is used tomorrow.
func Start(ctx context.Context, current string, w io.Writer, userAgent string) func() {
	if _, ok := parse(current); !ok {
		return func() {}
	}
	path, err := statePath()
	if err != nil {
		return func() {}
	}
	saved := load(path)
	if time.Since(saved.CheckedAt) < checkInterval {
		return func() {}
	}
	checked := state{CheckedAt: time.Now().UTC(), Latest: saved.Latest}
	_ = save(path, checked)

	done := make(chan string, 1)
	checking.Add(1)
	go func() {
		defer checking.Done()
		latest := fetchLatest(ctx, userAgent)
		if latest != "" {
			checked.Latest = latest
			_ = save(path, checked)
		}
		done <- latest
	}()
	return func() {
		latest := saved.Latest
		select {
		case fresh := <-done:
			if fresh != "" {
				latest = fresh
			}
		case <-time.After(exitWait):
		}
		notify(w, current, latest)
	}
}

func notify(w io.Writer, current, latest string) {
	if !Newer(latest, current) {
		return
	}
	fmt.Fprintln(w)
	writeAvailable(w, current, latest)
}

// Report checks for the newest release now and writes how current compares to it.
// A failed check is written to errW rather than returned, so it never fails the
// command.
func Report(ctx context.Context, w, errW io.Writer, current, userAgent string) {
	latest, err := Latest(ctx, userAgent)
	if err != nil {
		fmt.Fprintf(errW, "Could not check for a newer release: %v\n", err)
		return
	}
	if _, ok := parse(current); !ok {
		fmt.Fprintf(w, "The latest release is %s. This %s build can't be compared with it.\n",
			strings.TrimPrefix(latest, "v"), current)
		return
	}
	if !Newer(latest, current) {
		fmt.Fprintln(w, "No newer release is available.")
		return
	}
	writeAvailable(w, current, latest)
}

func writeAvailable(w io.Writer, current, latest string) {
	fmt.Fprintf(w, "A new rumpty release is available: %s → %s\nUpdate with: %s\n",
		strings.TrimPrefix(current, "v"), strings.TrimPrefix(latest, "v"), installHint)
}

func fetchLatest(ctx context.Context, userAgent string) string {
	latest, err := Latest(ctx, userAgent)
	if err != nil {
		return ""
	}
	return latest
}

// Latest returns the tag of the newest release, or an error explaining why it
// could not be fetched.
func Latest(ctx context.Context, userAgent string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, fetchTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, LatestReleaseURL, nil)
	if err != nil {
		return "", fmt.Errorf("create release request: %w", err)
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", userAgent)
	resp, err := http.DefaultClient.Do(req) //nolint:gosec // fixed GitHub releases URL; only tests override it
	if err != nil {
		return "", fmt.Errorf("request latest release: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("request latest release: GitHub returned %s", resp.Status)
	}
	var release struct {
		TagName string `json:"tag_name"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&release); err != nil {
		return "", fmt.Errorf("read latest release: %w", err)
	}
	if _, ok := parse(release.TagName); !ok {
		return "", fmt.Errorf("unexpected release tag %q", release.TagName)
	}
	return release.TagName, nil
}

// Comparable reports whether version is a MAJOR.MINOR.PATCH release (with an
// optional leading "v") that Newer can compare; a dev build is not.
func Comparable(version string) bool {
	_, ok := parse(version)
	return ok
}

// Newer reports whether latest is a higher release than current. Both are
// MAJOR.MINOR.PATCH with an optional leading "v"; anything else is never newer.
func Newer(latest, current string) bool {
	l, ok := parse(latest)
	if !ok {
		return false
	}
	c, ok := parse(current)
	if !ok {
		return false
	}
	return slices.Compare(l[:], c[:]) > 0
}

func parse(v string) ([3]int, bool) {
	var out [3]int
	parts := strings.Split(strings.TrimPrefix(strings.TrimSpace(v), "v"), ".")
	if len(parts) != 3 {
		return out, false
	}
	for i, p := range parts {
		n, err := strconv.Atoi(p)
		if err != nil || n < 0 {
			return out, false
		}
		out[i] = n
	}
	return out, true
}

func statePath() (string, error) {
	dir, err := credentials.Dir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, stateFileName), nil
}

func load(path string) state {
	var s state
	data, err := os.ReadFile(path)
	if err != nil {
		return s
	}
	_ = json.Unmarshal(data, &s)
	return s
}

func save(path string, s state) error {
	data, err := json.Marshal(s)
	if err != nil {
		return err
	}
	return credentials.WriteSecretFile(path, append(data, '\n'))
}
