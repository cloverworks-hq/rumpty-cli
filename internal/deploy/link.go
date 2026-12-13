package deploy

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

const (
	linkDir     = ".rumpty"
	linkFile    = "project.json"
	linkVersion = 1
)

var linkPath = filepath.Join(linkDir, linkFile)

type projectLink struct {
	Version    int    `json:"version"`
	Workspace  string `json:"workspace"`
	Deployment string `json:"deployment"`
}

func readLink(dir string) (*projectLink, error) {
	data, err := os.ReadFile(filepath.Join(dir, linkPath))
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var link projectLink
	if err := json.Unmarshal(data, &link); err != nil || link.Version != linkVersion ||
		strings.TrimSpace(link.Workspace) == "" || strings.TrimSpace(link.Deployment) == "" {
		return nil, fmt.Errorf("%s is not a valid link file; delete it to set this folder up again", linkPath)
	}
	return &link, nil
}

func writeLink(dir string, link projectLink) error {
	if err := os.MkdirAll(filepath.Join(dir, linkDir), 0o755); err != nil { //nolint:gosec // G301: the link file is meant to be readable, like the project itself
		return err
	}
	link.Version = linkVersion
	data, err := json.MarshalIndent(link, "", "  ")
	if err != nil {
		return err
	}
	return replaceFile(filepath.Join(dir, linkPath), append(data, '\n'))
}

func replaceFile(file string, data []byte) error {
	tmp, err := os.CreateTemp(filepath.Dir(file), "."+filepath.Base(file)+"-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Chmod(tmp.Name(), 0o644); err != nil { //nolint:gosec // G302: the link file and rumpty.toml hold no secrets
		return err
	}
	return os.Rename(tmp.Name(), file) //nolint:gosec // G703: file is in the folder the user named
}
