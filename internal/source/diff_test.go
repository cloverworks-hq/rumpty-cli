package source

import (
	"bytes"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func diffAgainst(t *testing.T, archive *Archive, dir string) []Change {
	t.Helper()
	l, err := Scan(dir)
	require.NoError(t, err)
	fh, err := os.Open(archive.Path)
	require.NoError(t, err)
	defer fh.Close()
	changes, err := l.Diff(t.Context(), fh, true)
	require.NoError(t, err)
	return changes
}

func byPath(changes []Change) map[string]Change {
	out := map[string]Change{}
	for _, c := range changes {
		out[c.Path] = c
	}
	return out
}

func TestDiff_identicalTreesHaveNoChanges(t *testing.T) {
	dir := t.TempDir()
	writeTree(t, dir, map[string]string{"index.js": "a\nb\n", "lib/x.go": "package x\n", "logo.png": "\x89PNG\x00\x01"})
	assert.Empty(t, diffAgainst(t, pack(t, dir), dir))
}

func TestDiff_addedDeletedModifiedAndBinary(t *testing.T) {
	dir := t.TempDir()
	writeTree(t, dir, map[string]string{"keep.txt": "same\n", "edit.txt": "one\ntwo\nthree\n", "gone.txt": "bye\n", "img.bin": "\x00old"})
	archive := pack(t, dir)
	require.NoError(t, os.Remove(filepath.Join(dir, "gone.txt")))
	writeTree(t, dir, map[string]string{"edit.txt": "one\n2\nthree\nfour\n", "new.txt": "hello\n", "img.bin": "\x00newer"})

	got := byPath(diffAgainst(t, archive, dir))
	require.Len(t, got, 4)
	assert.NotContains(t, got, "keep.txt")

	edit := got["edit.txt"]
	assert.Equal(t, ChangeModified, edit.Status)
	assert.Equal(t, 2, edit.Added)
	assert.Equal(t, 1, edit.Deleted)
	assert.Contains(t, edit.Unified, "--- a/edit.txt\n+++ b/edit.txt\n")
	assert.Contains(t, edit.Unified, "-two\n+2\n")

	assert.Equal(t, Change{Path: "new.txt", Status: ChangeAdded, NewSize: 6, Added: 1, Unified: "--- /dev/null\n+++ b/new.txt\n@@ -0,0 +1 @@\n+hello\n"}, got["new.txt"])
	assert.Equal(t, ChangeDeleted, got["gone.txt"].Status)
	assert.Equal(t, 1, got["gone.txt"].Deleted)
	assert.Contains(t, got["gone.txt"].Unified, "+++ /dev/null")

	img := got["img.bin"]
	assert.True(t, img.Binary)
	assert.Equal(t, int64(4), img.OldSize)
	assert.Equal(t, int64(6), img.NewSize)
	assert.Empty(t, img.Unified)
}

func TestDiff_ignoredLocalFilesNeverShow(t *testing.T) {
	dir := t.TempDir()
	writeTree(t, dir, map[string]string{".gitignore": "local.log\ndist/\n", "app.js": "x\n"})
	archive := pack(t, dir)
	writeTree(t, dir, map[string]string{"local.log": "noise\n", "dist/bundle.js": "built\n", "node_modules/a/index.js": "dep\n"})
	assert.Empty(t, diffAgainst(t, archive, dir))
}

func TestDiff_largeFilesAreComparedWithoutKeepingTheirContents(t *testing.T) {
	prev := maxDiffBytes
	maxDiffBytes = 16
	t.Cleanup(func() { maxDiffBytes = prev })

	dir := t.TempDir()
	same := strings.Repeat("unchanged line\n", 100)
	writeTree(t, dir, map[string]string{"same.txt": same, "big.txt": strings.Repeat("a", 64), "small.txt": "x\n"})
	archive := pack(t, dir)
	writeTree(t, dir, map[string]string{"big.txt": strings.Repeat("b", 64)})

	got := diffAgainst(t, archive, dir)
	require.Len(t, got, 1)
	assert.Equal(t, Change{Path: "big.txt", Status: ChangeModified, OldSize: 64, NewSize: 64, TooLarge: true}, got[0])

	s, err := readSide(strings.NewReader(same), int64(len(same)), "644")
	require.NoError(t, err)
	assert.True(t, s.large)
	assert.Nil(t, s.data)
}

func TestDiff_binaryIsDetectedInTheFirst8KiB(t *testing.T) {
	late := append(bytes.Repeat([]byte("a"), binarySniffBytes), 0)
	s, err := readSide(bytes.NewReader(late), int64(len(late)), "644")
	require.NoError(t, err)
	assert.False(t, s.binary)

	s, err = readSide(bytes.NewReader([]byte("ab\x00c")), 4, "644")
	require.NoError(t, err)
	assert.True(t, s.binary)
	assert.Nil(t, s.data)
}

func TestDiff_modeAndSymlinkChanges(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("needs symlinks and the executable bit")
	}
	dir := t.TempDir()
	writeTree(t, dir, map[string]string{"run.sh": "#!/bin/sh\n", "a.txt": "a\n", "b.txt": "b\n"})
	require.NoError(t, os.Symlink("a.txt", filepath.Join(dir, "link")))
	archive := pack(t, dir)
	require.NoError(t, os.Chmod(filepath.Join(dir, "run.sh"), 0o700)) //nolint:gosec // G302: the test needs an executable file
	require.NoError(t, os.Remove(filepath.Join(dir, "link")))
	require.NoError(t, os.Symlink("b.txt", filepath.Join(dir, "link")))

	got := byPath(diffAgainst(t, archive, dir))
	require.Len(t, got, 2)
	assert.Equal(t, "644", got["run.sh"].OldMode)
	assert.Equal(t, "755", got["run.sh"].NewMode)
	assert.Empty(t, got["run.sh"].Unified)
	assert.Contains(t, got["link"].Unified, "-a.txt\n+b.txt\n")
}

func TestDiff_rejectsSomethingThatIsNotAnArchive(t *testing.T) {
	l, err := Scan(t.TempDir())
	require.NoError(t, err)
	_, err = l.Diff(t.Context(), strings.NewReader("not gzip"), true)
	require.ErrorContains(t, err, "reading the live source")
}

func TestDiff_countsWithoutBuildingUnifiedDiffs(t *testing.T) {
	dir := t.TempDir()
	writeTree(t, dir, map[string]string{"a.txt": "1\n2\n3\n4\n5\n6\n7\n8\n9\n", "b.txt": "x", "c.txt": "gone\nnow\n"})
	archive := pack(t, dir)
	require.NoError(t, os.Remove(filepath.Join(dir, "c.txt")))
	writeTree(t, dir, map[string]string{"a.txt": "1\ntwo\n3\n4\n5\n6\n7\n8\nnine\nten", "b.txt": "y\nz", "d.txt": "new\n"})
	full := diffAgainst(t, archive, dir)

	l, err := Scan(dir)
	require.NoError(t, err)
	fh, err := os.Open(archive.Path)
	require.NoError(t, err)
	defer fh.Close()
	counts, err := l.Diff(t.Context(), fh, false)
	require.NoError(t, err)
	require.Len(t, counts, len(full))
	for i := range full {
		assert.Empty(t, counts[i].Unified)
		assert.NotEmpty(t, full[i].Unified)
		full[i].Unified = ""
	}
	assert.Equal(t, full, counts)
}
