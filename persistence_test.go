package main

import (
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestNoteUpdatesRejectStaleWindows(t *testing.T) {
	r := hookFixture(t)
	r.ask(r.one, "s", "测试")
	th, d := r.latest(r.one)
	pid := filepath.Base(filepath.Dir(d))
	u := &localUI{store: r.store, host: "127.0.0.1:51234", secret: "only-for-test"}
	addr := "http://" + u.host
	submit := func(note, base string, code int) string {
		t.Helper()
		data, _ := json.Marshal(map[string]string{"action": "note", "project": pid, "session": th.ID, "baseNote": base, "note": note})
		req := httptest.NewRequest("POST", addr+"/api", strings.NewReader(string(data)))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Origin", addr)
		req.Header.Set("X-Relay-Key", u.secret)
		rec := httptest.NewRecorder()
		u.ServeHTTP(rec, req)
		if rec.Code != code {
			t.Fatalf("%d want %d %s", rec.Code, code, rec.Body.String())
		}
		var out map[string]any
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
			t.Fatal(err)
		}
		if code == 200 {
			return out["note"].(string)
		}
		return out["error"].(string)
	}
	orig := submit("原进度，验证码：123456", "", 200)
	if orig != "原进度，验证码：[已隐藏]" {
		t.Fatal(orig)
	}
	r.requireText(submit("覆盖进度", "", 409), "草稿")
	current, _ := r.latest(r.one)
	if current.Note != orig {
		t.Fatal("lost prior note")
	}
	if submit("第二次", orig, 200) != "第二次" {
		t.Fatal("failed to apply a resolved edit")
	}
}
func Test100StoredRouteRemainsReadable(t *testing.T) {
	r := hookFixture(t)
	r.ask(r.one, "work", "原版未完成")
	th, d := r.latest(r.one)
	route := filepath.Join(r.root, "routes", th.ID+".json")
	if e := put(route, filepath.Base(filepath.Dir(d))); e != nil {
		t.Fatal(e)
	}
	r.send("", "work", "Stop", callbackData{"last_assistant_message": "原任务的最后一步"})
	r.requireText(r.ask(r.one, "new", "接续上次工作"), "原任务的最后一步")
}
func TestResolveMissingFolderByGeneration(t *testing.T) {
	r := hookFixture(t)
	for _, path := range []string{r.one, r.two} {
		r.send(path, "id", "UserPromptSubmit", callbackData{"generation_id": path, "prompt": "开始"})
	}
	for _, path := range []string{r.one, r.two} {
		r.send("", "id", "Stop", callbackData{"generation_id": path, "last_assistant_message": path})
		got, _ := r.latest(path)
		if got.Pending || got.Messages[1].Text != path {
			t.Fatal("incorrect destination", got.Messages)
		}
	}
}
func TestNoFolderCannotExposeOtherProject(t *testing.T) {
	r := hookFixture(t)
	t.Setenv("CODEBUDDY_PROJECT_DIR", "")
	t.Chdir(r.one)
	r.ask(r.one, "src", "这条不属于未知目录")
	if c := r.ask("", "other", "接续上次工作"); c != "" {
		t.Fatal(c)
	}
}
func TestNoOverwriteOrphanText(t *testing.T) {
	r := hookFixture(t)
	r.ask(r.one, "old", "需保留的内容")
	_, d := r.latest(r.one)
	if err := os.Rename(filepath.Join(d, "thread.json"), filepath.Join(d, "archived.json")); err != nil {
		t.Fatal(err)
	}
	r.ask(r.one, "old", "新的请求")
	r.requireText(r.file(filepath.Join(d, "对话记录.md")), "需保留的内容")
	if r.state().LastError == "" {
		t.Fatalf("missing thread should be reported")
	}
}
func TestInterruptedThenRepeatHandoff(t *testing.T) {
	r := hookFixture(t)
	r.ask(r.one, "a", "整理日程")
	r.send(r.one, "a", "Stop", callbackData{"last_assistant_message": "已经过审核的三项"})
	r.ask(r.one, "a", "剩余两项待补全")
	for _, id := range []string{"b", "c", "d"} {
		ctx := r.ask(r.one, id, "接续上次工作")
		r.requireText(ctx, "剩余两项待补全", "已经过审核的三项", "没有收到")
	}
}
func TestSameTextWithNewTurnStillRecorded(t *testing.T) {
	r := hookFixture(t)
	for _, gen := range []string{"a", "b"} {
		r.send(r.one, "id", "UserPromptSubmit", callbackData{"prompt": "重新检查", "generation_id": gen})
		r.send(r.one, "id", "Stop", callbackData{"last_assistant_message": "完成", "generation_id": gen})
	}
	th, _ := r.latest(r.one)
	if th.Count != 4 {
		t.Fatalf("same text is not a replay: %v", th.Messages)
	}
}
