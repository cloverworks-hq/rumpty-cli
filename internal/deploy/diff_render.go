package deploy

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"runtime"
	"strings"
	"text/tabwriter"

	"github.com/cloverworks-hq/rumpty-cli/internal/app"
	"github.com/cloverworks-hq/rumpty-cli/internal/source"
	"github.com/cloverworks-hq/rumpty-cli/internal/term"
)

var changeMarks = map[string]string{source.ChangeAdded: "A", source.ChangeDeleted: "D", source.ChangeModified: "M"}

func writeDiff(rt *app.Runtime, opts *DiffOptions, r *diffResult) error {
	if opts.JSON {
		return term.WriteJSON(rt.Streams.Out, r)
	}
	if r.Note != "" {
		fmt.Fprintln(rt.ErrOut(), r.Note)
		if !r.denied {
			return nil
		}
	}
	out := rt.Streams.Out
	var b bytes.Buffer
	switch {
	case opts.NameOnly:
		for i := range r.Files {
			b.WriteString(r.Files[i].Path + "\n")
		}
	case r.git:
		writeGitDiff(&b, out, r)
	default:
		writeFileDiff(&b, out, r, opts.Stat)
	}
	return page(rt, opts.NoPager, b.Bytes())
}

func writeGitDiff(b *bytes.Buffer, out io.Writer, r *diffResult) {
	commit := r.LiveCommit
	if commit == "" {
		commit = "unknown"
	}
	branch := ""
	if r.branch != "" {
		branch = " (branch " + r.branch + ")"
	}
	fmt.Fprintf(b, "%s builds from git%s; the live run %s is commit %s.\n", r.Deployment, branch, shortID(r.LiveRun), commit)
	if r.CompareURL != "" {
		fmt.Fprintln(b, "Compare: "+term.Link(out, r.CompareURL))
	}
}

func writeFileDiff(b *bytes.Buffer, out io.Writer, r *diffResult, statOnly bool) {
	header := r.path + " vs " + r.Deployment + " live run " + shortID(r.LiveRun)
	if r.since != "" {
		header += ", " + r.since
	}
	fmt.Fprintln(b, term.Muted(out, header))
	if !r.differs() && !r.denied {
		fmt.Fprintln(b, "No changes since the live run.")
	}
	if len(r.Files) > 0 {
		writeStat(b, out, r.Files)
	}
	if len(r.Settings) > 0 {
		fmt.Fprintln(b, "\nrumpty.toml would change:")
		for _, s := range r.Settings {
			fmt.Fprintf(b, "  %s: %s → %s\n", s.Label, s.Old, s.New)
		}
	}
	if r.tomlEnv > 0 {
		fmt.Fprintln(b, term.Muted(out, "rumpty.toml also sets "+term.Plural(r.tomlEnv, "env var", "env vars")+"; their values are not compared."))
	}
	if statOnly {
		return
	}
	for i := range r.Files {
		if r.Files[i].Unified == "" {
			continue
		}
		b.WriteString("\n")
		header := 2
		for line := range strings.SplitAfterSeq(r.Files[i].Unified, "\n") {
			b.WriteString(colorLine(out, line, header > 0))
			header--
		}
	}
}

func writeStat(b *bytes.Buffer, out io.Writer, files []source.Change) {
	tw := tabwriter.NewWriter(b, 0, 0, 2, ' ', 0)
	added, deleted := 0, 0
	for i := range files {
		c := &files[i]
		added, deleted = added+c.Added, deleted+c.Deleted
		fmt.Fprintf(tw, "  %s  %s\t%s\n", changeMarks[c.Status], c.Path, changeCounts(out, c))
	}
	_ = tw.Flush()
	fmt.Fprintf(b, "%s, %s %s\n", term.Plural(len(files), "file changed", "files changed"),
		term.Added(out, fmt.Sprintf("+%d", added)), term.Removed(out, fmt.Sprintf("-%d", deleted)))
}

func changeCounts(out io.Writer, c *source.Change) string {
	var s string
	switch {
	case c.Binary:
		s = "Bin " + term.Bytes(c.OldSize) + " → " + term.Bytes(c.NewSize)
	case c.TooLarge:
		s = term.Bytes(c.OldSize) + " → " + term.Bytes(c.NewSize) + ", too large to show"
	default:
		s = term.Added(out, fmt.Sprintf("+%d", c.Added)) + " " + term.Removed(out, fmt.Sprintf("-%d", c.Deleted))
	}
	if c.OldMode != "" {
		s += ", mode " + c.OldMode + " → " + c.NewMode
	}
	return s
}

func colorLine(out io.Writer, line string, header bool) string {
	text, newline := strings.CutSuffix(line, "\n")
	switch {
	case header:
		text = term.Bold(out, text)
	case strings.HasPrefix(text, "@@"):
		text = term.Accent(out, text)
	case strings.HasPrefix(text, "+"):
		text = term.Added(out, text)
	case strings.HasPrefix(text, "-"):
		text = term.Removed(out, text)
	}
	if newline {
		text += "\n"
	}
	return text
}

func page(rt *app.Runtime, noPager bool, text []byte) error {
	out := rt.Streams.Out
	pager := pagerCommand()
	if noPager || len(pager) == 0 || !rt.Streams.OutputIsTerminal() {
		_, err := out.Write(text)
		return err
	}
	cmd := exec.Command(pager[0], pager[1:]...) //nolint:gosec,noctx // G204: the pager the user chose in RUMPTY_PAGER or PAGER; it runs until they quit it
	cmd.Stdin, cmd.Stdout, cmd.Stderr = bytes.NewReader(text), out, rt.ErrOut()
	if os.Getenv("LESS") == "" {
		cmd.Env = append(os.Environ(), "LESS=FRX")
	}
	sigs := make(chan os.Signal, 1)
	signal.Notify(sigs, os.Interrupt)
	defer signal.Stop(sigs)
	if err := cmd.Start(); err != nil {
		_, err := out.Write(text)
		return err
	}
	_ = cmd.Wait()
	return nil
}

func pagerCommand() []string {
	pager := "less"
	for _, env := range []string{"RUMPTY_PAGER", "PAGER"} {
		if v, ok := os.LookupEnv(env); ok {
			pager = strings.TrimSpace(v)
			break
		}
	}
	switch {
	case pager == "":
		return nil
	case runtime.GOOS == "windows":
		return strings.Fields(pager)
	default:
		return []string{"sh", "-c", pager}
	}
}
