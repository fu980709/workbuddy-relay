package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestHookRoleAndDirection(t *testing.T) {
	r := hookFixture(t)
	r.send(r.one, "a", "UserPromptSubmit", callbackData{"prompt": []callbackData{
		{"type": "text", "role": "assistant", "text": "DO_NOT_KEEP"},
		{"type": "output_text", "text": "DO_NOT_KEEP"},
		{"type": "input_text", "text": "本轮任务"},
	}})
	for _, wrong := range []callbackData{
		{"role": "user", "content": "DO_NOT_KEEP"},
		{"type": "input_text", "text": "DO_NOT_KEEP"},
		{"role": "assistant", "status": "incomplete", "content": "DO_NOT_KEEP"},
		{"type": "message", "role": "assistant", "content": callbackData{"type": "message", "role": "user", "content": "DO_NOT_KEEP"}},
	} {
		r.send(r.one, "a", "Stop", callbackData{"last_assistant_message": wrong})
	}
	r.send(r.one, "a", "Stop", callbackData{"last_assistant_message": []callbackData{
		{"type": "text", "role": "user", "text": "DO_NOT_KEEP"},
		{"type": "input_text", "text": "DO_NOT_KEEP"},
		{"type": "output_text", "role": "assistant", "text": "已记录"},
	}})
	task, _ := r.latest(r.one)
	if len(task.Messages) != 2 || task.Messages[0].Text != "本轮任务" || task.Messages[1].Text != "已记录" {
		t.Fatalf("unexpected text blocks: %+v", task.Messages)
	}
	r.privateArchive()
}

func TestTranscriptTurnBoundaries(t *testing.T) {
	r := hookFixture(t)
	dir := filepath.Join(r.wb, "projects", "fixture")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	e := event{ID: "task", Transcript: filepath.Join(dir, "task.jsonl"), Generation: "round"}
	const ask = `{"type":"message","role":"user","content":[{"type":"input_text","text":"<user_query>本轮任务</user_query>"}]}` + "\n"
	const answer = `{"type":"message","role":"assistant","status":"completed","content":[{"type":"reasoning","text":"DO_NOT_KEEP"},{"type":"output_text","text":"本轮回复"}]}` + "\n"
	const other = `{"type":"message","role":"assistant","content":"DO_NOT_KEEP"}` + "\n"
	const tool = `{"type":"user","message":{"role":"user","content":[{"type":"tool_result","content":"DO_NOT_KEEP"}]}}` + "\n"
	const unfinished = `{"type":"message","role":"assistant","status":"incomplete","content":[{"type":"output_text","text":"DO_NOT_KEEP"}]}` + "\n"
	const call = `{"type":"assistant","message":{"role":"assistant","stop_reason":"tool_use","content":[{"type":"tool_use","name":"Read"}]}}` + "\n"
	for _, tc := range []struct{ name, data, want string }{
		{"desktop_flat", ask + answer, "本轮回复"},
		{"envelope", ask + `{"type":"response_item","payload":{"type":"message","role":"assistant","content":[{"type":"output_text","text":"回复"}]}}`, "回复"},
		{"tool_then_answer", ask + call + tool + answer, "本轮回复"},
		{"only_tool_after_text", ask + other + tool, ""},
		{"incomplete", ask + unfinished, ""},
		{"after_partial", ask + other + unfinished, ""},
		{"unknown_user", ask + answer + `{"role":"user","content":[{"type":"image"}]}` + "\n" + other, ""},
		{"unclosed_query", ask + answer + `{"role":"user","content":"<user_query>"}` + "\n" + other, ""},
		{"malformed_tail", ask + answer + `{"role":"user","content":`, ""},
		{"conflicting_envelope", ask + `{"type":"tool","message":{"role":"assistant","content":"DO_NOT_KEEP"}}`, ""},
		{"different_session", ask + `{"type":"message","role":"assistant","session_id":"other","content":"DO_NOT_KEEP"}`, ""},
		{"different_round", ask + `{"role":"assistant","generation_id":"older","content":"DO_NOT_KEEP"}`, ""},
		{"different_generation_camel", ask + `{"role":"assistant","generationId":"other","content":"DO_NOT_KEEP"}`, ""},
		{"different_session_camel", ask + `{"role":"assistant","sessionId":"other","content":"DO_NOT_KEEP"}`, ""},
		{"sidechain", ask + answer + `{"role":"assistant","isSidechain":true,"content":"DO_NOT_KEEP"}`, "本轮回复"},
		{"mixed_tool_message", ask + `{"role":"assistant","content":[{"type":"text","text":"即将执行工具"},{"type":"tool_use"}]}`, ""},
		{"later_match", ask + other + ask + answer, "本轮回复"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if err := os.WriteFile(e.Transcript, []byte(tc.data), 0600); err != nil {
				t.Fatal(err)
			}
			if got := r.lastText(e, "本轮任务"); got != tc.want {
				t.Fatalf("got %q want %q", got, tc.want)
			}
		})
	}
}

func TestTranscriptAmbiguousPrompt(t *testing.T) {
	r := hookFixture(t)
	dir := filepath.Join(r.wb, "projects", "fixture")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	e := event{ID: "task", Transcript: filepath.Join(dir, "task.jsonl")}
	for _, tc := range []struct{ name, left, right string }{
		{"redacted", "验证码：123456", "验证码：654321"},
		{"oversized", strings.Repeat("a", 2<<20+1), strings.Repeat("b", 2<<20+1)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if clean(tc.left) != clean(tc.right) {
				t.Fatal("fixture requires ambiguous normalized text")
			}
			prompt, _ := json.Marshal(callbackData{"role": "user", "content": tc.right})
			rows := append(prompt, []byte("\n"+`{"role":"assistant","content":"不应匹配"}`)...)
			if err := os.WriteFile(e.Transcript, rows, 0600); err != nil {
				t.Fatal(err)
			}
			if got := r.lastText(e, clean(tc.left)); got != "" {
				t.Fatalf("ambiguous turn was used: %s", got)
			}
		})
	}
}

func TestFileActivityShapes(t *testing.T) {
	for _, tc := range []struct{ tool, input, response, want string }{
		{"NotebookEdit", `{"notebook_path":"项目/数据.ipynb"}`, `{}`, "数据.ipynb"},
		{"Write", `{}`, `{"success":true,"filePath":"C:\\目录\\结果.csv"}`, "结果.csv"},
		{"Edit", `{"file_path":"报告.md"}`, `{"isError":true}`, ""},
		{"Write", `{"file_path":"报告.md"}`, `{"status":"failed"}`, ""},
		{"Read", `{}`, `{"filePath":"文档.md"}`, ""},
		{"Edit", `{"path":"项目/"}`, `{}`, ""},
	} {
		got := editFile(event{Tool: tc.tool, Input: json.RawMessage(tc.input), Response: json.RawMessage(tc.response)})
		if got != tc.want {
			t.Errorf("%s got %q want %q", tc.tool, got, tc.want)
		}
	}
}

func TestStopChecksEmbeddedIdentifiers(t *testing.T) {
	r := hookFixture(t)
	r.send(r.one, "task", "UserPromptSubmit", callbackData{"prompt": "这轮任务", "generation_id": "current"})
	for _, wrong := range []callbackData{
		{"session_id": "different", "role": "assistant", "content": "DO_NOT_KEEP"},
		{"generationId": "previous", "role": "assistant", "content": "DO_NOT_KEEP"},
		{"role": "assistant", "content": []callbackData{{"type": "text", "sessionId": "other", "text": "DO_NOT_KEEP"}}},
	} {
		r.send(r.one, "task", "Stop", callbackData{"last_assistant_message": wrong})
	}
	r.send(r.one, "task", "Stop", callbackData{"last_assistant_message": callbackData{
		"generation_id": "current", "sessionId": "task", "role": "assistant", "content": "本轮结果",
	}})
	task, _ := r.latest(r.one)
	if task.Count != 2 || task.Messages[1].Text != "本轮结果" {
		t.Fatalf("message assigned to another task or turn: %+v", task.Messages)
	}
	r.privateArchive()
}

func TestOlderStopAfterPromptWithoutGeneration(t *testing.T) {
	r := hookFixture(t)
	for _, g := range []string{"first", "second"} {
		r.send(r.one, "task", "UserPromptSubmit", callbackData{"prompt": g, "generation_id": g})
		r.send(r.one, "task", "Stop", callbackData{"last_assistant_message": g, "generation_id": g})
	}
	r.ask(r.one, "task", "这次没有轮次标记")
	r.send(r.one, "task", "Stop", callbackData{"last_assistant_message": "DO_NOT_KEEP", "generation_id": "first"})
	r.send(r.one, "task", "Stop", callbackData{"last_assistant_message": "本轮结果"})
	task, _ := r.latest(r.one)
	if task.Count != 6 || task.Messages[5].Text != "本轮结果" {
		t.Fatalf("replayed reply displaced latest: %+v", task.Messages)
	}
	r.privateArchive()
}
