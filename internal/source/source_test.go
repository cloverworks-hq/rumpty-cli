package source

import (
	"archive/tar"
	"compress/gzip"
	"crypto/rand"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func writeTree(t *testing.T, root string, files map[string]string) {
	t.Helper()
	for name, body := range files {
		p := filepath.Join(root, filepath.FromSlash(name))
		require.NoError(t, os.MkdirAll(filepath.Dir(p), 0o750))
		require.NoError(t, os.WriteFile(p, []byte(body), 0o600))
	}
}

func paths(l *Listing) []string {
	out := make([]string, len(l.Files))
	for i := range l.Files {
		out[i] = l.Files[i].Path
	}
	return out
}

func pack(t *testing.T, dir string) *Archive {
	t.Helper()
	l, err := Scan(dir)
	require.NoError(t, err)
	a, err := Pack(t.Context(), l)
	require.NoError(t, err)
	t.Cleanup(a.Remove)
	return a
}

type entry struct {
	name, link string
	mode       int64
	mtime      time.Time
	uid, gid   int
	body       string
}

func readArchive(t *testing.T, file string) []entry {
	t.Helper()
	fh, err := os.Open(file)
	require.NoError(t, err)
	defer fh.Close()
	gz, err := gzip.NewReader(fh)
	require.NoError(t, err)
	assert.True(t, gz.ModTime.IsZero() || gz.ModTime.Unix() == 0)
	tr := tar.NewReader(gz)
	var out []entry
	for {
		hdr, err := tr.Next()
		if errors.Is(err, io.EOF) {
			return out
		}
		require.NoError(t, err)
		body, err := io.ReadAll(tr)
		require.NoError(t, err)
		out = append(out, entry{name: hdr.Name, link: hdr.Linkname, mode: hdr.Mode, mtime: hdr.ModTime, uid: hdr.Uid, gid: hdr.Gid, body: string(body)})
	}
}

func TestPack_sameFilesGiveTheSameSHA(t *testing.T) {
	files := map[string]string{"b.txt": "bee", "a/z.js": "zed", "a/b/c.go": "package c", "a-b.txt": "dash"}
	one, two := t.TempDir(), t.TempDir()
	writeTree(t, one, files)
	writeTree(t, two, files)
	old := time.Date(2011, 3, 4, 5, 6, 7, 0, time.UTC)
	require.NoError(t, os.Chtimes(filepath.Join(two, "b.txt"), old, old))
	require.NoError(t, os.Chmod(filepath.Join(two, "a", "z.js"), 0o400))

	first, second := pack(t, one), pack(t, two)
	assert.Equal(t, first.SHA256, second.SHA256)
	assert.Equal(t, first.Size, second.Size)
	assert.Len(t, first.SHA256, 64)

	entries := readArchive(t, first.Path)
	names := make([]string, len(entries))
	for i, e := range entries {
		names[i] = e.name
		assert.Equal(t, archiveModTime, e.mtime.UTC())
		assert.Equal(t, int64(0o644), e.mode)
		assert.Zero(t, e.uid)
		assert.Zero(t, e.gid)
	}
	assert.Equal(t, []string{"a-b.txt", "a/b/c.go", "a/z.js", "b.txt"}, names)

	require.NoError(t, os.WriteFile(filepath.Join(two, "b.txt"), []byte("changed"), 0o600))
	assert.NotEqual(t, first.SHA256, pack(t, two).SHA256)
}

func TestPack_executableBitIsKept(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("no executable bit on Windows")
	}
	dir := t.TempDir()
	writeTree(t, dir, map[string]string{"run.sh": "#!/bin/sh"})
	require.NoError(t, os.Chmod(filepath.Join(dir, "run.sh"), 0o700)) //nolint:gosec // G302: the test needs an executable file
	entries := readArchive(t, pack(t, dir).Path)
	require.Len(t, entries, 1)
	assert.Equal(t, int64(0o755), entries[0].mode)
	assert.Equal(t, "#!/bin/sh", entries[0].body)
}

func TestScan_gitignoreRules(t *testing.T) {
	dir := t.TempDir()
	writeTree(t, dir, map[string]string{
		".gitignore":            "# build output\n/dist\n*.log\n!keep.log\nbuild/\ndocs/**/draft.md\n\\#hash\n",
		"dist/app.js":           "",
		"src/dist/kept.js":      "",
		"debug.log":             "",
		"src/deep/trace.log":    "",
		"keep.log":              "",
		"build/out.o":           "",
		"src/build":             "a file named build is kept",
		"docs/a/b/draft.md":     "",
		"docs/draft.md":         "",
		"#hash":                 "",
		"src/.gitignore":        "secret.txt\n",
		"src/secret.txt":        "",
		"secret.txt":            "",
		".git/config":           "",
		"node_modules/x/i.js":   "",
		"src/node_modules/y.js": "",
		".rumpty/project.json":  "",
		"main.go":               "",
	})
	l, err := Scan(dir)
	require.NoError(t, err)
	assert.Equal(t, ".gitignore", l.IgnoreFile)
	assert.Equal(t, []string{".gitignore", "keep.log", "main.go", "secret.txt", "src/.gitignore", "src/build", "src/dist/kept.js"}, paths(l))
}

func TestScan_rumptyignoreReplacesGitignore(t *testing.T) {
	dir := t.TempDir()
	writeTree(t, dir, map[string]string{
		".rumptyignore":  "assets/\n",
		".gitignore":     "*.log\n",
		"sub/.gitignore": "*.txt\n",
		"app.log":        "",
		"sub/a.txt":      "",
		"assets/big.png": "",
	})
	l, err := Scan(dir)
	require.NoError(t, err)
	assert.Equal(t, ".rumptyignore", l.IgnoreFile)
	assert.Equal(t, []string{".gitignore", ".rumptyignore", "app.log", "sub/.gitignore", "sub/a.txt"}, paths(l))
}

func TestScan_cannotReincludeInsideAnIgnoredFolder(t *testing.T) {
	dir := t.TempDir()
	writeTree(t, dir, map[string]string{".gitignore": "logs/\n!logs/keep.txt\n", "logs/keep.txt": ""})
	l, err := Scan(dir)
	require.NoError(t, err)
	assert.Equal(t, []string{".gitignore"}, paths(l))
}

func TestSecrets(t *testing.T) {
	dir := t.TempDir()
	writeTree(t, dir, map[string]string{
		".env":                  "A=1",
		".env.production":       "A=1",
		".env.example":          "A=",
		".env.sample":           "A=",
		"certs/server.pem":      "",
		"certs/server.key":      "",
		"id_rsa":                "",
		"keys/id_ed25519.pub":   "",
		"home/.aws/credentials": "",
		".npmrc":                "//registry.npmjs.org/:_authToken=abc",
		"web/.npmrc":            "registry=https://registry.npmjs.org/",
		"main.go":               "",
	})
	l, err := Scan(dir)
	require.NoError(t, err)
	err = l.CheckSecrets()
	var secrets *SecretsError
	require.ErrorAs(t, err, &secrets)
	assert.Equal(t, []string{".env", ".env.production", ".npmrc", "certs/server.key", "certs/server.pem", "home/.aws/credentials", "id_rsa", "keys/id_ed25519.pub"}, secrets.Files)
	assert.Contains(t, err.Error(), "  .env\n")
	assert.Contains(t, err.Error(), "--include-secrets")
	assert.Contains(t, err.Error(), "a .rumptyignore or .gitignore file")

	clean := t.TempDir()
	writeTree(t, clean, map[string]string{".gitignore": ".env\n", ".env": "A=1", "main.go": ""})
	l, err = Scan(clean)
	require.NoError(t, err)
	assert.NoError(t, l.CheckSecrets())
}

func TestScan_tooManyFilesNamesTheLargestFolders(t *testing.T) {
	prev := maxFiles
	maxFiles = 5
	t.Cleanup(func() { maxFiles = prev })
	dir := t.TempDir()
	writeTree(t, dir, map[string]string{"a/1": "", "a/2": "", "b/1": "", "b/2": "", "b/3": "", "top": ""})
	_, err := Scan(dir)
	var tooMany *TooManyFilesError
	require.ErrorAs(t, err, &tooMany)
	assert.Contains(t, err.Error(), "more than 5 files")
	assert.Contains(t, err.Error(), "b/ (3 files), a/ (2 files)")
}

func TestPack_tooLargeNamesTheLargestFolders(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("TMPDIR", tmp)
	prev := maxArchiveBytes
	maxArchiveBytes = 1024
	t.Cleanup(func() { maxArchiveBytes = prev })
	dir := t.TempDir()
	noise := make([]byte, 64<<10)
	_, err := rand.Read(noise)
	require.NoError(t, err)
	writeTree(t, dir, map[string]string{"media/big.bin": string(noise), "src/a.js": "x"})
	l, err := Scan(dir)
	require.NoError(t, err)
	_, err = Pack(t.Context(), l)
	var tooLarge *TooLargeError
	require.ErrorAs(t, err, &tooLarge)
	assert.Contains(t, err.Error(), "larger than 1.0 KiB")
	assert.Contains(t, err.Error(), "media/ (64.0 KiB)")
	left, err := os.ReadDir(tmp)
	require.NoError(t, err)
	assert.Empty(t, left, "the partial archive is removed")
}

func TestScan_symlinks(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symbolic links need extra privileges on Windows")
	}
	outside := t.TempDir()
	writeTree(t, outside, map[string]string{"secret": "s"})
	dir := t.TempDir()
	writeTree(t, dir, map[string]string{"src/index.js": "x", "lib/util.js": "u"})
	require.NoError(t, os.Symlink("src/index.js", filepath.Join(dir, "main.js")))
	require.NoError(t, os.Symlink("../lib", filepath.Join(dir, "src", "lib")))
	require.NoError(t, os.Symlink(filepath.Join(dir, "lib", "util.js"), filepath.Join(dir, "abs.js")))
	require.NoError(t, os.Symlink(filepath.Join(outside, "secret"), filepath.Join(dir, "escape")))
	require.NoError(t, os.Symlink("../../etc/passwd", filepath.Join(dir, "src", "up")))
	require.NoError(t, os.Symlink("missing.txt", filepath.Join(dir, "dangling")))
	require.NoError(t, os.Mkdir(filepath.Join(dir, "a"), 0o750))
	require.NoError(t, os.Symlink(".", filepath.Join(dir, "a", "self")))
	require.NoError(t, os.Symlink("self/../..", filepath.Join(dir, "a", "up")))

	l, err := Scan(dir)
	require.NoError(t, err)
	links := map[string]string{}
	for _, f := range l.Files {
		if f.Link != "" {
			links[f.Path] = f.Link
		}
	}
	assert.Equal(t, map[string]string{"main.js": "src/index.js", "src/lib": "../lib", "abs.js": "lib/util.js", "a/self": "."}, links)
	assert.ElementsMatch(t, []string{
		"escape (symbolic link to outside the folder)",
		"src/up (symbolic link to something missing)",
		"dangling (symbolic link to something missing)",
		"a/up (symbolic link to outside the folder)",
	}, l.Skipped)

	a, err := Pack(t.Context(), l)
	require.NoError(t, err)
	t.Cleanup(a.Remove)
	for _, e := range readArchive(t, a.Path) {
		if e.name == "main.js" {
			assert.Equal(t, "src/index.js", e.link)
			assert.Empty(t, e.body)
		}
	}
}

func TestDetectPort(t *testing.T) {
	dir := t.TempDir()
	assert.Equal(t, 8080, DetectPort(dir))

	writeTree(t, dir, map[string]string{"package.json": `{"scripts":{"dev":"PORT=5173 vite","start":"PORT=3000 node server.js"}}`})
	assert.Equal(t, 3000, DetectPort(dir))

	writeTree(t, dir, map[string]string{"Dockerfile": "FROM node\n# EXPOSE 1\nexpose 4000/tcp\nEXPOSE 5000\n"})
	assert.Equal(t, 4000, DetectPort(dir))

	other := t.TempDir()
	writeTree(t, other, map[string]string{"package.json": `{"scripts":{"start":"node server.js","dev":"PORT=99999 vite"}}`})
	assert.Equal(t, 8080, DetectPort(other))
}

func TestScan_unreadableRumptyignoreIsAnError(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("file permissions work differently on Windows")
	}
	dir := t.TempDir()
	writeTree(t, dir, map[string]string{".rumptyignore": "dist/\n", ".gitignore": "*.log\n"})
	require.NoError(t, os.Chmod(filepath.Join(dir, ".rumptyignore"), 0o000))
	if _, err := os.ReadFile(filepath.Join(dir, ".rumptyignore")); err == nil {
		t.Skip("running with permission to read any file")
	}
	_, err := Scan(dir)
	require.ErrorIs(t, err, os.ErrPermission)
}

func TestGit(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is not installed")
	}
	dir := t.TempDir()
	assert.Nil(t, Git(t.Context(), dir))

	gitCmd := func(args ...string) {
		cmd := exec.CommandContext(t.Context(), "git", append([]string{"-C", dir, "-c", "user.email=t@example.com", "-c", "user.name=t", "-c", "commit.gpgsign=false"}, args...)...) //nolint:gosec // G204: fixed git arguments
		out, err := cmd.CombinedOutput()
		require.NoError(t, err, string(out))
	}
	gitCmd("init", "-q", "-b", "trunk")
	writeTree(t, dir, map[string]string{"a.txt": "a"})
	gitCmd("add", "a.txt")
	gitCmd("commit", "-q", "-m", "first")
	state := Git(t.Context(), dir)
	require.NotNil(t, state)
	assert.Equal(t, "trunk", state.Branch)
	assert.Len(t, state.Commit, 40)
	assert.False(t, state.Dirty)

	writeTree(t, dir, map[string]string{"a.txt": "changed"})
	assert.True(t, Git(t.Context(), dir).Dirty)
}

func TestScan_bracketNegation(t *testing.T) {
	dir := t.TempDir()
	writeTree(t, dir, map[string]string{".gitignore": "file[!a].txt\n", "filea.txt": "", "fileb.txt": ""})
	l, err := Scan(dir)
	require.NoError(t, err)
	assert.Equal(t, []string{".gitignore", "filea.txt"}, paths(l))
}

func TestPack_refusesAFileThatChanged(t *testing.T) {
	dir := t.TempDir()
	writeTree(t, dir, map[string]string{"a.txt": "short"})
	l, err := Scan(dir)
	require.NoError(t, err)
	writeTree(t, dir, map[string]string{"a.txt": "much longer now"})
	_, err = Pack(t.Context(), l)
	require.ErrorContains(t, err, "a.txt changed while it was being packed")
}
