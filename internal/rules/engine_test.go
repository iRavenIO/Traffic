package rules

import (
	"os"
	"path/filepath"
	"testing"
)

func setupTestEngine(t *testing.T) *Engine {
	t.Helper()
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "test.db")

	store, err := OpenStore(dbPath)
	if err != nil {
		t.Fatalf("failed to open store: %v", err)
	}
	t.Cleanup(func() { store.Close() })

	engine, err := NewEngine(store)
	if err != nil {
		t.Fatalf("failed to create engine: %v", err)
	}

	return engine
}

func TestEvaluateEnforcementDisabled(t *testing.T) {
	engine := setupTestEngine(t)
	engine.SetEnforcement(false)

	// Even with a deny rule, enforcement off means allow
	engine.store.CreateRule(&Rule{
		AppIdentifier: "*",
		Mode:          ModeDenyList,
		Countries:     []string{"IR"},
		Priority:      10,
		Enabled:       true,
	})
	engine.Reload()

	v := engine.Evaluate("com.apple.safari", "IR")
	if v.Action != ActionAllow {
		t.Errorf("expected ALLOW when enforcement disabled, got %s", v.Action)
	}
}

func TestEvaluateDenyList_BlocksMatchingCountry(t *testing.T) {
	engine := setupTestEngine(t)
	engine.SetEnforcement(true)

	engine.store.CreateRule(&Rule{
		AppIdentifier: "com.apple.safari",
		Mode:          ModeDenyList,
		Countries:     []string{"IR", "CN"},
		Priority:      10,
		Enabled:       true,
	})
	engine.Reload()

	v := engine.Evaluate("com.apple.safari", "IR")
	if v.Action != ActionDrop {
		t.Errorf("expected DROP for denied country, got %s", v.Action)
	}
}

func TestEvaluateDenyList_AllowsNonMatchingCountry(t *testing.T) {
	engine := setupTestEngine(t)
	engine.SetEnforcement(true)

	engine.store.CreateRule(&Rule{
		AppIdentifier: "com.apple.safari",
		Mode:          ModeDenyList,
		Countries:     []string{"IR", "CN"},
		Priority:      10,
		Enabled:       true,
	})
	engine.Reload()

	v := engine.Evaluate("com.apple.safari", "US")
	if v.Action != ActionAllow {
		t.Errorf("expected ALLOW for non-denied country, got %s", v.Action)
	}
}

func TestEvaluateAllowOnly_AllowsMatchingCountry(t *testing.T) {
	engine := setupTestEngine(t)
	engine.SetEnforcement(true)

	engine.store.CreateRule(&Rule{
		AppIdentifier: "com.apple.safari",
		Mode:          ModeAllowOnly,
		Countries:     []string{"US", "DE"},
		Priority:      10,
		Enabled:       true,
	})
	engine.Reload()

	v := engine.Evaluate("com.apple.safari", "US")
	if v.Action != ActionAllow {
		t.Errorf("expected ALLOW for allowed country, got %s", v.Action)
	}
}

func TestEvaluateAllowOnly_BlocksNonMatchingCountry(t *testing.T) {
	engine := setupTestEngine(t)
	engine.SetEnforcement(true)

	engine.store.CreateRule(&Rule{
		AppIdentifier: "com.apple.safari",
		Mode:          ModeAllowOnly,
		Countries:     []string{"US", "DE"},
		Priority:      10,
		Enabled:       true,
	})
	engine.Reload()

	v := engine.Evaluate("com.apple.safari", "IR")
	if v.Action != ActionDrop {
		t.Errorf("expected DROP for non-allowed country, got %s", v.Action)
	}
}

func TestEvaluatePriorityOrdering(t *testing.T) {
	engine := setupTestEngine(t)
	engine.SetEnforcement(true)

	// Lower priority number = higher priority (wins)
	engine.store.CreateRule(&Rule{
		AppIdentifier: "com.apple.safari",
		Mode:          ModeAllowOnly,
		Countries:     []string{"US"},
		Priority:      5, // Higher priority
		Enabled:       true,
	})
	engine.store.CreateRule(&Rule{
		AppIdentifier: "com.apple.safari",
		Mode:          ModeDenyList,
		Countries:     []string{"US"},
		Priority:      10, // Lower priority
		Enabled:       true,
	})
	engine.Reload()

	// AllowOnly with priority 5 should win: US is in allow list, so ALLOW
	v := engine.Evaluate("com.apple.safari", "US")
	if v.Action != ActionAllow {
		t.Errorf("expected ALLOW from higher priority rule, got %s", v.Action)
	}
}

func TestEvaluateWildcardApp(t *testing.T) {
	engine := setupTestEngine(t)
	engine.SetEnforcement(true)

	engine.store.CreateRule(&Rule{
		AppIdentifier: "*",
		Mode:          ModeDenyList,
		Countries:     []string{"IR"},
		Priority:      100,
		Enabled:       true,
	})
	engine.Reload()

	v := engine.Evaluate("com.example.anyapp", "IR")
	if v.Action != ActionDrop {
		t.Errorf("expected DROP for wildcard match, got %s", v.Action)
	}
}

func TestEvaluateExactAppOverWildcard(t *testing.T) {
	engine := setupTestEngine(t)
	engine.SetEnforcement(true)

	// Exact match with higher priority
	engine.store.CreateRule(&Rule{
		AppIdentifier: "com.apple.safari",
		Mode:          ModeAllowOnly,
		Countries:     []string{"IR"},
		Priority:      5,
		Enabled:       true,
	})
	// Wildcard with lower priority
	engine.store.CreateRule(&Rule{
		AppIdentifier: "*",
		Mode:          ModeDenyList,
		Countries:     []string{"IR"},
		Priority:      100,
		Enabled:       true,
	})
	engine.Reload()

	v := engine.Evaluate("com.apple.safari", "IR")
	if v.Action != ActionAllow {
		t.Errorf("expected ALLOW from exact app match, got %s", v.Action)
	}
}

func TestEvaluateGlobalDefault(t *testing.T) {
	engine := setupTestEngine(t)
	engine.SetEnforcement(true)

	// No rules match
	v := engine.Evaluate("com.unknown.app", "US")
	if v.Action != ActionAllow {
		t.Errorf("expected ALLOW as global default, got %s", v.Action)
	}

	// Change global default
	engine.SetGlobalDefault(ActionDrop)
	v = engine.Evaluate("com.unknown.app", "US")
	if v.Action != ActionDrop {
		t.Errorf("expected DROP after changing global default, got %s", v.Action)
	}
}

func TestEvaluateDisabledRule(t *testing.T) {
	engine := setupTestEngine(t)
	engine.SetEnforcement(true)

	engine.store.CreateRule(&Rule{
		AppIdentifier: "*",
		Mode:          ModeDenyList,
		Countries:     []string{"IR"},
		Priority:      10,
		Enabled:       false, // Disabled
	})
	engine.Reload()

	v := engine.Evaluate("com.apple.safari", "IR")
	if v.Action != ActionAllow {
		t.Errorf("expected ALLOW (disabled rule should be skipped), got %s", v.Action)
	}
}

func TestEvaluateEmptyCountries(t *testing.T) {
	engine := setupTestEngine(t)
	engine.SetEnforcement(true)

	engine.store.CreateRule(&Rule{
		AppIdentifier: "com.apple.safari",
		Mode:          ModeDenyList,
		Countries:     []string{}, // Empty list
		Priority:      10,
		Enabled:       true,
	})
	engine.Reload()

	// Empty deny list means nothing is blocked
	v := engine.Evaluate("com.apple.safari", "IR")
	if v.Action != ActionAllow {
		t.Errorf("expected ALLOW (empty deny list), got %s", v.Action)
	}
}

func TestExportRuleSet(t *testing.T) {
	engine := setupTestEngine(t)
	engine.SetEnforcement(true)

	engine.store.CreateRule(&Rule{
		AppIdentifier: "com.apple.safari",
		Mode:          ModeDenyList,
		Countries:     []string{"IR"},
		Priority:      10,
		Enabled:       true,
	})
	engine.Reload()

	dir := t.TempDir()
	path := filepath.Join(dir, "rules.json")

	if err := engine.ExportRuleSet(path); err != nil {
		t.Fatalf("ExportRuleSet failed: %v", err)
	}

	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("failed to read exported file: %v", err)
	}

	if len(data) == 0 {
		t.Error("exported file is empty")
	}
}

func TestCreateUpdateDeleteRule(t *testing.T) {
	engine := setupTestEngine(t)

	rule := &Rule{
		AppIdentifier: "com.test.app",
		Mode:          ModeDenyList,
		Countries:     []string{"CN"},
		Priority:      50,
		Enabled:       true,
	}

	if err := engine.CreateRule(rule); err != nil {
		t.Fatalf("CreateRule failed: %v", err)
	}
	if rule.ID == "" {
		t.Error("expected ID to be set after create")
	}

	rules := engine.Rules()
	if len(rules) != 1 {
		t.Fatalf("expected 1 rule, got %d", len(rules))
	}
	if rules[0].AppIdentifier != "com.test.app" {
		t.Errorf("unexpected app: %s", rules[0].AppIdentifier)
	}

	// Update
	rule.Countries = []string{"CN", "RU"}
	if err := engine.UpdateRule(rule); err != nil {
		t.Fatalf("UpdateRule failed: %v", err)
	}

	rules = engine.Rules()
	if len(rules[0].Countries) != 2 {
		t.Errorf("expected 2 countries after update, got %d", len(rules[0].Countries))
	}

	// Delete
	if err := engine.DeleteRule(rule.ID); err != nil {
		t.Fatalf("DeleteRule failed: %v", err)
	}

	rules = engine.Rules()
	if len(rules) != 0 {
		t.Errorf("expected 0 rules after delete, got %d", len(rules))
	}
}
