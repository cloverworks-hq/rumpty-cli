package deploy

import (
	"runtime"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestCompareURL(t *testing.T) {
	for repo, want := range map[string]string{
		"https://github.com/acme/shop":      "https://github.com/acme/shop/compare/abc...main",
		"https://github.com/acme/shop.git":  "https://github.com/acme/shop/compare/abc...main",
		"git@github.com:acme/shop.git":      "https://github.com/acme/shop/compare/abc...main",
		"ssh://git@github.com/acme/shop":    "https://github.com/acme/shop/compare/abc...main",
		"https://gitlab.com/acme/shop":      "",
		"https://github.com/acme/shop/tree": "",
	} {
		assert.Equal(t, want, compareURL(repo, "abc", "main"), repo)
	}
	assert.Empty(t, compareURL("https://github.com/acme/shop", "", "main"))
}

func TestPagerCommand(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("uses sh")
	}
	t.Setenv("RUMPTY_PAGER", "")
	t.Setenv("PAGER", "more")
	assert.Nil(t, pagerCommand())

	t.Setenv("RUMPTY_PAGER", "less -R")
	assert.Equal(t, []string{"sh", "-c", "less -R"}, pagerCommand())
}

func TestSettingLabel(t *testing.T) {
	assert.Equal(t, "port", settingLabel("port"))
	assert.Equal(t, "health path", settingLabel("health_check_path"))
	assert.Equal(t, "scale (min_replicas)", settingLabel("min_replicas"))
}
