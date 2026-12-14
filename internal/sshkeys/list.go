package sshkeys

import (
	"context"
	"fmt"
	"strings"

	"github.com/cloverworks-hq/rumpty-cli/internal/app"
	"github.com/cloverworks-hq/rumpty-cli/internal/term"
)

func List(ctx context.Context, rt *app.Runtime, format term.OutputFormat) error {
	workspace := strings.TrimSpace(rt.Config.Workspace)
	spin := term.StartLoading(rt.ErrOut(), "Loading SSH keys")
	keys, err := rt.API().ListSSHKeys(ctx, workspace)
	spin.Stop()
	if err != nil {
		return err
	}

	w := rt.Streams.Out
	if format == term.OutputJSON {
		return term.WriteJSON(w, keys)
	}
	if len(keys) == 0 {
		_, err := fmt.Fprintln(w, "No SSH keys on your account yet. Run rumpty ssh-key add to add one.")
		return err
	}

	table := term.NewTable(w, "NAME", "UID", "FINGERPRINT", "TYPE")
	for _, key := range keys {
		table.Row(term.Bold(w, key.Name), key.UID, key.Fingerprint, orDash(key.Type))
	}
	return table.Render()
}

func orDash(s string) string {
	if strings.TrimSpace(s) == "" {
		return "—"
	}
	return s
}
