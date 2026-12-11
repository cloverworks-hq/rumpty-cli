package deploy

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"regexp"
	"sort"
	"strings"

	"github.com/cloverworks-hq/rumpty-cli/internal/api"
	"github.com/cloverworks-hq/rumpty-cli/internal/app"
	"github.com/cloverworks-hq/rumpty-cli/internal/term"
)

var envKeyPattern = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

// EnvVar is one variable as printed: Value is only set with --reveal.
type EnvVar struct {
	Key         string `json:"key"`
	Value       string `json:"value,omitempty"`
	MaskedValue string `json:"masked_value,omitempty"`
	IsSecret    bool   `json:"is_secret"`
	UpdatedAt   string `json:"updated_at,omitempty"`
}

// EnvLs lists a deployment's environment variables, values hidden unless
// reveal is set.
func EnvLs(ctx context.Context, rt *app.Runtime, ref string, reveal bool, format term.OutputFormat) error {
	w := rt.ErrOut()
	spin := term.StartLoading(w, "Loading variables for "+strings.TrimSpace(ref))
	defer spin.Stop()
	deployment, err := Find(ctx, rt, ref)
	if err != nil {
		return err
	}
	workspace := strings.TrimSpace(rt.Config.Workspace)
	vars, err := rt.API().ListDeploymentEnvVars(ctx, workspace, deployment.UID)
	if err != nil {
		return err
	}
	sort.Slice(vars, func(i, j int) bool { return vars[i].Key < vars[j].Key })
	rows := make([]EnvVar, len(vars))
	for i := range vars {
		rows[i] = EnvVar{Key: vars[i].Key, MaskedValue: vars[i].MaskedValue, IsSecret: vars[i].IsSecret, UpdatedAt: vars[i].UpdatedAt}
		if reveal {
			revealed, err := rt.API().RevealDeploymentEnvVar(ctx, workspace, deployment.UID, vars[i].UID)
			if err != nil {
				return fmt.Errorf("reveal %s: %w", vars[i].Key, err)
			}
			rows[i].Value, rows[i].MaskedValue = revealed.Value, ""
		}
	}
	spin.Stop()

	out := rt.Streams.Out
	if format == term.OutputJSON {
		return term.WriteJSON(out, rows)
	}
	if len(rows) == 0 {
		fmt.Fprintf(out, "%s has no environment variables.\n", deployment.Slug)
		return nil
	}
	table := term.NewTable(out, "KEY", "VALUE", "SECRET")
	for i := range rows {
		value := rows[i].MaskedValue
		if reveal {
			value = rows[i].Value
		}
		secret := ""
		if rows[i].IsSecret {
			secret = "yes"
		}
		table.Row(term.Bold(out, rows[i].Key), value, secret)
	}
	if err := table.Render(); err != nil {
		return err
	}
	if !reveal {
		fmt.Fprintln(w, term.Muted(w, "Values are hidden; add --reveal to show them."))
	}
	return nil
}

// ParseEnvPairs reads KEY=VALUE arguments, then KEY=VALUE lines from in (when
// not nil) in .env style: blank lines and # comments are skipped, "export"
// is allowed, spaces around = are trimmed, an unquoted value ends at " #",
// and one pair of quotes around a value is removed ("\n" in double quotes is a
// newline). A later value for a key replaces an earlier one. Keys with an
// empty value in stdin are returned in skipped; errors never include values.
func ParseEnvPairs(args []string, in io.Reader) (pairs []api.SetDeploymentEnvVarRequest, skipped []string, err error) {
	index := map[string]int{}
	add := func(key, value string) {
		if i, seen := index[key]; seen {
			pairs[i].Value = value
			return
		}
		index[key] = len(pairs)
		pairs = append(pairs, api.SetDeploymentEnvVarRequest{Key: key, Value: value})
	}
	for n, arg := range args {
		key, value, ok := strings.Cut(arg, "=")
		key = strings.TrimSpace(key)
		where := fmt.Sprintf("argument %d", n+2)
		if !ok {
			return nil, nil, fmt.Errorf("%s needs to look like KEY=VALUE", where)
		}
		if !envKeyPattern.MatchString(key) {
			return nil, nil, fmt.Errorf("%s: %q isn't a valid name; use letters, numbers and underscores, not starting with a number", where, key)
		}
		if value == "" {
			return nil, nil, fmt.Errorf("%s: %s has an empty value; use `rumpty deploy env unset` to remove it", where, key)
		}
		add(key, value)
	}
	if in != nil {
		scanner := bufio.NewScanner(in)
		scanner.Buffer(make([]byte, 64*1024), 1<<20)
		n := 0
		for scanner.Scan() {
			n++
			line := scanner.Text()
			if n == 1 {
				line = strings.TrimPrefix(line, "\ufeff")
			}
			line = strings.TrimSpace(line)
			if line == "" || strings.HasPrefix(line, "#") {
				continue
			}
			if fields := strings.Fields(line); len(fields) > 1 && fields[0] == "export" {
				line = strings.TrimSpace(strings.TrimPrefix(line, "export"))
			}
			key, value, ok := strings.Cut(line, "=")
			key = strings.TrimSpace(key)
			where := fmt.Sprintf("stdin line %d", n)
			if !ok {
				return nil, nil, fmt.Errorf("%s needs to look like KEY=VALUE", where)
			}
			if !envKeyPattern.MatchString(key) {
				return nil, nil, fmt.Errorf("%s: %q isn't a valid name; use letters, numbers and underscores, not starting with a number", where, key)
			}
			value = dotenvValue(value)
			if value == "" {
				skipped = append(skipped, key)
				continue
			}
			add(key, value)
		}
		if err := scanner.Err(); err != nil {
			return nil, nil, fmt.Errorf("read stdin: %w", err)
		}
	}
	if len(pairs) == 0 {
		return nil, skipped, errors.New("give at least one KEY=VALUE with a value, or pipe them in with --from-stdin")
	}
	return pairs, skipped, nil
}

// dotenvValue turns the text after = on a .env line into its value.
func dotenvValue(raw string) string {
	v := strings.TrimSpace(raw)
	if len(v) >= 2 && (v[0] == '"' || v[0] == '\'') {
		if end := closingQuote(v); end > 0 {
			inner := v[1:end]
			if v[0] == '"' {
				inner = strings.NewReplacer(`\n`, "\n", `\"`, `"`, `\\`, `\`).Replace(inner)
			}
			return inner
		}
	}
	if i := strings.Index(v, " #"); i >= 0 {
		v = strings.TrimSpace(v[:i])
	}
	return v
}

// closingQuote returns the index of the quote that ends v, which starts with
// one. A quote followed by a space and # ends the value, so quotes in the
// comment are ignored; otherwise it is the last one, so a value may hold quotes.
func closingQuote(v string) int {
	quote := v[0]
	escaped := false
	for i := 1; i < len(v); i++ {
		switch {
		case escaped:
			escaped = false
		case v[i] == '\\' && quote == '"':
			escaped = true
		case v[i] == quote:
			rest := v[i+1:]
			comment := strings.TrimLeft(rest, " \t")
			if comment != rest && strings.HasPrefix(comment, "#") {
				return i
			}
		}
	}
	return strings.LastIndexByte(v, quote)
}

// EnvSet saves variables and, when apply is set, makes them live.
// New variables are secret unless plain is set; existing ones keep their
// setting unless plain is set.
func EnvSet(ctx context.Context, rt *app.Runtime, ref string, pairs []api.SetDeploymentEnvVarRequest, plain, apply bool) error {
	w := rt.ErrOut()
	spin := term.StartLoading(w, "Saving variables for "+strings.TrimSpace(ref))
	defer spin.Stop()
	deployment, err := Find(ctx, rt, ref)
	if err != nil {
		return err
	}
	workspace := strings.TrimSpace(rt.Config.Workspace)
	// The API marks a variable secret unless told otherwise, also on update,
	// so send each existing variable's current setting to keep it.
	existing, err := rt.API().ListDeploymentEnvVars(ctx, workspace, deployment.UID)
	if err != nil {
		return err
	}
	isSecret := map[string]bool{}
	for i := range existing {
		isSecret[existing[i].Key] = existing[i].IsSecret
	}
	keys := make([]string, 0, len(pairs))
	for i := range pairs {
		secret, known := isSecret[pairs[i].Key]
		switch {
		case plain:
			secret = false
		case !known:
			secret = true
		}
		pairs[i].IsSecret = &secret
		if _, err := rt.API().SetDeploymentEnvVar(ctx, workspace, deployment.UID, pairs[i]); err != nil {
			spin.Stop()
			if len(keys) > 0 {
				fmt.Fprintln(w, term.Muted(w, "Saved before the error: "+strings.Join(keys, ", ")))
			}
			return fmt.Errorf("set %s: %w", pairs[i].Key, err)
		}
		keys = append(keys, pairs[i].Key)
	}
	spin.Stop()
	fmt.Fprintln(w, term.Success(w, fmt.Sprintf("Saved %s on %s", strings.Join(keys, ", "), deployment.Slug)))
	return applyEnv(ctx, rt, &deployment, apply)
}

// EnvUnset removes variables and, when apply is set, makes the change live.
// Every key must exist; nothing is removed otherwise.
func EnvUnset(ctx context.Context, rt *app.Runtime, ref string, keys []string, apply bool) error {
	w := rt.ErrOut()
	spin := term.StartLoading(w, "Removing variables from "+strings.TrimSpace(ref))
	defer spin.Stop()
	deployment, err := Find(ctx, rt, ref)
	if err != nil {
		return err
	}
	workspace := strings.TrimSpace(rt.Config.Workspace)
	vars, err := rt.API().ListDeploymentEnvVars(ctx, workspace, deployment.UID)
	if err != nil {
		return err
	}
	uids := map[string]string{}
	for i := range vars {
		uids[vars[i].Key] = vars[i].UID
	}
	var missing []string
	for _, key := range keys {
		if uids[key] == "" {
			missing = append(missing, key)
		}
	}
	if len(missing) > 0 {
		return fmt.Errorf("%s has no variable named %s; nothing was removed", deployment.Slug, strings.Join(missing, ", "))
	}
	var removed []string
	for _, key := range keys {
		if err := rt.API().DeleteDeploymentEnvVar(ctx, workspace, deployment.UID, uids[key]); err != nil {
			spin.Stop()
			if len(removed) > 0 {
				fmt.Fprintln(w, term.Muted(w, "Removed before the error: "+strings.Join(removed, ", ")))
			}
			return fmt.Errorf("unset %s: %w", key, err)
		}
		removed = append(removed, key)
	}
	spin.Stop()
	fmt.Fprintln(w, term.Success(w, fmt.Sprintf("Removed %s from %s", strings.Join(removed, ", "), deployment.Slug)))
	return applyEnv(ctx, rt, &deployment, apply)
}

// applyEnv makes saved variable changes live: apps built from a repository
// are rebuilt, prebuilt images are restarted with the new values.
func applyEnv(ctx context.Context, rt *app.Runtime, deployment *api.Deployment, apply bool) error {
	w := rt.ErrOut()
	if !apply {
		fmt.Fprintln(w, term.Muted(w, "Not applied yet. Apply with: rumpty deploy redeploy "+deployment.Slug))
		return nil
	}
	workspace := strings.TrimSpace(rt.Config.Workspace)
	if strings.TrimSpace(deployment.RepoURL) != "" {
		op, err := rt.API().Redeploy(ctx, workspace, deployment.UID, api.NewIdempotencyKey())
		if err != nil {
			return fmt.Errorf("saved, but the rebuild to apply it didn't start: %w", err)
		}
		fmt.Fprintln(w, term.Success(w, "Rebuilding "+deployment.Slug+" to apply the change"+runSuffix(&op)))
		fmt.Fprintln(w, term.Muted(w, "Watch it with: rumpty deploy logs "+deployment.Slug+" -f"))
		return nil
	}
	if _, err := rt.API().ApplyDeploymentEnv(ctx, workspace, deployment.UID, api.NewIdempotencyKey()); err != nil {
		return fmt.Errorf("saved, but applying it failed: %w", err)
	}
	fmt.Fprintln(w, term.Success(w, "Restarting "+deployment.Slug+" with the new variables"))
	return nil
}

func runSuffix(op *api.DeploymentOperation) string {
	if op.Run != nil && op.Run.UID != "" {
		return " (run " + shortID(op.Run.UID) + ")"
	}
	return ""
}
