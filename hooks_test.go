package main

import (
	"bytes"
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
)

// Use only the JSON hook interface for ingestion. Reopen the archive on each
// callback, just as separate WorkBuddy subprocesses would on a real machine.
type relayFixture struct {
	*testing.T
	store
	one, two string
}

func hookFixture(t *testing.T) relayFixture {
	t.Helper()
	home, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	r := relayFixture{t, newStore(home), filepath.Join(home, "甲 空间", "测试"), filepath.Join(home, "乙 空间", "测试")}
	for _, path := range []string{r.one, r.two} {
		if err := os.MkdirAll(path, 0700); err != nil {
			t.Fatal(err)
		}
	}
	return r
}

type callbackData map[string]any

func (r relayFixture) send(cwd, id, name string, fields callbackData) string {
	r.Helper()
	data := callbackData{"cwd": cwd, "session_id": id, "hook_event_name": name}
	for k, v := range fields {
		data[k] = v
	}
	raw, err := json.Marshal(data)
	if err != nil {
		r.Fatal(err)
	}
	var out bytes.Buffer
	newStore(r.home).hook(name, bytes.NewReader(raw), &out)
	if out.Len() == 0 {
		return ""
	}
	var reply struct {
		Continue bool `json:"continue"`
		Hook     struct {
			Name    string `json:"hookEventName"`
			Context string `json:"additionalContext"`
		} `json:"hookSpecificOutput"`
	}
	if err := json.Unmarshal(out.Bytes(), &reply); err != nil || !reply.Continue || name != "UserPromptSubmit" || reply.Hook.Name != name || reply.Hook.Context == "" {
		r.Fatalf("unexpected hook output for %s: %q (%v)", name, out.String(), err)
	}
	return reply.Hook.Context
}

func (r relayFixture) ask(cwd, id, prompt string) string {
	r.Helper()
	return r.send(cwd, id, "UserPromptSubmit", callbackData{"prompt": prompt})
}

func (r relayFixture) latest(cwd string) (thread, string) {
	r.Helper()
	ps, err := r.projects()
	if err != nil {
		r.Fatal(err)
	}
	for _, p := range ps {
		if p.Path != cwd {
			continue
		}
		if len(p.Sessions) == 0 {
			r.Fatalf("no sessions for %q", cwd)
		}
		sid := p.Sessions[0].ID
		th, err := r.load(p.ID, sid)
		if err != nil {
			r.Fatal(err)
		}
		return th, filepath.Join(r.root, "archive", p.ID, sid)
	}
	r.Fatalf("project %q missing in %+v", cwd, ps)
	return thread{}, ""
}

func (r relayFixture) file(path string) string {
	r.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		r.Fatal(err)
	}
	return string(b)
}

func (r relayFixture) requireText(s string, wants ...string) {
	r.Helper()
	for _, want := range wants {
		if !strings.Contains(s, want) {
			r.Fatalf("missing %q in %q", want, s)
		}
	}
}

func (r relayFixture) privateArchive() {
	r.Helper()
	err := filepath.WalkDir(r.root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		i, err := d.Info()
		if err != nil {
			return err
		}
		if runtime.GOOS != "windows" && i.Mode().Perm()&0077 != 0 {
			r.Errorf("non-private mode %s on %s", i.Mode(), path)
		}
		if !d.IsDir() && strings.Contains(r.file(path), "DO_NOT_KEEP") {
			r.Errorf("private data in %s", path)
		}
		return nil
	})
	if err != nil {
		r.Fatal(err)
	}
}

func TestRelayHookArchiveAndRedelivery(t *testing.T) {
	r := hookFixture(t)
	const id = "DO_NOT_KEEP-session-id"
	prompt := callbackData{"generation_id": "DO_NOT_KEEP-generation-1", "prompt": "<system>DO_NOT_KEEP</system><user_query>复核日报 password=DO_NOT_KEEP</user_query>"}
	for range 2 {
		if ctx := r.send(r.one, id, "UserPromptSubmit", prompt); ctx != "" {
			t.Fatal(ctx)
		}
		r.send(r.one, id, "PostToolUse", callbackData{"tool_name": "Edit", "tool_input": callbackData{"file_path": "DO_NOT_KEEP/日报.md", "content": "DO_NOT_KEEP"}, "tool_response": callbackData{"success": true, "text": "DO_NOT_KEEP"}})
	}
	r.send(r.one, id, "PostToolUse", callbackData{"tool_name": "Write", "tool_input": callbackData{"path": "DO_NOT_KEEP.md"}, "tool_response": callbackData{"success": false}})
	r.send(r.one, id, "PostToolUse", callbackData{"tool_name": "Read", "tool_input": callbackData{"path": "DO_NOT_KEEP.md"}})
	stop := callbackData{"generation_id": "DO_NOT_KEEP-generation-1", "last_assistant_message": callbackData{"role": "assistant", "content": []callbackData{
		{"type": "thinking", "text": "DO_NOT_KEEP"}, {"type": "tool_use", "text": "DO_NOT_KEEP"},
		{"type": "text", "role": "system", "text": "DO_NOT_KEEP"}, {"type": "text", "role": "tool", "text": "DO_NOT_KEEP"},
		{"type": "text", "text": "完成日报。"}, {"type": "output_text", "text": "待复核。"},
	}}}
	for range 2 {
		r.send(r.one, id, "Stop", stop)
	}
	r.send(r.one, id, "UserPromptSubmit", prompt)
	th, dir := r.latest(r.one)
	if th.Pending || th.Count != 2 || len(th.Messages) != 2 || th.Messages[0].Role != "user" || th.Messages[1].Role != "assistant" || len(th.Files) != 1 || th.Files[0] != "日报.md" {
		t.Fatalf("bad replay: %+v", th)
	}
	r.requireText(r.file(filepath.Join(dir, "对话记录.md")), "复核日报", "[已隐藏]", "完成日报。", "待复核。")
	r.requireText(r.file(filepath.Join(dir, "工作进度.md")), "复核日报", "日报.md", "完成日报。")
	if err := r.note(filepath.Base(filepath.Dir(dir)), th.ID, "检查附表，验证码：DO_NOT_KEEP"); err != nil {
		t.Fatal(err)
	}
	r.requireText(r.file(filepath.Join(dir, "工作进度.md")), "检查附表", "验证码：[已隐藏]")
	if got, err := os.ReadDir(r.one); err != nil || len(got) != 0 {
		t.Fatalf("expected unchanged project: %v %v", got, err)
	}
	r.privateArchive()
}

func TestRelayHookConcurrentEditEvents(t *testing.T) {
	r := hookFixture(t)
	r.ask(r.one, "id", "生成草稿")
	var wg sync.WaitGroup
	for _, name := range []string{"甲.md", "乙.md", "丙.md", "甲.md", "乙.md", "丙.md"} {
		raw, err := json.Marshal(callbackData{
			"session_id": "id", "cwd": r.one, "hook_event_name": "PostToolUse", "tool_name": "Write",
			"tool_input": callbackData{"file_path": name},
		})
		if err != nil {
			t.Fatal(err)
		}
		wg.Go(func() {
			var out bytes.Buffer
			newStore(r.home).hook("PostToolUse", bytes.NewReader(raw), &out)
			if out.Len() != 0 {
				t.Errorf("unexpected tool output %q", out.String())
			}
		})
	}
	wg.Wait()
	r.send(r.one, "id", "Stop", callbackData{"last_assistant_message": "草稿已生成"})
	th, _ := r.latest(r.one)
	if len(th.Files) != 3 || th.Count != 2 || th.Pending {
		t.Fatalf("lost or duplicated edits: %+v", th)
	}
	r.requireText(th.Progress, "甲.md", "乙.md", "丙.md")
}

func TestRelayHookOnlyExplicitSameProjectResume(t *testing.T) {
	r := hookFixture(t)
	for _, p := range []struct{ cwd, text string }{{r.one, "甲日报"}, {r.two, "乙日报"}} {
		if ctx := r.ask(p.cwd, "same-id", p.text); ctx != "" {
			t.Fatal(ctx)
		}
		r.send(p.cwd, "same-id", "Stop", callbackData{"last_assistant_message": p.text + "已完成"})
	}
	ps, err := r.projects()
	if err != nil || len(ps) != 2 || ps[0].ID == ps[1].ID || ps[0].Name != ps[1].Name {
		t.Fatalf("projects=%+v err=%v", ps, err)
	}
	alias := filepath.Join(r.home, "链接")
	if err := fixtureLink(t, r.one, alias); err != nil {
		t.Fatal(err)
	}
	ctx := r.ask(alias, "new-account-session", "接续上次工作！")
	r.requireText(ctx, "甲日报已完成", "仅供参考")
	if strings.Contains(ctx, "乙日报") {
		t.Fatal("unrelated project in context")
	}
	th, _ := r.latest(r.one)
	if th.Goal != "甲日报" || !strings.Contains(th.Progress, "甲日报已完成") || len(th.Messages) != 1 {
		t.Fatalf("bad handoff: %+v", th)
	}
	for _, prompt := range []string{"普通任务", "解释接续上次工作是什么意思", "继续"} {
		if ctx := r.ask(r.two, "unrelated", prompt); ctx != "" {
			t.Fatalf("injected prior content for %q: %s", prompt, ctx)
		}
	}
}

func TestRelayHookPendingCanResume(t *testing.T) {
	r := hookFixture(t)
	for range 2 {
		r.ask(r.one, "pending", "本轮尚未完成")
	}
	r.send(r.one, "pending", "PostToolUse", callbackData{"tool_name": "write_file", "tool_input": callbackData{"path": "草稿.md"}})
	r.send(r.one, "pending", "Stop", nil)
	th, dir := r.latest(r.one)
	if !th.Pending || th.Count != 1 {
		t.Fatalf("pending lost: %+v", th)
	}
	r.requireText(r.file(filepath.Join(dir, "工作进度.md")), "本轮尚未完成", "草稿.md", "没有收到")
	ctx := r.ask(r.one, "another", "恢复上次进度")
	r.requireText(ctx, "本轮尚未完成", "草稿.md", "没有收到")
}

func TestRelayHookDelayedGeneration(t *testing.T) {
	r := hookFixture(t)
	for _, g := range []string{"first", "second"} {
		r.send(r.one, "id", "UserPromptSubmit", callbackData{"generation_id": g, "prompt": g})
	}
	r.send(r.one, "id", "PostToolUse", callbackData{"generation_id": "first", "tool_name": "Edit", "tool_input": callbackData{"path": "DO_NOT_KEEP.md"}})
	r.send(r.one, "id", "Stop", callbackData{"generation_id": "first", "last_assistant_message": "DO_NOT_KEEP"})
	r.send(r.one, "id", "Stop", callbackData{"generation_id": "second", "last_assistant_message": "最终回复"})
	th, _ := r.latest(r.one)
	if th.Pending || th.Count != 3 || th.Messages[2].Text != "最终回复" || len(th.Files) != 0 {
		t.Fatalf("delayed hook disrupted current turn: %+v", th)
	}
	r.privateArchive()
}

func TestRelayHookRejectsUnrelatedMessages(t *testing.T) {
	r := hookFixture(t)
	r.ask(r.one, "id", "有效提问")
	r.send(r.two, "id", "Stop", callbackData{"last_assistant_message": "DO_NOT_KEEP"})
	r.send(r.one, "id", "Stop", callbackData{"agent_id": "worker", "agent_type": "helper", "last_assistant_message": "DO_NOT_KEEP"})
	for _, role := range []string{"system", "tool"} {
		msg := callbackData{"type": "message", "role": role, "content": "DO_NOT_KEEP"}
		r.send(r.one, "id", "Stop", callbackData{"last_assistant_message": msg})
		r.send(r.one, "untrusted", "UserPromptSubmit", callbackData{"prompt": msg})
	}
	r.send(r.one, "id", "Stop", callbackData{"last_assistant_message": "有效回答"})
	th, _ := r.latest(r.one)
	if th.Count != 2 || th.Messages[1].Text != "有效回答" {
		t.Fatalf("replaced valid reply: %+v", th)
	}
	r.privateArchive()
}

func TestRelayHookTranscriptFallback(t *testing.T) {
	for _, mode := range []string{"matched", "outside", "linked-file", "linked-dir", "other-session", "other-prompt", "later-turn"} {
		t.Run(mode, func(t *testing.T) {
			r := hookFixture(t)
			r.ask(r.one, "test-id", "本次请求")
			base := filepath.Join(r.wb, "projects")
			if err := os.MkdirAll(base, 0700); err != nil {
				t.Fatal(err)
			}
			dir := filepath.Join(base, "test-path")
			if mode == "linked-dir" {
				if err := fixtureLink(t, r.two, dir); err != nil {
					t.Fatal(err)
				}
			} else if err := os.Mkdir(dir, 0700); err != nil {
				t.Fatal(err)
			}
			path := filepath.Join(dir, "test-id.jsonl")
			if mode == "outside" {
				path = filepath.Join(r.two, "test-id.jsonl")
			}
			if mode == "other-session" {
				path = filepath.Join(dir, "other-id.jsonl")
			}
			content := `{"message":{"role":"user","content":"本次请求"}}
{"message":{"role":"assistant","content":[{"type":"thinking","text":"DO_NOT_KEEP"},{"type":"text","text":"文本回复"}]}}
`
			if mode == "other-prompt" {
				content = strings.ReplaceAll(content, "本次请求", "其他请求")
			}
			if mode == "later-turn" {
				content += `{"message":{"role":"user","content":"其他请求"}}`
			}
			if mode == "linked-file" {
				if err := fixtureLink(t, filepath.Join(r.two, "test-id.jsonl"), path); err != nil {
					t.Fatal(err)
				}
			}
			if err := os.WriteFile(path, []byte(content), 0600); err != nil {
				t.Fatal(err)
			}
			r.send(r.one, "test-id", "Stop", callbackData{"transcript_path": path})
			th, _ := r.latest(r.one)
			if mode == "matched" {
				if th.Pending || th.Count != 2 || th.Messages[1].Text != "文本回复" {
					t.Fatalf("valid fallback failed: %+v", th)
				}
			} else if !th.Pending || th.Count != 1 {
				t.Fatalf("accepted wrong fallback: %+v", th)
			}
			r.privateArchive()
		})
	}
}

func TestRelayHookArchiveBoundary(t *testing.T) {
	r := hookFixture(t)
	if err := os.MkdirAll(r.root, 0700); err != nil {
		t.Fatal(err)
	}
	if err := fixtureLink(t, r.two, filepath.Join(r.root, "archive")); err != nil {
		t.Fatal(err)
	}
	r.ask(r.one, "../../malformed", "不应写入外部目录")
	if entries, err := os.ReadDir(r.two); err != nil || len(entries) != 0 {
		t.Fatalf("escaped archive: %v %v", entries, err)
	}
	if _, err := r.load("..", "../bad"); err == nil {
		t.Fatal("unsafe identifier accepted")
	}
	if err := r.note("..", "../bad", "test"); err == nil {
		t.Fatal("unsafe note identifier accepted")
	}
}

func fixtureLink(t *testing.T, source, link string) error {
	t.Helper()
	err := os.Symlink(source, link)
	if err != nil && runtime.GOOS == "windows" {
		t.Skipf("Windows symlink not available in this environment: %v", err)
	}
	return err
}
