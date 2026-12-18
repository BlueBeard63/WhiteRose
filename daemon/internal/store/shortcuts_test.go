package store

import (
	"database/sql"
	"encoding/json"
	"path/filepath"
	"reflect"
	"testing"
)

func TestFreshShortcutDefaultsStayMinimalAcrossReopen(t *testing.T) {
	s, path := open(t)
	for i := 0; i < 2; i++ {
		var keys map[string][]string
		if err := s.GetInto("shortcuts.keys", &keys); err != nil || len(keys) != 0 {
			t.Fatalf("fresh overrides: %v %v", keys, err)
		}
		s.Close()
		var err error
		s, err = Open(path)
		if err != nil {
			t.Fatal(err)
		}
	}
	defer s.Close()
}

func TestUpgradePreservesEffectiveShortcutsExactlyOnce(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.db")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	for _, statement := range schema[:3] {
		if _, err := db.Exec(statement); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := db.Exec(`PRAGMA user_version = 3;
		INSERT INTO settings VALUES ('shortcuts.keys', '{"lock":[],"terminal":["ALT+F2"],"extra":["SUPER+E"]}', 0);
		INSERT INTO settings VALUES ('shortcuts.custom', '[{"id":"custom-a","name":"A","command":"true","keys":["SUPER+F10"]}]', 0);`); err != nil {
		t.Fatal(err)
	}
	db.Close()
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	var keys map[string][]string
	if err := s.GetInto("shortcuts.keys", &keys); err != nil {
		t.Fatal(err)
	}
	for id, want := range map[string][]string{
		"lock": {}, "terminal": {"ALT+F2"}, "extra": {"SUPER+E"}, "close-window": {"SUPER+Q"}, "workspace": {"SUPER+1-9"},
	} {
		if !reflect.DeepEqual(keys[id], want) {
			t.Errorf("%s: %v, want %v", id, keys[id], want)
		}
	}
	custom, _, _ := s.Get("shortcuts.custom")
	if len(custom) == 0 || string(custom) == "[]" {
		t.Fatal("migration removed custom shortcuts")
	}
	if _, err := s.ResetShortcuts(); err != nil {
		t.Fatal(err)
	}
	s.Close()
	s, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	keys = nil
	if err := s.GetInto("shortcuts.keys", &keys); err != nil || len(keys) != 0 {
		t.Fatalf("reopen brought legacy bindings back: %v %v", keys, err)
	}
}

func TestResetShortcutsIsScopedAndPublishedAfterCommit(t *testing.T) {
	s, _ := open(t)
	settings := map[string]any{
		"shortcuts.keys":      map[string][]string{"lock": {}, "terminal": {"ALT+F2"}},
		"shortcuts.custom":    []CustomShortcut{{ID: "custom-a", Name: "A", Command: "true", Keys: []string{"SUPER+F10"}}},
		"windows.scratchpads": []Scratchpad{{ID: "term", Command: "foot", Keys: []string{"SUPER+GRAVE"}, Place: "top", HideOnBlur: true}},
		"overview.superTap":   true,
		"keyboard.repeatRate": 42,
		"files.keys":          map[string]string{"new-tab": "Ctrl+Y"},
	}
	for key, value := range settings {
		if err := s.SetValue(key, value); err != nil {
			t.Fatal(err)
		}
	}
	changes, stop := s.Subscribe()
	defer stop()
	values, err := s.ResetShortcuts()
	if err != nil {
		t.Fatal(err)
	}
	if string(values["shortcuts.keys"]) != "{}" {
		t.Fatal(values)
	}
	for range values {
		c := <-changes
		for key, want := range values {
			got, _, err := s.Get(key)
			if err != nil || string(got) != string(want) {
				t.Fatalf("event %s preceded commit of %s: %s %v", c.Key, key, got, err)
			}
		}
	}
	var pads []Scratchpad
	_ = s.GetInto("windows.scratchpads", &pads)
	if len(pads) != 1 || len(pads[0].Keys) != 0 || pads[0].Command != "foot" || !pads[0].HideOnBlur {
		t.Fatalf("scratchpad definition changed: %+v", pads)
	}
	var custom []CustomShortcut
	_ = s.GetInto("shortcuts.custom", &custom)
	if len(custom) != 1 || len(custom[0].Keys) != 0 || custom[0].Command != "true" {
		t.Fatalf("custom action definition changed: %+v", custom)
	}
	for _, key := range []string{"keyboard.repeatRate", "files.keys"} {
		want, _ := json.Marshal(settings[key])
		got, _, _ := s.Get(key)
		if string(got) != string(want) {
			t.Fatalf("%s changed: %s", key, got)
		}
	}
}

func TestFailedShortcutResetRollsBackAndPublishesNothing(t *testing.T) {
	s, _ := open(t)
	if err := s.Set("shortcuts.keys", json.RawMessage(`{"terminal":["SUPER+RETURN"]}`)); err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.Exec(`CREATE TRIGGER refuse_reset BEFORE INSERT ON settings
		WHEN NEW.key = 'shortcuts.custom' BEGIN SELECT RAISE(ABORT, 'test failure'); END`); err != nil {
		t.Fatal(err)
	}
	changes, stop := s.Subscribe()
	defer stop()
	if _, err := s.ResetShortcuts(); err == nil {
		t.Fatal("reset ignored the write failure")
	}
	got, _, _ := s.Get("shortcuts.keys")
	if string(got) != `{"terminal":["SUPER+RETURN"]}` {
		t.Fatalf("partial reset: %s", got)
	}
	select {
	case c := <-changes:
		t.Fatalf("published a failed reset: %+v", c)
	default:
	}
}

func TestUpgradeRetainsLegacyFallbackForUnreadableOverrides(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.db")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	for _, statement := range schema[:3] {
		if _, err := db.Exec(statement); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := db.Exec(`PRAGMA user_version = 3;
		INSERT INTO settings VALUES ('shortcuts.keys', '{"lock":null,"terminal":["ALT+F2"]}', 0)`); err != nil {
		t.Fatal(err)
	}
	db.Close()
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	var keys map[string][]string
	_ = s.GetInto("shortcuts.keys", &keys)
	if !reflect.DeepEqual(keys["terminal"], []string{"SUPER+RETURN"}) || !reflect.DeepEqual(keys["lock"], []string{"SUPER+L"}) {
		t.Fatalf("old compositor's fallback changed: %v", keys)
	}
	if raw, ok := s.Meta("shortcuts.unreadable-v1"); !ok || raw != `{"lock":null,"terminal":["ALT+F2"]}` {
		t.Fatalf("unreadable user data was discarded: %s %v", raw, ok)
	}
}
