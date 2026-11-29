// Package domain defines configurable provider logins independently of execution and storage.
package domain

import (
	"time"

	"github.com/PapilioVPN/price-api/internal/shared/httpconfig"
)

// Login is the optional login configuration for one provider.
// Inputs are login parameters; Outputs defines the credentials saved after success.
// No provider credentials are changed until the complete login succeeds.
type Login struct {
	ProviderID int64
	IsActive   bool
	Inputs     map[string]string
	Steps      []Step
	Outputs    map[string]string
	AutoLogin  AutoLogin
	CreatedAt  time.Time
	UpdatedAt  time.Time
}

// Configuration replaces the complete mutable login definition, without identity or timestamps.
type Configuration struct {
	IsActive  bool
	Inputs    map[string]string
	Steps     []Step
	Outputs   map[string]string
	AutoLogin AutoLogin
}

// Step performs one request in declaration order. Code identifies it to later steps.
// A nil When runs unconditionally; otherwise it tests a prior executed response.
// Success specifies accepted HTTP statuses/content before captures are read.
// URL, header, query, body and output strings use text/template syntax with
// .Inputs for configured parameters and .Values for captures from earlier steps.
// Request rendering must apply the appropriate JSON/URL encoding for each destination.
type Step struct {
	Code    string
	Request httpconfig.Request
	When    *StepCondition
	Success ResponseCondition
	Capture []Capture
}

// StepCondition refers only to an earlier step; it does not define jumps or loops.
type StepCondition struct {
	Step  string
	Match ResponseCondition
}

// Capture saves a selected response value under Name for subsequent steps/outputs.
// A missing optional capture leaves any earlier value of the same name unchanged.
// A missing required capture fails the login.
type Capture struct {
	Name     string
	Selector Selector
	Required bool
}

// AutoLogin controls event-triggered login for this provider.
// With Enabled false, automatic triggers are ignored; manual login remains separate.
// Triggers are alternatives; any matching response can request login.
// OnMissingCredentials additionally permits recovery for an observation lacking credentials.
type AutoLogin struct {
	Enabled              bool
	OnMissingCredentials bool
	Triggers             []ResponseCondition
}
