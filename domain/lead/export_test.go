package lead

// Swept says that what an earlier daemon left is dealt with, as Run does, for tests that start a fix
// without running the leader.
func (l *Leader) Swept() { l.swept.Store(true) }
