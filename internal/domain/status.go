package domain

import "errors"

// Shared status errors live in domain so the application layer can report
// them without importing the HTTP transport. The transport maps them to
// status codes; callers compare with errors.Is.
var (
	// ErrBusy means a digest run already holds the account.
	ErrBusy = errors.New("domain: digest run is active")
	// ErrAccountNotFound means the requested mailbox is not configured.
	ErrAccountNotFound = errors.New("domain: mail account is not found")
	// ErrInvalidInput marks a rejected configuration or form value.
	// Mutations that return it are answered with 400 instead of 500.
	ErrInvalidInput = errors.New("domain: invalid input")
	// ErrStorage marks a failed config, keystore or data-file write.
	// Mutations that return it are answered with 500 even when the user
	// input was valid.
	ErrStorage = errors.New("domain: storage failure")
	// ErrStaleRevision means the digest changed between rendering and marking.
	ErrStaleRevision = errors.New("domain: digest changed during the request")
	// ErrStaleUIDValidity means the digest was built for a previous mailbox
	// UIDVALIDITY, so its UIDs may name different messages now.
	ErrStaleUIDValidity = errors.New("domain: digest belongs to a previous uidvalidity")
)

// Check is one diagnostic row shown on the check page.
type Check struct {
	Name   string `json:"name"`
	OK     bool   `json:"ok"`
	Detail string `json:"detail"`
}

// ProviderTest is the result of one connection check.
type ProviderTest struct {
	// Provider is the display name of the tested profile.
	Provider string `json:"provider"`
	// Model is the configured model identifier.
	Model string `json:"model"`
	// Reply is the trimmed model answer.
	Reply string `json:"reply"`
	// ElapsedMS is the round trip in milliseconds.
	ElapsedMS int64 `json:"elapsed_ms"`
}

// QuotaStatus is the local free-provider usage shown in the settings page.
type QuotaStatus struct {
	// Date is the local day the counter belongs to.
	Date string `json:"date"`
	// Requests is the number of model requests attempted today.
	Requests int `json:"requests"`
	// Limit is the safe local cap derived from the vendor limit.
	Limit int `json:"limit"`
	// Notified reports that the once-a-day warning was sent.
	Notified bool `json:"notified"`
	// Exhausted reports that the local cap is used up.
	Exhausted bool `json:"exhausted"`
	// Blocked reports a temporary provider pause after 429/402.
	Blocked bool `json:"blocked"`
	// BlockedUntil is the pause end in RFC3339 form, empty when not blocked.
	BlockedUntil string `json:"blocked_until,omitempty"`
}

// UsageToday is the model usage of the current local day.
type UsageToday struct {
	// Date is the local day in YYYY-MM-DD form.
	Date string `json:"date"`
	// Tokens is the number of completion tokens recorded in usage.log.
	Tokens int `json:"tokens"`
	// Runs is the number of completed digest runs that called the model.
	Runs int `json:"runs"`
	// Emails is the number of messages sent to the model.
	Emails int `json:"emails"`
	// Cost is the reported provider cost, when the provider returns one.
	Cost float64 `json:"cost"`
}

// UsageProvider is one provider profile with its share of today's usage.
type UsageProvider struct {
	// ID is the provider profile identifier, empty when the model is unknown.
	ID string `json:"id"`
	// Name is the profile display name or the model identifier as a fallback.
	Name string `json:"name"`
	// Model is the model identifier recorded in usage.log.
	Model string `json:"model"`
	// Tokens is the completion tokens spent by this model today.
	Tokens int `json:"tokens"`
	// Runs is the number of runs that used this model today.
	Runs int `json:"runs"`
	// Active reports the profile currently selected for future requests.
	Active bool `json:"active"`
}

// UsageLastRun describes the latest recorded digest run.
type UsageLastRun struct {
	// Time is the run time in RFC3339 form.
	Time string `json:"time"`
	// Tokens is the completion tokens spent by that run.
	Tokens int `json:"tokens"`
	// Model is the model identifier used by that run.
	Model string `json:"model"`
}

// UsageLimits describes the shared daily token budget.
type UsageLimits struct {
	// Tokens is the configured daily completion-token limit, zero when unset.
	Tokens int `json:"tokens"`
	// TokenPercent is the used share of the limit, rounded to one decimal.
	TokenPercent float64 `json:"token_percent"`
}

// UsageStatus is the read-only model usage shown by the redesigned pages.
//
// It is aggregated across every mailbox because the daily token budget is
// shared by the process. No prompt, subject or address is included.
type UsageStatus struct {
	Today          UsageToday      `json:"today"`
	Limits         UsageLimits     `json:"limits"`
	Providers      []UsageProvider `json:"providers"`
	Quota          QuotaStatus     `json:"quota"`
	LastRun        *UsageLastRun   `json:"last_run,omitempty"`
	NextRunSeconds int64           `json:"next_run_seconds"`
}
