package domain

// PriceUpdate is an internal live notification after the final cache write.
// Public records the catalog's active/nonhidden visibility at publication time.
type PriceUpdate struct {
	Result Result
	Public bool
}
