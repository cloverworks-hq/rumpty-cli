package term_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/cloverworks-hq/rumpty-cli/internal/term"
)

func TestThousands(t *testing.T) {
	cases := map[int64]string{
		0:          "0",
		999:        "999",
		1000:       "1,000",
		1000000:    "1,000,000",
		-1234567:   "-1,234,567",
		9876543210: "9,876,543,210",
	}
	for in, want := range cases {
		assert.Equal(t, want, term.Thousands(in))
	}
}

func TestDecimal(t *testing.T) {
	assert.Equal(t, "59,670.00", term.Decimal(59670, 2))
	assert.Equal(t, "1,000.00", term.Decimal(999.999, 2))
	assert.Equal(t, "-1,500.50", term.Decimal(-1500.5, 2))
	assert.Equal(t, "0.0140", term.Decimal(0.014, 4))
	assert.Equal(t, "12", term.Decimal(12, 0))
}

func TestAmount(t *testing.T) {
	assert.Equal(t, "NGN 59,670.00", term.Amount("NGN", 59670))
	assert.Equal(t, "USD 1.00", term.Amount("USD", 1))
	assert.Equal(t, "USD 0.9500", term.Amount("USD", 0.95))
	assert.Equal(t, "USD 0.0140", term.Amount("USD", 0.01397))
	assert.Equal(t, "USD 0.00", term.Amount("USD", 0))
}
