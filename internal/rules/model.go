package rules

import "time"

// RuleMode defines how a rule's country list is interpreted.
type RuleMode string

const (
	ModeAllowOnly RuleMode = "ALLOW_ONLY" // Only allow traffic to listed countries
	ModeDenyList  RuleMode = "DENY_LIST"  // Block traffic to listed countries
)

// Action is the verdict for a flow.
type Action string

const (
	ActionAllow Action = "ALLOW"
	ActionDrop  Action = "DROP"
)

// Rule represents a per-app country-based traffic rule.
type Rule struct {
	ID            string   `json:"id"`
	AppIdentifier string   `json:"app_identifier"` // Bundle ID, exe path, or "*" for wildcard
	AppName       string   `json:"app_name"`        // Human-readable name
	Mode          RuleMode `json:"mode"`
	Countries     []string `json:"countries"` // ISO country codes
	Priority      int      `json:"priority"`  // Lower number = higher priority
	Enabled       bool     `json:"enabled"`
	CreatedAt     time.Time `json:"created_at"`
	UpdatedAt     time.Time `json:"updated_at"`
}

// RuleSet is the compiled form written to rules.json for the extension.
type RuleSet struct {
	Version        int            `json:"version"`
	GlobalDefault  Action         `json:"global_default"`
	Enforcement    bool           `json:"enforcement"`
	Rules          []CompiledRule `json:"rules"`
	UpdatedAt      time.Time      `json:"updated_at"`
}

// CompiledRule is a simplified rule for the extension to evaluate.
type CompiledRule struct {
	ID            string   `json:"id"`
	AppIdentifier string   `json:"app_identifier"`
	Mode          RuleMode `json:"mode"`
	Countries     []string `json:"countries"`
	Priority      int      `json:"priority"`
}

// Verdict is the result of evaluating a flow against the rule set.
type Verdict struct {
	Action Action `json:"action"`
	RuleID string `json:"rule_id,omitempty"`
	Reason string `json:"reason,omitempty"`
}

// SimResult is the result of simulating a rule against an event.
type SimResult struct {
	EventID string  `json:"event_id"`
	DstIP   string  `json:"dst_ip"`
	Country string  `json:"country"`
	AppName string  `json:"app_name"`
	Verdict Verdict `json:"verdict"`
}
