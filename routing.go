package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
)

// Several projects can receive the same session identifier. Keep each
// association, even after completion, so a late reply cannot be routed to a
// different folder just because it happens to be the last remaining one.
type taskRoutes map[string]string

const unrecorded = "-"

var errUnclear = errors.New("多个项目使用同一任务标识，未能确定回复所属项目，已保留原记录")
var errRoute = errors.New("任务与项目的关联信息损坏，已暂停本轮归档")

func readRoutes(file string) (taskRoutes, error) {
	raw, err := regular(file, 1<<20)
	if os.IsNotExist(err) {
		return taskRoutes{}, nil
	}
	if err != nil {
		return nil, err
	}
	m := taskRoutes{}
	if bytes.HasPrefix(bytes.TrimSpace(raw), []byte{'"'}) {
		// v1.0.0 stored only the project ID.
		var pid string
		if json.Unmarshal(raw, &pid) != nil || !valid(pid) {
			return nil, errRoute
		}
		m[pid] = ""
	} else if json.Unmarshal(raw, &m) != nil || m == nil {
		return nil, errRoute
	}
	for pid, turn := range m {
		if !valid(pid) || (turn != unrecorded && turn != "" && !valid(turn)) {
			return nil, errRoute
		}
	}
	return m, nil
}
func (s store) resolveProject(ev, cwd, turn string, m taskRoutes) (project, error) {
	if ev == "UserPromptSubmit" {
		if cwd == "" {
			cwd = os.Getenv("CODEBUDDY_PROJECT_DIR")
		}
		// Never infer the user's project from the recorder process's own folder.
		return s.project(cwd)
	}
	if len(m) == 0 {
		return project{}, ignoredEvent
	}
	if cwd != "" {
		p, err := s.project(cwd)
		if err != nil {
			return project{}, err
		}
		id, ok := m[p.ID]
		if !ok || id == unrecorded {
			return project{}, ignoredEvent
		}
		return p, nil
	}
	var found string
	for pid, known := range m {
		if len(m) > 1 && (turn == "" || known != turn) {
			continue
		}
		if found != "" {
			return project{}, errUnclear
		}
		found = pid
	}
	if found == "" {
		return project{}, errUnclear
	}
	if m[found] == unrecorded {
		return project{}, ignoredEvent
	}
	p, err := s.projectInfo(found)
	if err != nil {
		return project{}, err
	}
	return p, nil
}

func (s store) projectInfo(pid string) (project, error) {
	var p project
	if !valid(pid) {
		return p, errMissing
	}
	dir, err := s.dir(false, "archive", pid)
	if err != nil {
		return p, err
	}
	if err = readJSON(filepath.Join(dir, "project.json"), &p, 65536); err != nil {
		return p, err
	}
	if p.ID != pid {
		return p, errMissing
	}
	p.Sessions = nil
	p.Updated = ""
	return p, nil
}
func (t thread) seen(turn string) bool {
	if turn == "" {
		return false
	}
	if turn == t.LastTurn || turn == t.LastReply {
		return true
	}
	for i := len(t.Messages) - 1; i >= 0; i-- {
		if t.Messages[i].Turn == turn {
			return true
		}
	}
	return false
}

// Limit each field separately. Repeated handoffs must not recursively copy summaries.
type handoff struct {
	Note    string `json:"note,omitempty"`
	Request string `json:"request,omitempty"`
	Result  string `json:"result,omitempty"`
	Pending bool   `json:"pending,omitempty"`
}

func (t *thread) inherit(old thread) {
	var h handoff
	if old.Inherited != nil {
		h = *old.Inherited
	} else if old.Previous != "" {
		h.Result = excerpt(old.Previous, 780)
	}
	if old.Note != "" {
		h.Note = excerpt(old.Note, 650)
	}
	var lastAnswer string
	substantive := false
	for i := len(old.Messages) - 1; i >= 0; i-- {
		m := old.Messages[i]
		if m.Role == "assistant" && lastAnswer == "" {
			lastAnswer = m.Text
		}
		if m.Role == "user" && !resumeRequest(m.Text) && !substantive {
			h.Request = excerpt(m.Text, 480)
			h.Pending = old.Pending
			substantive = true
		}
		if lastAnswer != "" && substantive {
			break
		}
	}
	if (substantive || h.Result == "") && lastAnswer != "" {
		h.Result = excerpt(lastAnswer, 800)
	}
	// Keep the substantive result when the intermediate reply is just a
	// confirmation, and retain recent status updates separately.
	var parts []string
	if h.Note != "" {
		parts = append(parts, "补充进度："+h.Note)
	}
	if h.Request != "" && h.Request != old.Goal {
		parts = append(parts, "上次请求："+h.Request)
	}
	if h.Pending {
		parts = append(parts, "上一轮没有收到完整回复，请核对进度。")
	}
	if h.Result != "" {
		parts = append(parts, "此前结果："+h.Result)
	}
	if lastAnswer != "" && lastAnswer != h.Result && excerpt(lastAnswer, 800) != h.Result {
		parts = append(parts, "最近回复："+excerpt(lastAnswer, 440))
	}
	t.Inherited = &h
	t.Previous = strings.Join(parts, "\n")
	t.Files = append([]string(nil), old.Files...)
}
