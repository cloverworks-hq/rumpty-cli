package term_test

import (
	"math"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"

	"github.com/cloverworks-hq/rumpty-cli/internal/term"
)

func TestPlural(t *testing.T) {
	tests := []struct {
		n    int
		want string
	}{
		{0, "0 VMs"},
		{1, "1 VM"},
		{2, "2 VMs"},
	}
	for _, tt := range tests {
		assert.Equal(t, tt.want, term.Plural(tt.n, "VM", "VMs"))
	}
}

func TestBytes(t *testing.T) {
	const (
		kib = int64(1) << 10
		mib = int64(1) << 20
		gib = int64(1) << 30
		tib = int64(1) << 40
	)
	tests := []struct {
		n    int64
		want string
	}{
		{0, "0 B"},
		{1, "1 B"},
		{512, "512 B"},
		{1023, "1023 B"},
		{kib, "1.0 KiB"},
		{kib + 1, "1.0 KiB"},
		{1536, "1.5 KiB"},
		{248320, "242.5 KiB"},
		{mib - kib, "1023.0 KiB"},
		{mib, "1.0 MiB"},
		{mib + mib/2, "1.5 MiB"},
		{176 * mib, "176.0 MiB"},
		{gib, "1.0 GiB"},
		{gib + gib/2, "1.5 GiB"},
		{20 * gib, "20.0 GiB"},
		{tib, "1.0 TiB"},
		{tib + tib/2, "1.5 TiB"},
		{1 << 50, "1.0 PiB"},
		{1<<53 + 1, "8.0 PiB"},
		{1 << 60, "1.0 EiB"},
		{math.MaxInt64, "8.0 EiB"},
	}
	for _, tt := range tests {
		assert.Equal(t, tt.want, term.Bytes(tt.n), "%d", tt.n)
	}
}

func TestElapsed(t *testing.T) {
	tests := []struct {
		d    time.Duration
		want string
	}{
		{0, "0s"},
		{200 * time.Millisecond, "0s"},
		{4 * time.Second, "4s"},
		{12400 * time.Millisecond, "12s"},
		{59 * time.Second, "59s"},
		{59500 * time.Millisecond, "1m00s"},
		{65 * time.Second, "1m05s"},
		{64 * time.Second, "1m04s"},
	}
	for _, tt := range tests {
		assert.Equal(t, tt.want, term.Elapsed(tt.d), tt.d.String())
	}
}
