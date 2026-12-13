package source

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"sort"
	"strings"

	"github.com/cloverworks-hq/rumpty-cli/internal/term"
)

const (
	largestFoldersShown = 3
	maxSecretScanBytes  = 1 << 20
	envFilePrefix       = ".env"
	awsCredentialsPath  = ".aws/credentials"
	npmrcFile           = ".npmrc"
	npmTokenKey         = "_authToken"
)

var (
	maxFiles        = 100_000
	maxArchiveBytes = int64(250 << 20)

	envFileExamples = map[string]bool{".env.example": true, ".env.sample": true}
	secretSuffixes  = []string{".pem", ".key"}
	sshKeyPrefixes  = []string{"id_rsa", "id_ed25519"}
)

type File struct {
	Path string `json:"path"`
	Size int64  `json:"size_bytes"`
	Link string `json:"link,omitempty"`

	executable bool
}

type Listing struct {
	IgnoreFile string   `json:"ignore_file,omitempty"`
	Files      []File   `json:"files"`
	TotalBytes int64    `json:"total_bytes"`
	Skipped    []string `json:"skipped,omitempty"`

	root    string
	folders map[string]*folderUsage
}

type folderUsage struct {
	files int
	bytes int64
}

func folderFiles(u *folderUsage) int64 { return int64(u.files) }
func folderBytes(u *folderUsage) int64 { return u.bytes }

func formatFiles(n int64) string { return term.Plural(int(n), "file", "files") }

type TooManyFilesError struct {
	Limit   int
	Largest string
}

func (e *TooManyFilesError) Error() string {
	msg := fmt.Sprintf("this folder has more than %s files to upload", term.Thousands(int64(e.Limit)))
	if e.Largest != "" {
		msg += "; the largest folders are " + e.Largest
	}
	return msg + ". Leave out build output and dependencies with a " + rumptyIgnoreFile + " file"
}

type TooLargeError struct {
	Limit   int64
	Largest string
}

func (e *TooLargeError) Error() string {
	msg := fmt.Sprintf("the packed folder is larger than %s", term.Bytes(e.Limit))
	if e.Largest != "" {
		msg += "; the largest folders are " + e.Largest
	}
	return msg + ". Leave out build output, dependencies and large assets with a " + rumptyIgnoreFile + " file"
}

type SecretsError struct {
	Files      []string
	IgnoreFile string
}

func (e *SecretsError) Error() string {
	where := "a " + rumptyIgnoreFile + " or " + gitIgnoreFile + " file"
	if e.IgnoreFile == rumptyIgnoreFile {
		where = rumptyIgnoreFile
	}
	return fmt.Sprintf("refusing to upload files that look like secrets:\n  %s\nAdd them to %s to leave them out, or pass --include-secrets to upload them anyway",
		strings.Join(e.Files, "\n  "), where)
}

type scanner struct {
	root      string
	realRoot  string
	gitignore bool
	listing   *Listing
}

func Scan(dir string) (*Listing, error) {
	root, err := filepath.Abs(dir)
	if err != nil {
		return nil, err
	}
	realRoot, err := filepath.EvalSymlinks(root)
	if err != nil {
		return nil, err
	}
	s := &scanner{root: root, realRoot: realRoot, listing: &Listing{root: root, folders: map[string]*folderUsage{}}}
	rules, err := s.rootRules()
	if err != nil {
		return nil, err
	}
	if err := s.walk("", rules); err != nil {
		return nil, err
	}
	sort.Slice(s.listing.Files, func(i, j int) bool { return s.listing.Files[i].Path < s.listing.Files[j].Path })
	return s.listing, nil
}

func (s *scanner) rootRules() ([]ignoreRule, error) {
	data, err := os.ReadFile(filepath.Join(s.root, rumptyIgnoreFile))
	if err == nil {
		s.listing.IgnoreFile = rumptyIgnoreFile
		return parseIgnore(data, ""), nil
	}
	if !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	s.gitignore = true
	if _, err := os.Stat(filepath.Join(s.root, gitIgnoreFile)); err == nil {
		s.listing.IgnoreFile = gitIgnoreFile
	}
	return nil, nil
}

func (s *scanner) walk(relDir string, rules []ignoreRule) error {
	absDir := filepath.Join(s.root, filepath.FromSlash(relDir))
	if s.gitignore {
		more, err := readIgnoreFile(filepath.Join(absDir, gitIgnoreFile), relDir)
		if err != nil {
			return err
		}
		if len(more) > 0 {
			rules = append(append([]ignoreRule(nil), rules...), more...)
		}
	}
	entries, err := os.ReadDir(absDir)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		if err := s.visit(absDir, relDir, entry, rules); err != nil {
			return err
		}
		if len(s.listing.Files) > maxFiles {
			return &TooManyFilesError{Limit: maxFiles, Largest: s.listing.largestFolders(folderFiles, formatFiles)}
		}
	}
	return nil
}

func (s *scanner) visit(absDir, relDir string, entry fs.DirEntry, rules []ignoreRule) error {
	name := entry.Name()
	rel := path.Join(relDir, name)
	info, err := entry.Info()
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if alwaysSkipped[name] || ignored(rules, rel, info.IsDir()) {
		return nil
	}
	switch {
	case info.IsDir():
		return s.walk(rel, rules)
	case info.Mode()&fs.ModeSymlink != 0:
		s.addSymlink(rel)
	case info.Mode().IsRegular():
		s.add(File{Path: rel, Size: info.Size(), executable: isExecutable(filepath.Join(absDir, name), info.Mode())})
	default:
		s.skip(rel, "not a regular file")
	}
	return nil
}

func isExecutable(file string, mode fs.FileMode) bool {
	return mode&0o111 != 0 || runtime.GOOS == "windows" && hasShebang(file)
}

func (s *scanner) skip(rel, reason string) {
	s.listing.Skipped = append(s.listing.Skipped, rel+" ("+reason+")")
}

func (s *scanner) add(f File) {
	s.listing.Files = append(s.listing.Files, f)
	s.listing.TotalBytes += f.Size
	top, _, nested := strings.Cut(f.Path, "/")
	if !nested {
		return
	}
	u := s.listing.folders[top]
	if u == nil {
		u = &folderUsage{}
		s.listing.folders[top] = u
	}
	u.files++
	u.bytes += f.Size
}

func (s *scanner) addSymlink(rel string) {
	const outside = "symbolic link to outside the folder"
	abs := filepath.Join(s.root, filepath.FromSlash(rel))
	target, err := os.Readlink(abs)
	if err != nil {
		s.skip(rel, "unreadable symbolic link")
		return
	}
	resolved, err := filepath.EvalSymlinks(abs)
	if err != nil {
		s.skip(rel, "symbolic link to something missing")
		return
	}
	if !inside(s.realRoot, resolved) {
		s.skip(rel, outside)
		return
	}
	link := filepath.ToSlash(target)
	if filepath.IsAbs(target) || !lexicallyInside(rel, link) {
		relTarget, err := filepath.Rel(filepath.Join(s.realRoot, filepath.FromSlash(path.Dir(rel))), resolved)
		if err != nil {
			s.skip(rel, outside)
			return
		}
		link = filepath.ToSlash(relTarget)
	}
	s.add(File{Path: rel, Link: link})
}

func inside(root, p string) bool {
	rel, err := filepath.Rel(root, p)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) && !filepath.IsAbs(rel)
}

func lexicallyInside(rel, link string) bool {
	resolved := path.Clean(path.Join(path.Dir(rel), link))
	return resolved != ".." && !strings.HasPrefix(resolved, "../") && !strings.HasPrefix(resolved, "/")
}

func (l *Listing) largestFolders(measure func(*folderUsage) int64, format func(int64) string) string {
	names := make([]string, 0, len(l.folders))
	for name := range l.folders {
		names = append(names, name)
	}
	sort.Slice(names, func(i, j int) bool {
		a, b := measure(l.folders[names[i]]), measure(l.folders[names[j]])
		if a != b {
			return a > b
		}
		return names[i] < names[j]
	})
	if len(names) > largestFoldersShown {
		names = names[:largestFoldersShown]
	}
	parts := make([]string, len(names))
	for i, name := range names {
		parts[i] = fmt.Sprintf("%s/ (%s)", name, format(measure(l.folders[name])))
	}
	return strings.Join(parts, ", ")
}

func (l *Listing) CheckSecrets() error {
	var found []string
	for i := range l.Files {
		if l.looksSecret(&l.Files[i]) {
			found = append(found, l.Files[i].Path)
		}
	}
	if len(found) == 0 {
		return nil
	}
	return &SecretsError{Files: found, IgnoreFile: l.IgnoreFile}
}

func (l *Listing) looksSecret(f *File) bool {
	base := path.Base(f.Path)
	switch {
	case strings.HasPrefix(base, envFilePrefix):
		return !envFileExamples[base]
	case hasAnySuffix(base, secretSuffixes), hasAnyPrefix(base, sshKeyPrefixes):
		return true
	case f.Path == awsCredentialsPath, strings.HasSuffix(f.Path, "/"+awsCredentialsPath):
		return true
	case base == npmrcFile && f.Link == "":
		return fileContains(filepath.Join(l.root, filepath.FromSlash(f.Path)), npmTokenKey)
	}
	return false
}

func hasAnySuffix(s string, suffixes []string) bool {
	for _, suffix := range suffixes {
		if strings.HasSuffix(s, suffix) {
			return true
		}
	}
	return false
}

func hasAnyPrefix(s string, prefixes []string) bool {
	for _, prefix := range prefixes {
		if strings.HasPrefix(s, prefix) {
			return true
		}
	}
	return false
}

func hasShebang(file string) bool {
	fh, err := os.Open(file)
	if err != nil {
		return false
	}
	defer fh.Close()
	head := make([]byte, 2)
	n, _ := io.ReadFull(fh, head)
	return n == 2 && string(head) == "#!"
}

func fileContains(file, needle string) bool {
	fh, err := os.Open(file)
	if err != nil {
		return false
	}
	defer fh.Close()
	data, err := io.ReadAll(io.LimitReader(fh, maxSecretScanBytes))
	return err == nil && strings.Contains(string(data), needle)
}
