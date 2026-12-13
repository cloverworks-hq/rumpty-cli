package sshkeys

import (
	"context"
	"fmt"
	"regexp"
	"strings"

	"github.com/cloverworks-hq/rumpty-cli/internal/api"
	"github.com/cloverworks-hq/rumpty-cli/internal/app"
	"github.com/cloverworks-hq/rumpty-cli/internal/term"
)

var uuidPattern = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

func ResolveUIDs(ctx context.Context, rt *app.Runtime, refs []string) ([]string, error) {
	if allUUIDs(refs) {
		return dedupe(refs), nil
	}
	workspace := strings.TrimSpace(rt.Config.Workspace)
	spin := term.StartLoading(rt.ErrOut(), "Finding ssh keys")
	keys, err := rt.API().ListSSHKeys(ctx, workspace)
	spin.Stop()
	if err != nil {
		return nil, err
	}
	uids := make([]string, 0, len(refs))
	for _, ref := range refs {
		uid, err := resolveUID(keys, ref, workspace)
		if err != nil {
			return nil, err
		}
		uids = append(uids, uid)
	}
	return dedupe(uids), nil
}

func resolveUID(keys []api.SSHKey, ref, workspace string) (string, error) {
	for i := range keys {
		if strings.EqualFold(keys[i].UID, ref) {
			return keys[i].UID, nil
		}
	}
	if uuidPattern.MatchString(ref) {
		return ref, nil
	}
	var uids []string
	for i := range keys {
		if keys[i].Name == ref {
			uids = append(uids, keys[i].UID)
		}
	}
	switch len(uids) {
	case 1:
		return uids[0], nil
	case 0:
		if len(keys) == 0 {
			return "", fmt.Errorf("ssh key %q not found; workspace %s has no ssh keys, add one with: rumpty ssh-key add", ref, workspace)
		}
		names := make([]string, 0, len(keys))
		for i := range keys {
			if keys[i].Name != "" {
				names = append(names, keys[i].Name)
			}
		}
		return "", fmt.Errorf("ssh key %q not found; your keys: %s", ref, strings.Join(dedupe(names), ", "))
	default:
		return "", fmt.Errorf("ssh key name %q matches %d keys; use a UID: %s", ref, len(uids), strings.Join(uids, ", "))
	}
}

func allUUIDs(refs []string) bool {
	for _, ref := range refs {
		if !uuidPattern.MatchString(ref) {
			return false
		}
	}
	return true
}

func dedupe(values []string) []string {
	seen := make(map[string]bool, len(values))
	out := make([]string, 0, len(values))
	for _, v := range values {
		if !seen[v] {
			seen[v] = true
			out = append(out, v)
		}
	}
	return out
}
