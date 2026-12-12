package vm

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/cloverworks-hq/rumpty-cli/internal/api"
)

func TestResizePrompt(t *testing.T) {
	plans := []api.Plan{
		{Slug: "small", VCPU: 1, MemoryMiB: 2048, DiskGiB: 20, MonthlyPriceCents: 1020, Currency: "USD"},
		{Slug: "medium", VCPU: 2, MemoryMiB: 4096, DiskGiB: 80, MonthlyPriceCents: 2040, Currency: "USD"},
	}
	running := &api.VM{Slug: "web-1", PlanSlug: "small", DisplayStatus: "running"}
	assert.Equal(t,
		"Resize web-1 from small (1 vCPU, 2GiB, 20GiB disk, $10.20/mo) to medium (2 vCPUs, 4GiB, 80GiB disk, $20.40/mo)? It restarts, and billing switches to the new plan's rate straight away",
		resizePrompt(running, plans, &plans[1]))

	stopped := &api.VM{Slug: "web-1", PlanSlug: "retired", Status: "stopped"}
	assert.Equal(t,
		"Resize web-1 from retired to medium (2 vCPUs, 4GiB, 80GiB disk, $20.40/mo)? It gets the new size on its next start, and billing switches to the new plan's rate straight away",
		resizePrompt(stopped, plans, &plans[1]))
}
