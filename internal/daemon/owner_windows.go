package daemon

// notMine: who owns a file says nothing here about its use.
func (Manager) notMine(int) error { return nil }
