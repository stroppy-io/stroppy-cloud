package spec

import (
	"encoding/json"
	"time"
)

// MetricValue is one aggregated metric.
type MetricValue struct {
	Value float64 `json:"value"`
	Unit  string  `json:"unit,omitempty"`
	Min   float64 `json:"min,omitempty"`
	Max   float64 `json:"max,omitempty"`
	Avg   float64 `json:"avg,omitempty"`
}

// SegmentStatus is the terminal state of a segment.
type SegmentStatus string

// Segment statuses.
const (
	SegmentCompleted SegmentStatus = "completed"
	SegmentFailed    SegmentStatus = "failed"
	SegmentSkipped   SegmentStatus = "skipped"
	SegmentCancelled SegmentStatus = "canceled"
)

// ProviderVerify is spec.provider_verify@1 — params of the credential
// verification pipeline.
type ProviderVerify struct {
	Provider          ProviderKind    `json:"provider"`
	Settings          json.RawMessage `json:"settings"`
	CredentialsSecret string          `json:"credentials_secret"`
	// DryRun checks the credentials without touching billable resources.
	DryRun bool `json:"dry_run,omitempty"`
}

// ProviderVerifyResult is spec.result.provider_verify@1.
type ProviderVerifyResult struct {
	OK          bool         `json:"ok"`
	AccountID   string       `json:"account_id,omitempty"`
	Scope       string       `json:"scope,omitempty"`
	Permissions []Permission `json:"permissions,omitempty"`
	Error       string       `json:"error,omitempty"`
}

// Permission is one checked right.
type Permission struct {
	Name    string `json:"name"`
	Granted bool   `json:"granted"`
}

// Quotas is spec.quotas@1 — params of the quota probe pipeline.
type Quotas struct {
	Provider          ProviderKind    `json:"provider"`
	Settings          json.RawMessage `json:"settings"`
	CredentialsSecret string          `json:"credentials_secret"`
	Location          string          `json:"location,omitempty"`
}

// QuotasResult is spec.result.quotas@1.
type QuotasResult struct {
	// UnavailableReason is permission_denied when cloud quotas cannot be read.
	// An unavailable snapshot has no quotas; provisioning still enforces limits.
	UnavailableReason string    `json:"unavailable_reason,omitempty"`
	Scope             string    `json:"scope,omitempty"`
	ObservedAt        time.Time `json:"observed_at"`
	Quotas            []Quota   `json:"quotas"`
	// Machines are the account's machines the platform made (named
	// CloudNamePrefix…): the server finds those no run holds any more.
	// MachinesUnavailable is permission_denied when they cannot be listed.
	Machines            []CloudMachine `json:"machines,omitempty"`
	MachinesUnavailable string         `json:"machines_unavailable,omitempty"`
}

// CloudMachine is one machine of the provider account.
type CloudMachine struct {
	Name      string    `json:"name"`
	Zone      string    `json:"zone,omitempty"`
	CreatedAt time.Time `json:"created_at"`
}

// Quota is one cloud limit with its usage.
type Quota struct {
	Name  string  `json:"name"`
	Limit float64 `json:"limit"`
	Used  float64 `json:"used"`
	Unit  string  `json:"unit,omitempty"`
	Zone  string  `json:"zone,omitempty"`
}
