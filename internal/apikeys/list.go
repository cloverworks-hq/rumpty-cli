package apikeys

import (
	"context"
	"fmt"
	"strings"

	"github.com/cloverworks-hq/rumpty-cli/internal/api"
	"github.com/cloverworks-hq/rumpty-cli/internal/app"
	"github.com/cloverworks-hq/rumpty-cli/internal/term"
)

// List prints the API keys.
func List(ctx context.Context, rt *app.Runtime, format term.OutputFormat) error {
	spin := term.StartLoading(rt.Streams.ErrOut, "Loading API keys")
	keys, err := rt.API().ListAPIKeys(ctx)
	spin.Stop()
	if err != nil {
		return err
	}
	w := rt.Streams.Out
	if format == term.OutputJSON {
		return term.WriteJSON(w, keys)
	}
	if len(keys) == 0 {
		fmt.Fprintln(w, "No API keys.")
		fmt.Fprintln(w, term.Muted(w, `Create one with: rumpty api-key create "<name>"`))
		return nil
	}

	table := term.NewTable(w, "NAME", "PREFIX", "EXPIRES", "LAST USED", "CREATED")
	for i := range keys {
		table.Row(
			term.Bold(w, keys[i].Name),
			keys[i].Prefix,
			formatExpiry(&keys[i]),
			nonEmptyOr(keys[i].LastUsedAt, "never"),
			nonEmptyOr(keys[i].CreatedAt, "—"),
		)
	}
	if err := table.Render(); err != nil {
		return err
	}

	term.Summary(w, plural(len(keys), "API key", "API keys"))
	return nil
}

func plural(n int, one, many string) string {
	if n == 1 {
		return fmt.Sprintf("%d %s", n, one)
	}
	return fmt.Sprintf("%d %s", n, many)
}
func formatExpiry(k *api.APIKey) string {
	if k.NeverExpires {
		return "never"
	}
	return nonEmptyOr(k.ExpiresAt, "—")
}

func nonEmptyOr(s, fallback string) string {
	if s = strings.TrimSpace(s); s != "" {
		return s
	}
	return fallback
}
