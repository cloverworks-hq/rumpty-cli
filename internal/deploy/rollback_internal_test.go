package deploy

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/cloverworks-hq/rumpty-cli/internal/api"
)

func TestRollbackQuestion(t *testing.T) {
	run := api.DeploymentRun{UID: "01a1edf7-2a97-7406-acac", CreatedAt: "2026-11-18T09:22:40Z", CommitMessage: "Update index.html\n\nbody"}
	q := rollbackQuestion("html-test", &run)
	assert.Contains(t, q, "Roll html-test back to run 01a1edf7-2a97 from 2026-11-18 ")
	assert.Contains(t, q, `("Update index.html")?`)
	assert.NotContains(t, q, "body")
	assert.Equal(t, "Roll x back to run abc?", rollbackQuestion("x", &api.DeploymentRun{UID: "abc"}))
}
