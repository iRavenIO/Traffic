package rules

import (
	"encoding/json"
	"fmt"
	"os"
	"sort"
	"sync"
	"time"
)

// Engine evaluates rules against traffic flows.
type Engine struct {
	mu            sync.RWMutex
	rules         []Rule
	store         *Store
	enforcement   bool
	globalDefault Action
	version       int
}

// NewEngine creates a new rules engine backed by the given store.
func NewEngine(store *Store) (*Engine, error) {
	e := &Engine{
		store:         store,
		globalDefault: ActionAllow,
	}

	// Load enforcement state from settings
	val, _ := store.GetSetting("enforcement")
	e.enforcement = val == "true"

	// Load global default
	def, _ := store.GetSetting("global_default")
	if def == "DROP" {
		e.globalDefault = ActionDrop
	}

	if err := e.Reload(); err != nil {
		return nil, err
	}

	return e, nil
}

// Reload loads rules from the store.
func (e *Engine) Reload() error {
	rules, err := e.store.ListRules()
	if err != nil {
		return err
	}

	// Sort by priority (lower = higher priority)
	sort.Slice(rules, func(i, j int) bool {
		return rules[i].Priority < rules[j].Priority
	})

	e.mu.Lock()
	e.rules = rules
	e.version++
	e.mu.Unlock()

	return nil
}

// Evaluate checks a flow against the rule set and returns a verdict.
func (e *Engine) Evaluate(appIdentifier, countryCode string) Verdict {
	e.mu.RLock()
	enforcement := e.enforcement
	rules := e.rules
	globalDefault := e.globalDefault
	e.mu.RUnlock()

	// If enforcement is off, always allow
	if !enforcement {
		return Verdict{Action: ActionAllow, Reason: "enforcement disabled"}
	}

	// Find matching rule: exact bundle ID, then wildcard
	for _, r := range rules {
		if !r.Enabled {
			continue
		}

		if !matchesApp(r.AppIdentifier, appIdentifier) {
			continue
		}

		// Rule matches this app
		countryInList := containsCountry(r.Countries, countryCode)

		switch r.Mode {
		case ModeAllowOnly:
			if countryInList {
				return Verdict{Action: ActionAllow, RuleID: r.ID, Reason: fmt.Sprintf("allowed by rule (country %s in allow list)", countryCode)}
			}
			return Verdict{Action: ActionDrop, RuleID: r.ID, Reason: fmt.Sprintf("blocked by rule (country %s not in allow list)", countryCode)}

		case ModeDenyList:
			if countryInList {
				return Verdict{Action: ActionDrop, RuleID: r.ID, Reason: fmt.Sprintf("blocked by rule (country %s in deny list)", countryCode)}
			}
			return Verdict{Action: ActionAllow, RuleID: r.ID, Reason: fmt.Sprintf("allowed by rule (country %s not in deny list)", countryCode)}
		}
	}

	// No matching rule: use global default
	return Verdict{Action: globalDefault, Reason: "global default"}
}

// SetEnforcement enables or disables enforcement.
func (e *Engine) SetEnforcement(on bool) error {
	e.mu.Lock()
	e.enforcement = on
	e.mu.Unlock()

	val := "false"
	if on {
		val = "true"
	}
	return e.store.SetSetting("enforcement", val)
}

// GetEnforcement returns the enforcement state.
func (e *Engine) GetEnforcement() bool {
	e.mu.RLock()
	defer e.mu.RUnlock()
	return e.enforcement
}

// SetGlobalDefault sets the default action when no rule matches.
func (e *Engine) SetGlobalDefault(action Action) error {
	e.mu.Lock()
	e.globalDefault = action
	e.mu.Unlock()
	return e.store.SetSetting("global_default", string(action))
}

// ExportRuleSet writes a compiled rules.json to the given path.
func (e *Engine) ExportRuleSet(path string) error {
	e.mu.RLock()
	rs := RuleSet{
		Version:       e.version,
		GlobalDefault: e.globalDefault,
		Enforcement:   e.enforcement,
		UpdatedAt:     time.Now().UTC(),
	}

	for _, r := range e.rules {
		if !r.Enabled {
			continue
		}
		rs.Rules = append(rs.Rules, CompiledRule{
			ID:            r.ID,
			AppIdentifier: r.AppIdentifier,
			Mode:          r.Mode,
			Countries:     r.Countries,
			Priority:      r.Priority,
		})
	}
	e.mu.RUnlock()

	data, err := json.MarshalIndent(rs, "", "  ")
	if err != nil {
		return err
	}

	// Atomic write: write to temp file then rename
	tmpPath := path + ".tmp"
	if err := os.WriteFile(tmpPath, data, 0644); err != nil {
		return err
	}
	return os.Rename(tmpPath, path)
}

// Rules returns the current rules.
func (e *Engine) Rules() []Rule {
	e.mu.RLock()
	defer e.mu.RUnlock()
	result := make([]Rule, len(e.rules))
	copy(result, e.rules)
	return result
}

// CreateRule adds a new rule and reloads.
func (e *Engine) CreateRule(r *Rule) error {
	if err := e.store.CreateRule(r); err != nil {
		return err
	}
	return e.Reload()
}

// UpdateRule updates a rule and reloads.
func (e *Engine) UpdateRule(r *Rule) error {
	if err := e.store.UpdateRule(r); err != nil {
		return err
	}
	return e.Reload()
}

// DeleteRule removes a rule and reloads.
func (e *Engine) DeleteRule(id string) error {
	if err := e.store.DeleteRule(id); err != nil {
		return err
	}
	return e.Reload()
}

func matchesApp(ruleApp, flowApp string) bool {
	if ruleApp == "*" {
		return true
	}
	return ruleApp == flowApp
}

func containsCountry(countries []string, code string) bool {
	for _, c := range countries {
		if c == code {
			return true
		}
	}
	return false
}
