package whoami

import (
	"context"
	"fmt"
	"strings"

	"github.com/cloverworks-hq/rumpty-cli/internal/app"
	"github.com/cloverworks-hq/rumpty-cli/internal/term"
)

type Info struct {
	Username  string `json:"username"`
	APIURL    string `json:"api_url"`
	Workspace string `json:"workspace"`
}

func Show(ctx context.Context, rt *app.Runtime, format term.OutputFormat) error {
	spin := term.StartLoading(rt.Streams.ErrOut, "Checking session")
	me, err := rt.API().Me(ctx)
	spin.Stop()
	if err != nil {
		return err
	}

	info := Info{
		Username:  strings.TrimSpace(me.Username),
		APIURL:    strings.TrimSpace(rt.Config.APIURL),
		Workspace: strings.TrimSpace(rt.Config.Workspace),
	}

	w := rt.Streams.Out
	if format == term.OutputJSON {
		return term.WriteJSON(w, info)
	}

	ws := info.Workspace
	if ws == "" {
		ws = term.Muted(w, "(none)")
	}
	fmt.Fprintf(w, "%s %s\n", term.Bold(w, "Username: "), info.Username)
	fmt.Fprintf(w, "%s %s\n", term.Bold(w, "API URL:  "), info.APIURL)
	fmt.Fprintf(w, "%s %s\n", term.Bold(w, "Workspace:"), ws)
	return nil
}
