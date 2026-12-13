package source

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"

	"github.com/cloverworks-hq/rumpty-cli/internal/term"
)

var archiveModTime = time.Date(2000, 1, 1, 0, 0, 0, 0, time.UTC)

var errArchiveTooLarge = errors.New("archive too large")

type Archive struct {
	Path   string
	SHA256 string
	Size   int64
}

func (a *Archive) Remove() {
	if a != nil && a.Path != "" {
		_ = os.Remove(a.Path)
	}
}

func Pack(ctx context.Context, l *Listing) (*Archive, error) {
	tmp, err := os.CreateTemp("", "rumpty-source-*.tar.gz")
	if err != nil {
		return nil, err
	}
	archive := &Archive{Path: tmp.Name()}
	sum := sha256.New()
	out := &limitedWriter{w: io.MultiWriter(tmp, sum), limit: maxArchiveBytes}
	err = l.write(ctx, out)
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if errors.Is(err, errArchiveTooLarge) {
		archive.Remove()
		return nil, &TooLargeError{Limit: maxArchiveBytes, Largest: l.largestFolders(folderBytes, term.Bytes)}
	}
	if err != nil {
		archive.Remove()
		return nil, err
	}
	archive.SHA256 = hex.EncodeToString(sum.Sum(nil))
	archive.Size = out.n
	return archive, nil
}

func (l *Listing) write(ctx context.Context, out io.Writer) error {
	gz, err := gzip.NewWriterLevel(out, gzip.DefaultCompression)
	if err != nil {
		return err
	}
	tw := tar.NewWriter(gz)
	for i := range l.Files {
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := l.writeEntry(tw, &l.Files[i]); err != nil {
			return err
		}
	}
	if err := tw.Close(); err != nil {
		return err
	}
	return gz.Close()
}

func (l *Listing) writeEntry(tw *tar.Writer, f *File) error {
	hdr := &tar.Header{Name: f.Path, ModTime: archiveModTime, Mode: 0o644, Typeflag: tar.TypeReg, Size: f.Size}
	if f.Link != "" {
		hdr.Typeflag, hdr.Linkname, hdr.Mode, hdr.Size = tar.TypeSymlink, f.Link, 0o777, 0
		return tw.WriteHeader(hdr)
	}
	if f.executable {
		hdr.Mode = 0o755
	}
	if err := tw.WriteHeader(hdr); err != nil {
		return err
	}
	fh, err := os.Open(filepath.Join(l.root, filepath.FromSlash(f.Path)))
	if err != nil {
		return err
	}
	defer fh.Close()
	info, err := fh.Stat()
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() || info.Size() != f.Size {
		return changedError(f.Path)
	}
	if _, err := io.CopyN(tw, fh, f.Size); err != nil {
		if errors.Is(err, io.EOF) {
			return changedError(f.Path)
		}
		return err
	}
	return nil
}

func changedError(path string) error {
	return fmt.Errorf("%s changed while it was being packed; try again", path)
}

type limitedWriter struct {
	w     io.Writer
	limit int64
	n     int64
}

func (w *limitedWriter) Write(p []byte) (int, error) {
	if w.n+int64(len(p)) > w.limit {
		return 0, errArchiveTooLarge
	}
	n, err := w.w.Write(p)
	w.n += int64(n)
	return n, err
}
