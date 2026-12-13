package credentials

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

const workspaceFileName = "workspace.json"

type DefaultWorkspace struct {
	APIURL    string `json:"api_url"`
	Username  string `json:"username,omitempty"`
	Workspace string `json:"workspace"`
}

func workspacePath() (string, error) {
	dir, err := Dir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, workspaceFileName), nil
}

func LoadWorkspace() DefaultWorkspace {
	path, err := workspacePath()
	if err != nil {
		return DefaultWorkspace{}
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return DefaultWorkspace{}
	}
	var d DefaultWorkspace
	if err := json.Unmarshal(data, &d); err != nil {
		return DefaultWorkspace{}
	}
	d.Workspace = strings.TrimSpace(d.Workspace)
	return d
}

func SaveWorkspace(d DefaultWorkspace) error {
	path, err := workspacePath()
	if err != nil {
		return err
	}
	data, err := json.MarshalIndent(d, "", "  ")
	if err != nil {
		return err
	}
	if err := WriteSecretFile(path, append(data, '\n')); err != nil {
		return fmt.Errorf("write default workspace: %w", err)
	}
	return nil
}

func ClearWorkspace() error {
	path, err := workspacePath()
	if err != nil {
		return err
	}
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("remove default workspace: %w", err)
	}
	return nil
}
