package domain

// Credentials holds named authentication values independently of the provider profile.
// A nil Values map means no credentials; an empty map is an explicitly stored object.
type Credentials struct {
	ProviderID int64
	Values     map[string]string
}
