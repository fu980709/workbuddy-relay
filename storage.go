// WorkBuddy Relay. One local archive per canonical project folder and task.
// The archive has no account identifiers, permissions or model credentials.
package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"time"
)

const version = "1.0.1"
const clockLayout = "2006-01-02 15:04:05"
const maxThreadBytes = 128 << 20

var errMissing = errors.New("未找到项目或会话")
var errBadPath = errors.New("路径不安全，操作已取消")

type store struct{ home, root, wb string }

func newStore(home string) store {
	return store{home, filepath.Join(home, ".workbuddy-relay"), filepath.Join(home, ".workbuddy")}
}
func stamp() string       { return time.Now().Format(clockLayout) }
func key(s string) string { sum := sha256.Sum256([]byte(s)); return hex.EncodeToString(sum[:16]) }
func valid(s string) bool {
	b, e := hex.DecodeString(s)
	return e == nil && len(b) == 16 && strings.ToLower(s) == s
}
func short(s string, n int) string {
	r := []rune(s)
	if len(r) > n {
		return string(r[:n]) + "…"
	}
	return s
}
func checkDir(path string) error {
	i, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if !i.IsDir() || i.Mode()&os.ModeSymlink != 0 {
		return errBadPath
	}
	return nil
}

// Never descend into a linked archive directory.
func (s store) dir(create bool, components ...string) (string, error) {
	p := s.root
	for _, n := range append([]string{""}, components...) {
		if n != "" {
			if filepath.Base(n) != n || n == ".." || n == "." {
				return "", errBadPath
			}
			p = filepath.Join(p, n)
		}
		if create {
			if err := os.Mkdir(p, 0700); err != nil && !os.IsExist(err) {
				return "", err
			}
		}
		if err := checkDir(p); err != nil {
			return "", err
		}
	}
	return p, nil
}
func regular(path string, max int64) ([]byte, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Size() > max {
		return nil, errors.New("文件类型不符或超过大小限制")
	}
	f, e := os.Open(path)
	if e != nil {
		return nil, e
	}
	defer f.Close()
	fi, e := f.Stat()
	if e != nil || !os.SameFile(fi, info) {
		return nil, errBadPath
	}
	b, e := io.ReadAll(io.LimitReader(f, max+1))
	if int64(len(b)) > max {
		return nil, errors.New("文件过大")
	}
	return b, e
}
func readJSON(p string, v any, limit int64) error {
	b, e := regular(p, limit)
	if e != nil {
		return e
	}
	return json.Unmarshal(b, v)
}
func atomicWrite(path string, data []byte, mode os.FileMode) error {
	f, e := os.CreateTemp(filepath.Dir(path), ".writing-*")
	if e != nil {
		return e
	}
	n := f.Name()
	defer os.Remove(n)
	if _, e = f.Write(data); e == nil {
		e = f.Chmod(mode)
	}
	if e == nil {
		e = f.Sync()
	}
	if err := f.Close(); e == nil {
		e = err
	}
	if e != nil {
		return e
	}
	return os.Rename(n, path)
}
func put(p string, v any) error {
	b, e := json.Marshal(v)
	if e != nil {
		return e
	}
	return atomicWrite(p, b, 0600)
}
func (s store) lock(id string) (func(), error) {
	d, e := s.dir(true, "locks")
	if e != nil {
		return nil, e
	}
	p := filepath.Join(d, id+".lck")
	deadline := time.Now().Add(4 * time.Second)
	for {
		if e := os.Mkdir(p, 0700); e == nil {
			return func() { _ = os.Remove(p) }, nil
		} else if !os.IsExist(e) {
			return nil, e
		}
		if i, err := os.Lstat(p); err == nil && i.IsDir() && time.Since(i.ModTime()) > time.Minute {
			_ = os.Remove(p)
		}
		if time.Now().After(deadline) {
			return nil, errors.New("归档正在写入，请稍后再试")
		}
		time.Sleep(15 * time.Millisecond)
	}
}

type line struct {
	Role string `json:"role"`
	Text string `json:"text"`
	Time string `json:"time"`
	Turn string `json:"turn,omitempty"`
}
type session struct {
	ID      string `json:"id"`
	Title   string `json:"title"`
	Updated string `json:"updated"`
	Tick    int64  `json:"tick"`
	Count   int    `json:"count"`
}
type project struct {
	ID       string    `json:"id"`
	Name     string    `json:"name"`
	Path     string    `json:"path"`
	Updated  string    `json:"updated"`
	Sessions []session `json:"sessions"`
}
type thread struct {
	session
	Inherited *handoff `json:"inherited,omitempty"`
	Progress  string   `json:"progress"`
	Note      string   `json:"note"`
	Messages  []line   `json:"messages"`
	Goal      string   `json:"goal,omitempty"`
	Handoffs  int      `json:"handoffs,omitempty"`
	Previous  string   `json:"previous,omitempty"`
	Files     []string `json:"files,omitempty"`
	Pending   bool     `json:"pending,omitempty"`
	LastTurn  string   `json:"lastTurn,omitempty"`
	LastReply string   `json:"lastReply,omitempty"`
}

func (s store) project(path string) (project, error) {
	if path == "" || !filepath.IsAbs(path) {
		return project{}, errors.New("未收到项目绝对路径")
	}
	p, err := filepath.EvalSymlinks(filepath.Clean(path))
	if err != nil {
		return project{}, errors.New("项目目录无效")
	}
	if checkDir(p) != nil || filepath.Dir(p) == p || p == s.home || p == s.wb || p == s.root {
		return project{}, errors.New("请为任务选择独立的本地文件夹")
	}
	stable := p
	if runtime.GOOS == "windows" {
		stable = strings.ToLower(p)
	}
	return project{ID: key(stable), Name: filepath.Base(p), Path: p}, nil
}
func (s store) directory(pid, sid string, create bool) (string, error) {
	if !valid(pid) || !valid(sid) {
		return "", errMissing
	}
	return s.dir(create, "archive", pid, sid)
}
func (s store) load(pid, sid string) (thread, error) {
	var t thread
	d, e := s.directory(pid, sid, false)
	if e != nil {
		return t, e
	}
	e = readJSON(filepath.Join(d, "thread.json"), &t, maxThreadBytes)
	if os.IsNotExist(e) {
		// The JSON is authoritative. A missing primary with surviving exports
		// must never be mistaken for a brand-new task.
		for _, name := range []string{"对话记录.md", "工作进度.md", "index.json"} {
			if _, err := os.Lstat(filepath.Join(d, name)); !os.IsNotExist(err) {
				return t, errors.New("会话主记录缺失，已保留现有文件，请在新任务中继续。")
			}
		}
	}
	if e == nil && (t.ID != sid || len(t.Messages) == 0 || t.Count != len(t.Messages)) {
		return t, errors.New("会话内容损坏，已停止写入")
	}
	if e == nil {
		// The previous release kept the IDs of only the latest turn and
		// reply. Preserve those two IDs on the first post-upgrade write.
		for _, entry := range []struct{ role, id string }{{"user", t.LastTurn}, {"assistant", t.LastReply}} {
			if entry.id == "" {
				continue
			}
			for i := len(t.Messages) - 1; i >= 0; i-- {
				if t.Messages[i].Role != entry.role {
					continue
				}
				if t.Messages[i].Turn == "" {
					t.Messages[i].Turn = entry.id
				}
				break
			}
		}
	}
	return t, e
}
func (s store) getProject(pid string) (project, error) {
	p, e := s.projectInfo(pid)
	if e != nil {
		return p, e
	}
	dir, e := s.dir(false, "archive", pid)
	if e != nil {
		return p, e
	}
	entries, e := os.ReadDir(dir)
	if e != nil {
		return p, e
	}
	p.Sessions = []session{}
	for _, entry := range entries {
		if !entry.IsDir() || !valid(entry.Name()) {
			continue
		}
		var meta session
		base := filepath.Join(dir, entry.Name())
		mainInfo, statErr := os.Lstat(filepath.Join(base, "thread.json"))
		if statErr != nil || !mainInfo.Mode().IsRegular() {
			continue
		}
		idx := filepath.Join(base, "index.json")
		idxInfo, idxErr := os.Lstat(idx)
		if idxErr != nil || mainInfo.ModTime().After(idxInfo.ModTime()) || readJSON(idx, &meta, 8192) != nil || meta.ID != entry.Name() || meta.Count <= 0 || meta.Tick <= 0 {
			t, err := s.load(pid, entry.Name())
			if err != nil {
				continue
			}
			meta = t.session
		}
		p.Sessions = append(p.Sessions, meta)
	}
	sort.Slice(p.Sessions, func(i, j int) bool { return p.Sessions[i].Tick > p.Sessions[j].Tick })
	if len(p.Sessions) > 0 {
		p.Updated = p.Sessions[0].Updated
	}
	return p, nil
}
func (s store) projects() ([]project, error) {
	out := []project{}
	root, err := s.dir(false, "archive")
	if os.IsNotExist(err) {
		return out, nil
	}
	if err != nil {
		return nil, err
	}
	dirs, err := os.ReadDir(root)
	if err != nil {
		return nil, err
	}
	for _, d := range dirs {
		if !valid(d.Name()) || !d.IsDir() {
			continue
		}
		p, e := s.getProject(d.Name())
		if e == nil && len(p.Sessions) > 0 {
			out = append(out, p)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Sessions[0].Tick > out[j].Sessions[0].Tick })
	return out, nil
}
func excerpt(v string, n int) string {
	r := []rune(v)
	if len(r) <= n {
		return v
	}
	return string(r[:n/3]) + "\n…（中间内容见对话记录）…\n" + string(r[len(r)-n*2/3:])
}
func (t thread) summary() string {
	var b strings.Builder
	b.WriteString("任务目标\n" + short(t.Goal, 600))
	if t.Previous != "" {
		b.WriteString("\n\n上次交接\n" + short(t.Previous, 2650))
	}
	var request, reply string
	for i := len(t.Messages) - 1; i >= 0; i-- {
		m := t.Messages[i]
		if request == "" && m.Role == "user" && !resumeRequest(m.Text) {
			request = m.Text
		}
		if reply == "" && m.Role == "assistant" {
			reply = m.Text
		}
		if request != "" && reply != "" {
			break
		}
	}
	if request != "" && request != t.Goal {
		b.WriteString("\n\n最近请求\n" + short(request, 900))
	}
	if len(t.Files) > 0 {
		b.WriteString("\n\n近期编辑涉及的文件（以磁盘为准）\n" + strings.Join(t.Files, "、"))
	}
	if reply != "" {
		b.WriteString("\n\n最近回复摘录\n" + excerpt(reply, 1800))
	}
	if t.Pending {
		b.WriteString("\n\n最近一次请求还没有收到可归档的回复。请先检查实际进度，避免重复执行。")
	}
	return b.String()
}

// Indent user-controlled Markdown, including image links, as literal text.
func literal(v string) string {
	return "    " + strings.ReplaceAll(strings.ReplaceAll(v, "\r", ""), "\n", "\n    ") + "\n"
}
func (s store) save(p project, t *thread) error {
	dir, e := s.directory(p.ID, t.ID, true)
	if e != nil {
		return e
	}
	p.Sessions = nil
	p.Updated = ""
	if e = put(filepath.Join(filepath.Dir(dir), "project.json"), p); e != nil {
		return e
	}
	t.Count = len(t.Messages)
	t.Updated = stamp()
	t.Tick = time.Now().UnixNano()
	t.Progress = t.summary()
	b, e := json.Marshal(t)
	if e != nil {
		return e
	}
	if len(b) > maxThreadBytes {
		return errors.New("单个会话归档超过 128 MiB，请新建任务")
	}
	if e = atomicWrite(filepath.Join(dir, "thread.json"), b, 0600); e != nil {
		return e
	}
	if e = put(filepath.Join(dir, "index.json"), t.session); e != nil {
		return e
	}
	var log strings.Builder
	log.WriteString("# 对话记录\n\n")
	for _, m := range t.Messages {
		who := "我"
		if m.Role == "assistant" {
			who = "WorkBuddy"
		}
		fmt.Fprintf(&log, "## %s · %s\n\n%s\n", who, m.Time, literal(m.Text))
	}
	if e = atomicWrite(filepath.Join(dir, "对话记录.md"), []byte(log.String()), 0600); e != nil {
		return e
	}
	progress := "# 工作进度\n\n" + t.Updated + " · 下列内容来自本地记录，请核对后继续。\n\n" + literal(t.Progress)
	if t.Note != "" {
		progress += "\n## 手动补充\n\n" + literal(t.Note)
	}
	return atomicWrite(filepath.Join(dir, "工作进度.md"), []byte(progress), 0600)
}

var errNoteConflict = errors.New("其他窗口已更新进度，草稿已保留，请先核对最新内容。")

func (s store) note(pid, sid, v string) error {
	_, err := s.saveNote(pid, sid, v, nil)
	return err
}
func (s store) saveNote(pid, sid, v string, expected *string) (string, error) {
	if !valid(pid) || !valid(sid) {
		return "", errMissing
	}
	if len([]rune(v)) > 4000 {
		return "", errors.New("进度补充不能超过 4000 字")
	}
	done, err := s.lock(sid)
	if err != nil {
		return "", err
	}
	defer done()
	p, err := s.projectInfo(pid)
	if err != nil {
		return "", err
	}
	t, err := s.load(pid, sid)
	if err != nil {
		return "", err
	}
	if expected != nil && *expected != t.Note {
		return "", errNoteConflict
	}
	t.Note = redact(strings.TrimSpace(v))
	return t.Note, s.save(p, &t)
}
