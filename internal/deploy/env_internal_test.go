package deploy

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/cloverworks-hq/rumpty-cli/internal/api"
)

func TestParseEnvPairs(t *testing.T) {
	stdin := "\ufeff# comment\r\n\r\n" +
		"export B=\"two words\"\r\n" +
		"export\tC='single # not a comment'\n" +
		"A=from-stdin\n" +
		"D=a=b=c\n" +
		"E = spaced   # trailing comment\n" +
		"F=\"line1\\nline2\"\n" +
		"EMPTY=\n" +
		"QUOTED_EMPTY=\"\"\n"
	pairs, skipped, err := ParseEnvPairs([]string{"A=1", "URL=https://x.example/?q=1#frag"}, strings.NewReader(stdin))
	require.NoError(t, err)
	assert.Equal(t, []api.SetDeploymentEnvVarRequest{
		{Key: "A", Value: "from-stdin"},
		{Key: "URL", Value: "https://x.example/?q=1#frag"},
		{Key: "B", Value: "two words"},
		{Key: "C", Value: "single # not a comment"},
		{Key: "D", Value: "a=b=c"},
		{Key: "E", Value: "spaced"},
		{Key: "F", Value: "line1\nline2"},
	}, pairs)
	assert.Equal(t, []string{"EMPTY", "QUOTED_EMPTY"}, skipped)
}

func TestDotenvValue_quotedWithComment(t *testing.T) {
	for raw, want := range map[string]string{
		// Quotes in the comment are not part of the value.
		`'abc123' # don't share`:       "abc123",
		`"abc123" # the "prod" key`:    "abc123",
		"'abc123'\t# don't share":      "abc123",
		`"" # set "later"`:             "",
		`"say \" #1" # the "prod" key`: `say " #1`,
		`"C:\\" # the "temp" folder`:   `C:\`,
		// Quotes inside the value are still kept.
		`"{"color":"#fff"}"`:            `{"color":"#fff"}`,
		`'it's fine'`:                   "it's fine",
		`"abc123"#no space before this`: "abc123",
		`'a # b' # don't cut inside`:    "a # b",
	} {
		assert.Equal(t, want, dotenvValue(raw), "input: %s", raw)
	}
}

func TestParseEnvPairs_errorsNeverShowValues(t *testing.T) {
	const secret = "not-a-real-value-x"
	for _, tc := range []struct {
		args  []string
		stdin string
		want  string
	}{
		{args: []string{secret}, want: "argument 2 needs to look like KEY=VALUE"},
		{stdin: "OK=1\n" + secret + "\n", want: "stdin line 2 needs to look like KEY=VALUE"},
		{args: []string{"1BAD=" + secret}, want: `"1BAD" isn't a valid name`},
		{args: []string{"EMPTY="}, want: "has an empty value"},
		{want: "give at least one KEY=VALUE"},
		{stdin: "ONLY_EMPTY=\n", want: "give at least one KEY=VALUE"},
	} {
		var err error
		if tc.stdin != "" {
			_, _, err = ParseEnvPairs(tc.args, strings.NewReader(tc.stdin))
		} else {
			_, _, err = ParseEnvPairs(tc.args, nil)
		}
		require.ErrorContains(t, err, tc.want)
		assert.NotContains(t, err.Error(), secret)
	}
}
