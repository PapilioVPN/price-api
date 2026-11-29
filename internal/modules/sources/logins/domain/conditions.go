package domain

import "encoding/json"

// ResponseCondition matches one accepted status (when specified) and every Check.
// Configuration validation must reject conditions with neither statuses nor checks.
// It describes response matching only; it performs no network or storage operations.
type ResponseCondition struct {
	StatusCodes []int
	Checks      []Check
}

// Selector identifies a response value using the declared path/name syntax.
type Selector struct {
	Source ValueSource
	Path   string
}

// ValueSource chooses a response location, never a provider-specific parser.
type ValueSource string

const (
	ValueJSONPath ValueSource = "json_path"
	ValueXPath    ValueSource = "xpath"
	ValueHeader   ValueSource = "header"
	ValueCookie   ValueSource = "cookie"
)

// Check compares one selected value; Value retains JSON string/bool/number/null types.
// Value is unused by present and absent_or_null checks.
type Check struct {
	Selector Selector
	Operator Comparison
	Value    json.RawMessage `json:",omitempty"`
}

// Comparison is a response predicate, not an arbitrary executable expression.
type Comparison string

const (
	CompareEqual        Comparison = "equal"
	CompareNotEqual     Comparison = "not_equal"
	ComparePresent      Comparison = "present"
	CompareAbsentOrNull Comparison = "absent_or_null"
)
