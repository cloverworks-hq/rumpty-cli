package vm

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/cloverworks-hq/rumpty-cli/internal/api"
)

func TestLifecycleActionReached(t *testing.T) {
	t.Parallel()

	stopped := api.VM{DisplayStatus: "stopped"}
	running := api.VM{DisplayStatus: "running"}
	assert.True(t, actionStop.reached(&stopped))
	assert.True(t, actionStart.reached(&api.VM{Status: "running"}))
	assert.False(t, actionStop.reached(&running))
}
