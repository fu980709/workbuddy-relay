package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func fixtureRelease(t *testing.T) (store, string, []byte) {
	t.Helper()
	s := newStore(filepath.Join(t.TempDir(), "用户 O'Brien"))
	if err := os.MkdirAll(s.root, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(s.wb, 0700); err != nil {
		t.Fatal(err)
	}
	settings := filepath.Join(s.wb, "settings.json")
	hooks := map[string]any{"Notification": []any{map[string]any{"hooks": []any{map[string]any{"type": "command", "command": "desktop-notify"}}}}}
	for _, ev := range events {
		path := filepath.Join(s.root, "bin", "relay-1.0.0")
		if runtime.GOOS == "windows" {
			path += ".exe"
		}
		cmd, err := command(path, ev, runtime.GOOS)
		if err != nil {
			t.Fatal(err)
		}
		cmdOld := map[string]any{"type": "command", "command": cmd, "timeout": 10}
		// An obsolete hook can be grouped with other handlers or duplicated.
		hooks[ev] = []any{
			map[string]any{"hooks": []any{cmdOld}},
			map[string]any{"matcher": "keep", "hooks": []any{
				cmdOld, map[string]any{"type": "command", "command": cmd + " custom"},
				map[string]any{"type": "command", "command": strings.Replace(cmd, "relay-1.0.0", "relay-1.0.99", 1)},
				map[string]any{"type": "prompt", "command": cmd},
			}},
		}
	}
	orig, err := json.Marshal(map[string]any{"hooks": hooks, "note": "保持原样", "id": json.Number("9007199254740993017")})
	if err != nil {
		t.Fatal(err)
	}
	orig = append([]byte{0xef, 0xbb, 0xbf}, orig...)
	if err = os.WriteFile(settings, orig, 0600); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(s.root, "enabled"), []byte("1.0.0"), 0600); err != nil {
		t.Fatal(err)
	}
	return s, settings, orig
}

func requireOwnedHooks(t *testing.T, s store, active bool) {
	t.Helper()
	conf, _, err := s.settings()
	if err != nil {
		t.Fatal(err)
	}
	hooks := conf["hooks"].(map[string]any)
	if conf["note"] != "保持原样" || conf["id"] != json.Number("9007199254740993017") || hooks["Notification"] == nil {
		t.Fatal("non-relay settings changed")
	}
	for _, ev := range events {
		groups := hooks[ev].([]any)
		n := 1
		if active {
			n++
		}
		if len(groups) != n {
			t.Fatalf("%s: unexpected groups: %v", ev, groups)
		}
		other := groups[0].(map[string]any)
		handlers := other["hooks"].([]any)
		if other["matcher"] != "keep" || len(handlers) != 3 || !strings.HasSuffix(handlers[0].(map[string]any)["command"].(string), " custom") ||
			!strings.Contains(handlers[1].(map[string]any)["command"].(string), "relay-1.0.99") ||
			handlers[2].(map[string]any)["type"] != "prompt" {
			t.Fatal("other handlers changed", handlers)
		}
		if active {
			ours := groups[1].(map[string]any)["hooks"].([]any)
			want, _ := command(s.exePath(), ev, runtime.GOOS)
			if len(ours) != 1 || ours[0].(map[string]any)["command"] != want {
				t.Fatal("wrong release", ours)
			}
		}
	}
}

func TestUpgradeFrom100AndDisable(t *testing.T) {
	s, settings, orig := fixtureRelease(t)
	if s.enabled() || !s.upgradeAvailable() {
		t.Fatal("old release not detected")
	}
	if ok, err := s.installed(); ok || err != nil {
		t.Fatal("reported current installation", ok, err)
	}
	if err := s.configure(true); err != nil {
		t.Fatal(err)
	}
	if ok, err := s.installed(); err != nil || !ok || s.upgradeAvailable() || !s.enabled() {
		t.Fatal("upgrade incomplete", ok, err)
	}
	requireOwnedHooks(t, s, true)
	if err := s.configure(true); err != nil {
		t.Fatal(err)
	}
	requireOwnedHooks(t, s, true)
	backup, err := os.ReadFile(settings + ".relay-backup")
	if err != nil || !bytes.Equal(backup, orig) {
		t.Fatal("original backup not retained", err)
	}
	if err := s.configure(false); err != nil {
		t.Fatal(err)
	}
	if s.enabled() || s.upgradeAvailable() {
		t.Fatal("active after disable")
	}
	requireOwnedHooks(t, s, false)
}
func TestDisableOldReleaseDirectly(t *testing.T) {
	s, _, _ := fixtureRelease(t)
	if err := s.configure(false); err != nil {
		t.Fatal(err)
	}
	if s.upgradeAvailable() || s.enabled() {
		t.Fatal("old release still active")
	}
	requireOwnedHooks(t, s, false)
}
func TestUpgradeFailureKeepsPreviousRelease(t *testing.T) {
	s, settings, orig := fixtureRelease(t)
	if err := os.Mkdir(settings+".relay-backup", 0700); err != nil {
		t.Fatal(err)
	}
	if err := s.configure(true); err == nil {
		t.Fatal("backup failure not reported")
	}
	if !s.upgradeAvailable() || s.enabled() {
		t.Fatal("marker changed on failure")
	}
	if b, err := os.ReadFile(settings); err != nil || !bytes.Equal(b, orig) {
		t.Fatal("settings changed on failure", err)
	}
}
func TestUnrecognizedReleaseUntouched(t *testing.T) {
	s, f, orig := fixtureRelease(t)
	marker := filepath.Join(s.root, "enabled")
	if err := os.WriteFile(marker, []byte("1.0.99"), 0600); err != nil {
		t.Fatal(err)
	}
	if s.enabled() || s.upgradeAvailable() {
		t.Fatal("unknown release treated as owned")
	}
	for _, install := range []bool{true, false} {
		if err := s.configure(install); !errors.Is(err, unknownRelease) {
			t.Fatal("unexpected version", err)
		}
		if b, _ := os.ReadFile(marker); string(b) != "1.0.99" {
			t.Fatal("marker overwritten")
		}
		if b, _ := os.ReadFile(f); !bytes.Equal(b, orig) {
			t.Fatal("settings overwritten")
		}
	}
}
func TestDisableNoOpRetainsRawSettings(t *testing.T) {
	s := newStore(t.TempDir())
	if err := os.Mkdir(s.wb, 0700); err != nil {
		t.Fatal(err)
	}
	f := filepath.Join(s.wb, "settings.json")
	for _, raw := range []string{`{"hooks":{},"editor":{"name":"a"}}`, `{"hooks":{"Stop":[]}}`, `{ "workspace": "test" }`} {
		if err := os.WriteFile(f, []byte(raw), 0600); err != nil {
			t.Fatal(err)
		}
		if err := s.configure(false); err != nil {
			t.Fatal(err)
		}
		if b, _ := os.ReadFile(f); string(b) != raw {
			t.Fatalf("unexpected rewrite %q", string(b))
		}
		if _, err := os.Stat(f + ".relay-backup"); !os.IsNotExist(err) {
			t.Fatal("unnecessary backup")
		}
	}
}
