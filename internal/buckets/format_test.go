package buckets

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestFormatBytes(t *testing.T) {
	tests := []struct {
		n    int64
		want string
	}{
		{0, "0B"},
		{1023, "1023B"},
		{1024, "1.0KiB"},
		{1536, "1.5KiB"},
		{52428800, "50.0MiB"},
		{10737418240, "10.0GiB"},
	}
	for _, tt := range tests {
		assert.Equal(t, tt.want, formatBytes(tt.n), tt.want)
	}
}

func TestPlural(t *testing.T) {
	assert.Equal(t, "1 bucket", plural(1, "bucket", "buckets"))
	assert.Equal(t, "2 buckets", plural(2, "bucket", "buckets"))
	assert.Equal(t, "0 buckets", plural(0, "bucket", "buckets"))
}
