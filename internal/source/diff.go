package source

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"

	udiff "github.com/aymanbagabas/go-udiff"
)

const (
	ChangeAdded    = "added"
	ChangeDeleted  = "deleted"
	ChangeModified = "modified"

	binarySniffBytes = 8 << 10
	devNull          = "/dev/null"
)

var maxDiffBytes = int64(1 << 20)

type Change struct {
	Path     string `json:"path"`
	Status   string `json:"status"`
	OldSize  int64  `json:"old_size_bytes"`
	NewSize  int64  `json:"new_size_bytes"`
	OldMode  string `json:"old_mode,omitempty"`
	NewMode  string `json:"new_mode,omitempty"`
	Binary   bool   `json:"binary,omitempty"`
	TooLarge bool   `json:"too_large,omitempty"`
	Added    int    `json:"added_lines"`
	Deleted  int    `json:"deleted_lines"`
	Unified  string `json:"-"`
}

type side struct {
	size   int64
	mode   string
	sum    [sha256.Size]byte
	data   []byte
	binary bool
	large  bool
}

func (s *side) same(o *side) bool {
	return s.size == o.size && s.sum == o.sum
}

func (s *side) text() bool {
	return !s.binary && !s.large
}

func (l *Listing) Diff(ctx context.Context, archive io.Reader, unified bool) ([]Change, error) {
	local := make(map[string]*File, len(l.Files))
	for i := range l.Files {
		local[l.Files[i].Path] = &l.Files[i]
	}
	gz, err := gzip.NewReader(archive)
	if err != nil {
		return nil, fmt.Errorf("reading the live source: %w", err)
	}
	tr := tar.NewReader(gz)
	var changes []Change
	seen := map[string]bool{}
	for {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		hdr, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("reading the live source: %w", err)
		}
		if hdr.Typeflag != tar.TypeReg && hdr.Typeflag != tar.TypeSymlink || seen[hdr.Name] {
			continue
		}
		seen[hdr.Name] = true
		old, err := archiveSide(hdr, tr)
		if err != nil {
			return nil, fmt.Errorf("reading the live source: %w", err)
		}
		f := local[hdr.Name]
		if f == nil {
			changes = append(changes, newChange(hdr.Name, ChangeDeleted, old, nil, unified))
			continue
		}
		cur, err := l.localSide(f)
		if err != nil {
			return nil, err
		}
		if !old.same(cur) || old.mode != cur.mode {
			changes = append(changes, newChange(hdr.Name, ChangeModified, old, cur, unified))
		}
	}
	for i := range l.Files {
		f := &l.Files[i]
		if seen[f.Path] {
			continue
		}
		cur, err := l.localSide(f)
		if err != nil {
			return nil, err
		}
		changes = append(changes, newChange(f.Path, ChangeAdded, nil, cur, unified))
	}
	sort.Slice(changes, func(i, j int) bool { return changes[i].Path < changes[j].Path })
	return changes, nil
}

func archiveSide(hdr *tar.Header, r io.Reader) (*side, error) {
	if hdr.Typeflag == tar.TypeSymlink {
		return linkSide(hdr.Linkname), nil
	}
	mode := "644"
	if hdr.Mode&0o111 != 0 {
		mode = "755"
	}
	return readSide(r, hdr.Size, mode)
}

func (l *Listing) localSide(f *File) (*side, error) {
	if f.Link != "" {
		return linkSide(f.Link), nil
	}
	mode := "644"
	if f.executable {
		mode = "755"
	}
	file := filepath.Join(l.root, filepath.FromSlash(f.Path))
	info, err := os.Lstat(file)
	if err != nil || !info.Mode().IsRegular() {
		return nil, fmt.Errorf("%s changed while it was being compared; try again", f.Path)
	}
	fh, err := os.Open(file)
	if err != nil {
		return nil, err
	}
	defer fh.Close()
	s, err := readSide(fh, info.Size(), mode)
	if err != nil {
		return nil, fmt.Errorf("%s changed while it was being compared; try again", f.Path)
	}
	return s, nil
}

func linkSide(target string) *side {
	data := []byte(target + "\n")
	return &side{size: int64(len(data)), mode: "link", sum: sha256.Sum256(data), data: data}
}

func readSide(r io.Reader, size int64, mode string) (*side, error) {
	s := &side{size: size, mode: mode, large: size > maxDiffBytes}
	sum := sha256.New()
	head := make([]byte, min(size, binarySniffBytes))
	if _, err := io.ReadFull(r, head); err != nil {
		return nil, err
	}
	s.binary = bytes.IndexByte(head, 0) >= 0
	sum.Write(head)
	var keep bytes.Buffer
	rest := io.Writer(sum)
	if s.text() {
		keep.Write(head)
		rest = io.MultiWriter(sum, &keep)
	}
	if _, err := io.CopyN(rest, r, size-int64(len(head))); err != nil {
		return nil, err
	}
	copy(s.sum[:], sum.Sum(nil))
	if s.text() {
		s.data = keep.Bytes()
	}
	return s, nil
}

func newChange(name, status string, old, cur *side, unified bool) Change {
	c := Change{Path: name, Status: status}
	oldText, newText, oldName, newName := "", "", devNull, devNull
	if old != nil {
		c.OldSize, c.OldMode, oldText, oldName = old.size, old.mode, string(old.data), "a/"+name
		c.Binary, c.TooLarge = old.binary, old.large
	}
	if cur != nil {
		c.NewSize, c.NewMode, newText, newName = cur.size, cur.mode, string(cur.data), "b/"+name
		c.Binary, c.TooLarge = c.Binary || cur.binary, c.TooLarge || cur.large
	}
	if c.OldMode == c.NewMode || old == nil || cur == nil {
		c.OldMode, c.NewMode = "", ""
	}
	if c.Binary || c.TooLarge || oldText == newText {
		return c
	}
	edits := udiff.Lines(oldText, newText)
	for _, e := range edits {
		c.Deleted += lineCount(oldText[e.Start:e.End])
		c.Added += lineCount(e.New)
	}
	if !unified {
		return c
	}
	if u, err := udiff.ToUnifiedDiff(oldName, newName, oldText, edits, udiff.DefaultContextLines); err == nil {
		c.Unified = u.String()
	}
	return c
}

func lineCount(s string) int {
	n := strings.Count(s, "\n")
	if s != "" && !strings.HasSuffix(s, "\n") {
		n++
	}
	return n
}
