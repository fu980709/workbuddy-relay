package main

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestDelayedPromptReplay(t *testing.T) {
	r := hookFixture(t)
	for _, g := range []string{"a", "b", "a"} {
		r.send(r.one, "s", "UserPromptSubmit", callbackData{"prompt": "问题" + g, "generation_id": g})
		if g == "a" {
			r.send(r.one, "s", "Stop", callbackData{"last_assistant_message": "答复a", "generation_id": "a"})
		}
	}
	r.send(r.one, "s", "Stop", callbackData{"last_assistant_message": "答复b", "generation_id": "b"})
	th, _ := r.latest(r.one)
	if th.Count != 4 || th.Pending || th.Messages[3].Text != "答复b" {
		t.Fatalf("old prompt displaced new reply: %v", th.Messages)
	}
}

func TestSameSessionDifferentWorkspaces(t *testing.T) {
	r := hookFixture(t)
	r.ask(r.one, "shared", "甲任务")
	r.ask(r.two, "shared", "乙任务")
	r.send(r.one, "shared", "Stop", callbackData{"last_assistant_message": "甲任务结果"})
	r.send(r.two, "shared", "Stop", callbackData{"last_assistant_message": "乙任务结果"})
	for _, p := range []struct{ path, want string }{{r.one, "甲任务结果"}, {r.two, "乙任务结果"}} {
		th, _ := r.latest(p.path)
		if th.Pending || len(th.Messages) != 2 || th.Messages[1].Text != p.want {
			t.Errorf("incorrect project: %v", th.Messages)
		}
	}
}

func TestAmbiguousReplyWithoutFolder(t *testing.T) {
	r := hookFixture(t)
	r.ask(r.one, "shared", "甲任务")
	r.ask(r.two, "shared", "乙任务")
	r.send("", "shared", "Stop", callbackData{"last_assistant_message": "未标注的回复"})
	for _, p := range []string{r.one, r.two} {
		th, _ := r.latest(p)
		if !th.Pending || th.Count != 1 {
			t.Errorf("misassigned ambiguous reply: %v", th.Messages)
		}
	}
}

func TestRepeatedHandoffKeepsInstructions(t *testing.T) {
	r := hookFixture(t)
	r.ask(r.one, "a", "年报汇总")
	r.send(r.one, "a", "Stop", callbackData{"last_assistant_message": "开始整理。"})
	r.ask(r.one, "a", "下一步核对差异明细")
	r.send(r.one, "a", "PostToolUse", callbackData{"tool_name": "Write", "tool_input": callbackData{"file_path": "核对表.csv"}})
	r.send(r.one, "a", "Stop", callbackData{"last_assistant_message": "还剩三条待核实"})
	th, d := r.latest(r.one)
	if e := r.note(filepath.Base(filepath.Dir(d)), th.ID, "确认后再发布"); e != nil {
		t.Fatal(e)
	}
	for _, id := range []string{"b", "c", "d", "e"} {
		ctx := r.ask(r.one, id, "接续上次工作")
		for _, want := range []string{"年报汇总", "核对表.csv", "确认后再发布", "下一步核对差异明细", "还剩三条待核实"} {
			if !strings.Contains(ctx, want) {
				t.Errorf("handoff %s lost %s", id, want)
			}
		}
		if len([]rune(ctx)) > 9000 {
			t.Fatal("runaway history")
		}
		r.send(r.one, id, "Stop", callbackData{"last_assistant_message": "好的。"})
	}
}

func TestRecentEditedFilesRefreshOrder(t *testing.T) {
	r := hookFixture(t)
	r.ask(r.one, "s", "新建表格")
	for _, i := range []int{0, 1, 2, 3, 4, 5, 6, 7, 8, 9, 0, 10} {
		r.send(r.one, "s", "PostToolUse", callbackData{"tool_name": "Write", "tool_input": callbackData{"file_path": fmt.Sprintf("file%d.csv", i)}})
	}
	th, _ := r.latest(r.one)
	if len(th.Files) != 10 || !slices.Contains(th.Files, "file0.csv") || slices.Contains(th.Files, "file1.csv") {
		t.Fatal(th.Files)
	}
}

func TestStaleIndexRecoversFromThread(t *testing.T) {
	r := hookFixture(t)
	r.ask(r.one, "a", "最初任务")
	_, dir := r.latest(r.one)
	path := filepath.Join(dir, "index.json")
	old := r.file(path)
	r.ask(r.one, "b", "独立任务")
	r.send(r.one, "a", "Stop", callbackData{"last_assistant_message": "真正最新的结果"})
	if e := os.WriteFile(path, []byte(old), 0600); e != nil {
		t.Fatal(e)
	}
	tm := time.Now().Add(-time.Hour)
	if e := os.Chtimes(path, tm, tm); e != nil {
		t.Fatal(e)
	}
	r.requireText(r.ask(r.one, "c", "接续上次工作"), "真正最新的结果")
}

func TestOrphanIndexDoesNotMaskLatest(t *testing.T) {
	r := hookFixture(t)
	r.ask(r.one, "a", "有效记录")
	r.ask(r.one, "b", "已移走的任务")
	_, dir := r.latest(r.one)
	if err := os.Rename(filepath.Join(dir, "thread.json"), filepath.Join(dir, "moved.json")); err != nil {
		t.Fatal(err)
	}
	r.requireText(r.ask(r.one, "c", "接续上次工作"), "有效记录")
}

func TestMissingCwdUsesProjectHint(t *testing.T) {
	r := hookFixture(t)
	t.Setenv("CODEBUDDY_PROJECT_DIR", r.one)
	r.ask("", "s", "保存在明确的项目中")
	th, _ := r.latest(r.one)
	r.requireText(th.Goal, "保存在明确的项目中")
}
