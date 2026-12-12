package commands

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestQuietOnCancel(t *testing.T) {
	cancelled, cancel := context.WithCancel(context.Background())
	cancel()
	boom := errors.New("boom")
	for _, tc := range []struct {
		name  string
		ctrlC bool
		err   error
		want  error
	}{
		{name: "ctrl-c while listing buckets", ctrlC: true, err: fmt.Errorf("list: %w", context.Canceled), want: nil},
		{name: "real error after ctrl-c", ctrlC: true, err: boom, want: boom},
		{name: "cancel without ctrl-c", err: context.Canceled, want: context.Canceled},
		{name: "no error", err: nil, want: nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			if tc.ctrlC {
				ctx = cancelled
			}
			assert.Equal(t, tc.want, quietOnCancel(ctx, tc.err))
		})
	}
}
