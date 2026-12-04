package update

// WaitForCheck waits for background release checks started by Start.
func WaitForCheck() { checking.Wait() }
