package store

import (
	"bytes"
	"database/sql"
	_ "embed"
	"encoding/json"
	"errors"
	"time"
)

// Frozen pre-minimal defaults. Keep this migration snapshot independent of
// future defaults: upgrades must preserve what the old installation used.
//
//go:embed legacy-shortcuts.json
var legacyShortcuts []byte

func preserveShortcuts(tx *sql.Tx) error {
	var keys map[string]json.RawMessage
	if err := json.Unmarshal(legacyShortcuts, &keys); err != nil {
		return err
	}
	var raw string
	err := tx.QueryRow(`SELECT value FROM settings WHERE key = 'shortcuts.keys'`).Scan(&raw)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	if err == nil {
		var overrides map[string]json.RawMessage
		readable := json.Unmarshal([]byte(raw), &overrides) == nil
		for _, value := range overrides {
			var combos []string
			if bytes.Equal(bytes.TrimSpace(value), []byte("null")) || json.Unmarshal(value, &combos) != nil {
				readable = false
			}
		}
		if !readable {
			// Rust rejected this entire map in the old session, leaving
			// its legacy defaults active. Preserve that effective table,
			// and retain the unreadable value for recovery, not data loss.
			if _, err := tx.Exec(`INSERT INTO meta (key, value) VALUES ('shortcuts.unreadable-v1', ?)
				ON CONFLICT(key) DO UPDATE SET value = excluded.value`, raw); err != nil {
				return err
			}
			overrides = nil
		}
		for id, value := range overrides {
			keys[id] = value // including explicit empty lists and unknown ids
		}
	}
	value, err := json.Marshal(keys)
	if err != nil {
		return err
	}
	_, err = tx.Exec(`INSERT INTO settings (key, value, updated) VALUES ('shortcuts.keys', ?, ?)
		ON CONFLICT(key) DO UPDATE SET value = excluded.value, updated = excluded.updated`,
		string(value), time.Now().Unix())
	return err
}

// Keep user-defined actions; a keybinding reset isn't deletion of commands
// or scratchpads. Raw fields also preserve attributes added by extensions.
func unboundShortcuts(tx *sql.Tx, key string) (json.RawMessage, error) {
	var raw string
	err := tx.QueryRow(`SELECT value FROM settings WHERE key = ?`, key).Scan(&raw)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return nil, err
	}
	if err == nil {
		var list []map[string]json.RawMessage
		if err := json.Unmarshal([]byte(raw), &list); err != nil {
			return nil, err
		}
		for _, pad := range list {
			if pad == nil {
				return nil, errors.New("unable to reset an unreadable shortcut definition")
			}
			pad["keys"] = json.RawMessage(`[]`)
		}
		if len(list) > 0 {
			return json.Marshal(list)
		}
	}
	return json.RawMessage(`[]`), nil
}

// ResetShortcuts restores the minimal global defaults in one transaction.
// User-defined actions, app-owned shortcuts, gestures and typing settings
// are retained. Publish only after the entire reset has been committed.
func (s *Store) ResetShortcuts() (map[string]json.RawMessage, error) {
	tx, err := s.db.Begin()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	pads, err := unboundShortcuts(tx, "windows.scratchpads")
	if err != nil {
		return nil, err
	}
	custom, err := unboundShortcuts(tx, "shortcuts.custom")
	if err != nil {
		return nil, err
	}
	values := map[string]json.RawMessage{
		"shortcuts.keys":      json.RawMessage(`{}`),
		"shortcuts.custom":    custom,
		"windows.scratchpads": pads,
		"overview.superTap":   json.RawMessage(`false`),
	}
	for key, value := range values {
		if _, err := tx.Exec(`INSERT INTO settings (key, value, updated) VALUES (?, ?, ?)
			ON CONFLICT(key) DO UPDATE SET value = excluded.value, updated = excluded.updated`,
			key, string(value), time.Now().Unix()); err != nil {
			return nil, err
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	for _, key := range Keys(values) {
		s.publish(Change{Key: key, Value: values[key]})
	}
	return values, nil
}
