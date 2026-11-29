package domain

// Run identifies an accepted background job, not a completed login.
type Run struct {
	ID    string
	Queue string
}
