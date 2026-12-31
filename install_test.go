package main

import (
	"bytes"
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestInstallRoundTrip(t *testing.T) {
	r := hookFixture(t)
	r.store = newStore(filepath.Join(r.home, "O'Brien 中文 空间"))
	if e := os.MkdirAll(r.wb, 0700); e != nil {
		t.Fatal(e)
	}
	file := filepath.Join(r.wb, "settings.json")
	data := []byte(`{"keep":9007199254740993,"hooks":{"Stop":[{"matcher":".*","hooks":[{"type":"command","command":"other-tool"}]}],"Notification":[]}}`)
	if e := os.WriteFile(file, data, 0600); e != nil {
		t.Fatal(e)
	}
	before, _, _ := r.settings()
	for range 2 {
		if e := r.configure(true); e != nil {
			t.Fatal(e)
		}
	}
	if b, e := r.installed(); !b || e != nil {
		t.Fatal("not installed", e)
	}
	if !bytes.Equal(data, []byte(r.file(file+".relay-backup"))) {
		t.Fatal("backup differs")
	}
	for _, ev := range events {
		if strings.Count(r.file(file), "hook "+ev) != 1 {
			t.Fatal("duplicate or missing event")
		}
	}
	if e := r.configure(false); e != nil {
		t.Fatal(e)
	}
	if b, e := r.installed(); b || e != nil || r.enabled() {
		t.Fatal("did not disable", e)
	}
	after, _, _ := r.settings()
	if !reflect.DeepEqual(before, after) {
		t.Errorf("changed existing settings %v => %v", before, after)
	}
}
func TestPreserveInvalidSettings(t *testing.T) {
	r := hookFixture(t)
	if e := os.Mkdir(r.wb, 0700); e != nil {
		t.Fatal(e)
	}
	f := filepath.Join(r.wb, "settings.json")
	for _, v := range []string{"{broken", "null", "[]", `{"hooks":42}`, `{"hooks":{"Stop":{}}}`, `{"a":1,"a":2}`} {
		if e := os.WriteFile(f, []byte(v), 0600); e != nil {
			t.Fatal(e)
		}
		if err := r.configure(true); err == nil || r.file(f) != v {
			t.Errorf("setting was not protected %q", v)
		}
	}
}
func TestShellPaths(t *testing.T) {
	for _, p := range []string{`C:\Users\My Documents\bin\abc.exe`, `C:\Users\小王\bin\abc.exe`, `C:\Users\O'Brien\bin\abc.exe`} {
		v, e := command(p, "Stop", "windows")
		if e != nil || !strings.Contains(v, "/bin/abc.exe") || strings.Contains(v, "\\") || !strings.Contains(v, " hook Stop") {
			t.Fatal(p, v, e)
		}
	}
	if _, e := command("C:/Users/xx$xx/bin.exe", "Stop", "windows"); e == nil {
		t.Fatal("unsafe expansion")
	}
	if _, e := command("/path\nx", "Stop", "darwin"); e == nil {
		t.Fatal("bad path")
	}
}
func TestControlAPI(t *testing.T) {
	r := hookFixture(t)
	u := &localUI{store: r.store, host: "127.0.0.1:51234", secret: "test-only"}
	addr := "http://" + u.host
	run := func(origin, secret, action string, required int) string {
		t.Helper()
		req := httptest.NewRequest("POST", addr+"/api", strings.NewReader(action))
		req.Header.Set("Origin", origin)
		req.Header.Set("X-Relay-Key", secret)
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		u.ServeHTTP(rec, req)
		if rec.Code != required {
			t.Fatalf("got %d: %s", rec.Code, rec.Body.String())
		}
		return rec.Body.String()
	}
	for _, x := range [][2]string{{addr, "bad"}, {"https://other.invalid", u.secret}, {"", u.secret}} {
		run(x[0], x[1], `{"action":"install"}`, 403)
	}
	if r.enabled() {
		t.Fatal("no action expected")
	}
	run(addr, u.secret, `{"action":"open","project":"..","session":"../"}`, 400)
	run(addr, u.secret, `{"action":"detail","project":"invalid"}`, 400)
	run(addr, u.secret, `{"action":"install"}`, 200)
	r.ask(r.one, "id", "保存进度")
	r.send(r.one, "id", "Stop", callbackData{"last_assistant_message": "已整理。"})
	var state snapshot
	if e := json.Unmarshal([]byte(run(addr, u.secret, `{"action":"state"}`, 200)), &state); e != nil || !state.Installed || len(state.Projects) != 1 || state.LastEvent == "" {
		t.Fatal("invalid dashboard data", state, e)
	}
	p := state.Projects[0]
	params := `,"project":"` + p.ID + `","session":"` + p.Sessions[0].ID + `"}`
	run(addr, u.secret, `{"action":"note","note":"备用进度"`+params, 200)
	run(addr, u.secret, `{"action":"uninstall"}`, 200)
	body := run(addr, u.secret, `{"action":"detail"`+params, 200)
	if !strings.Contains(body, "备用进度") || !strings.Contains(body, "已整理。") || r.enabled() {
		t.Fatal("archive after disable", body)
	}
}

func TestPartialConfigurationStillOffersDisable(t *testing.T) {
	r := hookFixture(t)
	if e := r.configure(true); e != nil {
		t.Fatal(e)
	}
	conf, _, _ := r.settings()
	delete(conf["hooks"].(map[string]any), "PostToolUse")
	if e := put(filepath.Join(r.wb, "settings.json"), conf); e != nil {
		t.Fatal(e)
	}
	st := r.state()
	if !st.Installed || st.LastError == "" {
		t.Fatal("not shown as partially active")
	}
	if e := r.configure(false); e != nil || r.enabled() {
		t.Fatal("partly configured recorder remained active")
	}
}
func TestFailedPromptNotHiddenByStop(t *testing.T) {
	r := hookFixture(t)
	r.ask(r.one, "t", "<system-reminder>not a query")
	r.send(r.one, "t", "Stop", callbackData{"last_assistant_message": "not a reply"})
	st := r.state()
	if st.LastError == "" || len(st.Projects) > 0 {
		t.Fatal("missing failed prompt signal")
	}
}
