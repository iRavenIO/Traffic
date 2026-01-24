package rules

import (
	"database/sql"
	"strings"
	"time"

	"github.com/google/uuid"
	_ "modernc.org/sqlite"
)

// Store provides persistent storage for rules using SQLite.
type Store struct {
	db *sql.DB
}

const schema = `
CREATE TABLE IF NOT EXISTS rules (
	id TEXT PRIMARY KEY,
	app_identifier TEXT NOT NULL,
	app_name TEXT NOT NULL DEFAULT '',
	mode TEXT NOT NULL DEFAULT 'DENY_LIST',
	countries TEXT NOT NULL DEFAULT '',
	priority INTEGER NOT NULL DEFAULT 100,
	enabled INTEGER NOT NULL DEFAULT 1,
	created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
	updated_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE TABLE IF NOT EXISTS settings (
	key TEXT PRIMARY KEY,
	value TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_rules_app ON rules(app_identifier);
CREATE INDEX IF NOT EXISTS idx_rules_priority ON rules(priority);
`

// OpenStore opens or creates a SQLite database for rules.
func OpenStore(path string) (*Store, error) {
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, err
	}

	// Enable WAL mode for better concurrency
	if _, err := db.Exec("PRAGMA journal_mode=WAL"); err != nil {
		db.Close()
		return nil, err
	}

	// Run migrations
	if _, err := db.Exec(schema); err != nil {
		db.Close()
		return nil, err
	}

	return &Store{db: db}, nil
}

// Close closes the database.
func (s *Store) Close() error {
	return s.db.Close()
}

// ListRules returns all rules sorted by priority.
func (s *Store) ListRules() ([]Rule, error) {
	rows, err := s.db.Query(`
		SELECT id, app_identifier, app_name, mode, countries, priority, enabled, created_at, updated_at
		FROM rules ORDER BY priority ASC, created_at ASC
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var rules []Rule
	for rows.Next() {
		var r Rule
		var countries string
		var enabled int
		if err := rows.Scan(&r.ID, &r.AppIdentifier, &r.AppName, &r.Mode, &countries, &r.Priority, &enabled, &r.CreatedAt, &r.UpdatedAt); err != nil {
			return nil, err
		}
		r.Enabled = enabled != 0
		if countries != "" {
			r.Countries = strings.Split(countries, ",")
		}
		rules = append(rules, r)
	}
	return rules, rows.Err()
}

// GetRule returns a single rule by ID.
func (s *Store) GetRule(id string) (*Rule, error) {
	var r Rule
	var countries string
	var enabled int
	err := s.db.QueryRow(`
		SELECT id, app_identifier, app_name, mode, countries, priority, enabled, created_at, updated_at
		FROM rules WHERE id = ?
	`, id).Scan(&r.ID, &r.AppIdentifier, &r.AppName, &r.Mode, &countries, &r.Priority, &enabled, &r.CreatedAt, &r.UpdatedAt)
	if err != nil {
		return nil, err
	}
	r.Enabled = enabled != 0
	if countries != "" {
		r.Countries = strings.Split(countries, ",")
	}
	return &r, nil
}

// CreateRule inserts a new rule.
func (s *Store) CreateRule(r *Rule) error {
	if r.ID == "" {
		r.ID = uuid.New().String()
	}
	now := time.Now().UTC()
	r.CreatedAt = now
	r.UpdatedAt = now

	enabled := 0
	if r.Enabled {
		enabled = 1
	}

	_, err := s.db.Exec(`
		INSERT INTO rules (id, app_identifier, app_name, mode, countries, priority, enabled, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
	`, r.ID, r.AppIdentifier, r.AppName, r.Mode, strings.Join(r.Countries, ","), r.Priority, enabled, r.CreatedAt, r.UpdatedAt)
	return err
}

// UpdateRule updates an existing rule.
func (s *Store) UpdateRule(r *Rule) error {
	r.UpdatedAt = time.Now().UTC()
	enabled := 0
	if r.Enabled {
		enabled = 1
	}

	_, err := s.db.Exec(`
		UPDATE rules SET app_identifier=?, app_name=?, mode=?, countries=?, priority=?, enabled=?, updated_at=?
		WHERE id=?
	`, r.AppIdentifier, r.AppName, r.Mode, strings.Join(r.Countries, ","), r.Priority, enabled, r.UpdatedAt, r.ID)
	return err
}

// DeleteRule removes a rule by ID.
func (s *Store) DeleteRule(id string) error {
	_, err := s.db.Exec("DELETE FROM rules WHERE id=?", id)
	return err
}

// GetSetting reads a setting value.
func (s *Store) GetSetting(key string) (string, error) {
	var val string
	err := s.db.QueryRow("SELECT value FROM settings WHERE key=?", key).Scan(&val)
	if err == sql.ErrNoRows {
		return "", nil
	}
	return val, err
}

// SetSetting writes a setting value.
func (s *Store) SetSetting(key, value string) error {
	_, err := s.db.Exec(`
		INSERT INTO settings (key, value) VALUES (?, ?)
		ON CONFLICT(key) DO UPDATE SET value=excluded.value
	`, key, value)
	return err
}
