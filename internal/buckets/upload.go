package buckets

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/cloverworks-hq/rumpty-cli/internal/api"
	"github.com/cloverworks-hq/rumpty-cli/internal/app"
	"github.com/cloverworks-hq/rumpty-cli/internal/term"
)

// Upload sends one local file to a bucket.
func Upload(ctx context.Context, rt *app.Runtime, localPath, dest string) error {
	w := rt.ErrOut()
	workspace := strings.TrimSpace(rt.Config.Workspace)

	bucketRef, key, err := splitUploadDest(dest)
	if err != nil {
		return err
	}
	bucket, err := resolveBucket(ctx, rt, bucketRef, workspace)
	if err != nil {
		return err
	}

	info, err := os.Stat(localPath)
	if err != nil {
		return err
	}
	if info.IsDir() {
		return fmt.Errorf("%s is a directory; rumpty bucket cp uploads one file at a time", localPath)
	}
	file, err := os.Open(localPath)
	if err != nil {
		return err
	}
	defer file.Close()

	filename, prefix := splitUploadKey(key, filepath.Base(localPath))
	if path.Ext(filename) == "" {
		filename += path.Ext(filepath.Base(localPath))
	}
	ext := strings.ToLower(path.Ext(filename))
	contentType := "text/plain"
	if ext != "" {
		contentType = uploadTypes[ext]
	}
	if contentType == "" {
		return fmt.Errorf("buckets don't accept %s files; supported: pdf, docx, images (png, jpg, gif, svg, webp), video (mp4, mov, webm, mkv, avi, m3u8, ts), csv, html, markdown and text", ext)
	}

	spin := term.StartLoading(w, "Reserving the upload")
	reserved, err := rt.API().CreateAssetUpload(ctx, workspace, bucket.UID, &api.CreateAssetUploadRequest{
		Filename:    filename,
		ContentType: contentType,
		SizeBytes:   info.Size(),
		KeyPrefix:   prefix,
	})
	spin.Stop()
	if err != nil {
		return err
	}

	spin = term.StartLoading(w, "Uploading "+filepath.Base(localPath))
	req, err := http.NewRequestWithContext(ctx, http.MethodPut, reserved.UploadURL, file)
	if err != nil {
		return err
	}
	for k, v := range reserved.Headers {
		req.Header.Set(k, v)
	}
	resp, err := http.DefaultClient.Do(req) //nolint:gosec // G704: the upload URL is a presigned URL issued by the Rumpty API
	if err != nil {
		spin.Stop()
		return err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		spin.Stop()
		return fmt.Errorf("upload failed: %s", strings.TrimSpace(string(body)))
	}
	spin.Stop()

	spin = term.StartLoading(w, "Completing the upload")
	object, err := rt.API().CompleteAssetUpload(ctx, workspace, reserved.ObjectID)
	spin.Stop()
	if err != nil {
		return err
	}

	out := rt.Streams.Out
	fmt.Fprintln(out, term.Success(out, fmt.Sprintf("Uploaded %s (%s) to %s", localPath, term.Bytes(object.SizeBytes), relativeKeys([]api.AssetObject{object}, bucket.KeyPrefix)[0].Key)))
	return nil
}

// splitUploadDest splits "<bucket>/<key>" like splitObjectRef, but also
// accepts "<bucket>/" or "<bucket>" to upload to the top of the bucket.
func splitUploadDest(dest string) (string, string, error) {
	bucket, key, _ := strings.Cut(strings.TrimSpace(dest), "/")
	if strings.TrimSpace(bucket) == "" {
		return "", "", fmt.Errorf("destination must look like <bucket>/<key> or <bucket>/, got %q", dest)
	}
	return bucket, key, nil
}

// splitUploadKey turns the requested "<bucket>/<key>" into the API's
// filename and key_prefix: the last path segment stays the filename when it
// looks like one, everything before it becomes the prefix.
func splitUploadKey(key, fallback string) (string, string) {
	key = strings.TrimPrefix(strings.TrimSpace(key), "/")
	if key == "" {
		return fallback, ""
	}
	if strings.HasSuffix(key, "/") {
		return fallback, strings.TrimSuffix(key, "/")
	}
	dir := path.Dir(key)
	base := path.Base(key)
	if dir == "." || dir == "/" {
		return base, ""
	}
	return base, dir
}

// uploadTypes maps the file extensions buckets accept to the content type
// the API expects for them.
var uploadTypes = map[string]string{
	".pdf":  "application/pdf",
	".docx": "application/vnd.openxmlformats-officedocument.wordprocessingml.document",
	".gif":  "image/gif",
	".jpg":  "image/jpeg",
	".jpeg": "image/jpeg",
	".png":  "image/png",
	".svg":  "image/svg+xml",
	".webp": "image/webp",
	".csv":  "text/csv",
	".html": "text/html",
	".htm":  "text/html",
	".md":   "text/markdown",
	".txt":  "text/plain",
	".m3u8": "application/vnd.apple.mpegurl",
	".ts":   "video/mp2t",
	".mp4":  "video/mp4",
	".mov":  "video/quicktime",
	".qt":   "video/quicktime",
	".webm": "video/webm",
	".mkv":  "video/x-matroska",
	".avi":  "video/x-msvideo",
}
