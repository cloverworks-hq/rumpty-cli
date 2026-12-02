package commands

import (
	"bytes"
	"strings"
	"testing"

	"github.com/spf13/cobra"
	"github.com/stretchr/testify/require"

	"github.com/cloverworks-hq/rumpty-cli/internal/config"
	"github.com/cloverworks-hq/rumpty-cli/internal/credentials"
)

// runCLI runs the whole command tree with args, using an empty config dir and
// no login. The mock API has no expectations, so a command that reaches the
// API fails the test. It returns everything the command printed.
func runCLI(t *testing.T, args ...string) (string, error) {
	t.Helper()
	isolateCreds(t)
	t.Setenv(credentials.EnvNoKeychain, "1")
	rt, _ := newRuntime(t, &config.Config{})
	out := &bytes.Buffer{}
	rt.Streams.Out = out
	rt.Streams.ErrOut = out
	root := NewRoot(rt)
	root.SetArgs(args)
	root.SetOut(out)
	root.SetErr(out)
	err := root.Execute()
	return out.String(), err
}

// findCommand returns the top-level command called name.
func findCommand(t *testing.T, name string) *cobra.Command {
	t.Helper()
	isolateCreds(t)
	t.Setenv(credentials.EnvNoKeychain, "1")
	rt, _ := newRuntime(t, &config.Config{})
	cmd, _, err := NewRoot(rt).Find([]string{name})
	require.NoError(t, err)
	return cmd
}

// helpExample is one `rumpty ...` line from a command's Example text, resolved
// against the command tree.
type helpExample struct {
	line   string
	target *cobra.Command
	args   []string // positional arguments left after flag parsing
}

// parseHelpExamples finds the command named name and parses each Example line
// that starts with the binary name: the command must resolve, its flags must
// parse and its Args validator must accept what is left.
func parseHelpExamples(t *testing.T, name string) []helpExample {
	t.Helper()
	isolateCreds(t)
	t.Setenv(credentials.EnvNoKeychain, "1")
	rt, _ := newRuntime(t, &config.Config{})
	root := NewRoot(rt)

	cmd, _, err := root.Find([]string{name})
	require.NoError(t, err)

	var examples []helpExample
	for _, line := range strings.Split(cmd.Example, "\n") {
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, "rumpty ") {
			continue
		}
		fields := splitShellWords(t, line)
		target, rest, err := root.Find(fields[1:])
		require.NoError(t, err, line)
		require.NotSame(t, root, target, line)
		require.NoError(t, target.ParseFlags(rest), line)
		args := target.Flags().Args()
		require.NoError(t, target.ValidateArgs(args), line)
		examples = append(examples, helpExample{line: line, target: target, args: args})
	}
	require.NotEmpty(t, examples, "%s has no examples that start with rumpty", name)
	return examples
}

// splitShellWords splits a line the way a shell would for the simple cases
// the help examples use: spaces separate words and quotes group them.
func splitShellWords(t *testing.T, line string) []string {
	t.Helper()
	var words []string
	var cur strings.Builder
	var quote rune
	inWord := false
	for _, r := range line {
		switch {
		case quote != 0:
			if r == quote {
				quote = 0
			} else {
				cur.WriteRune(r)
			}
		case r == '\'' || r == '"':
			quote = r
			inWord = true
		case r == ' ' || r == '\t':
			if inWord {
				words = append(words, cur.String())
				cur.Reset()
				inWord = false
			}
		default:
			cur.WriteRune(r)
			inWord = true
		}
	}
	require.Zero(t, quote, "unclosed quote in %q", line)
	if inWord {
		words = append(words, cur.String())
	}
	return words
}
