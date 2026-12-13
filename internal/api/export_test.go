package api

import "time"

func SetSourceProvisioningDelays(d []time.Duration) func() {
	prev := sourceProvisioningDelays
	sourceProvisioningDelays = d
	return func() { sourceProvisioningDelays = prev }
}
