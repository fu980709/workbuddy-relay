package main

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"time"
)

//go:embed web/index.html
var index []byte

func main() {
	home, err := os.UserHomeDir()
	if err != nil || !filepath.IsAbs(home) {
		return
	}
	s := newStore(home)
	cmd := ""
	if len(os.Args) > 1 {
		cmd = os.Args[1]
	}
	if cmd == "hook" {
		// A missing/disabled/faulty recorder must never block the host.
		defer func() { _ = recover() }()
		if len(os.Args) == 3 && s.enabled() {
			s.hook(os.Args[2], os.Stdin, os.Stdout)
		}
		return
	}
	switch cmd {
	case "install", "uninstall":
		err = s.configure(cmd == "install")
		if err == nil {
			fmt.Println("配置已更新。请完全退出并重开 WorkBuddy。")
		}
	case "status":
		st := s.state()
		fmt.Printf("WorkBuddy Relay %s\n已启用 %t\n已归档 %d 个项目\n%s\n%s\n", version, st.Installed, len(st.Projects), st.LastEvent, st.LastError)
	case "recent":
		cwd, _ := os.Getwd()
		var p project
		var t thread
		if p, err = s.project(cwd); err == nil {
			if t, err = s.recent(p.ID, ""); err == nil {
				fmt.Println(contextFor(t))
			}
		}
	case "", "console", "dashboard":
		// Let LaunchServices open the app again after its browser tab was closed.
		if cmd == "" && runtime.GOOS == "darwin" {
			if self, e := os.Executable(); e == nil {
				child := exec.Command(self, "dashboard")
				if child.Start() == nil {
					_ = child.Process.Release()
					return
				}
			}
		}
		err = s.serve(cmd != "console")
	default:
		fmt.Println("WorkBuddy Relay  [install | uninstall | status | console | recent]")
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, describe(err))
		os.Exit(1)
	}
}

type snapshot struct {
	status
	Upgrade   bool      `json:"upgrade"`
	Installed bool      `json:"installed"`
	Version   string    `json:"version"`
	Root      string    `json:"root"`
	Projects  []project `json:"projects"`
}

func (s store) state() snapshot {
	st := snapshot{Version: version, Root: filepath.Join(s.root, "archive")}
	if checkDir(s.root) == nil {
		_ = readJSON(filepath.Join(s.root, "status.json"), &st.status, 2048)
	}
	var e error
	st.Projects, e = s.projects()
	if e != nil {
		st.LastError = describe(e)
		st.Projects = []project{}
	}
	st.Installed, e = s.installed()
	if s.upgradeAvailable() {
		st.Upgrade = true
		st.Installed = true
		st.LastError = "检测到旧版归档插件，请到插件设置升级或停用旧版。"
	} else if s.enabled() && !st.Installed {
		st.Installed = true
		st.LastError = "插件配置不完整，部分归档仍可能运行。请先停用，再重新启用并重开 WorkBuddy。"
	} else if e != nil {
		st.LastError = describe(e)
	}
	return st
}
func openLocal(v string, folder bool) error {
	var c *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		c = exec.Command("/usr/bin/open", v)
	case "windows":
		win := os.Getenv("SystemRoot")
		if !filepath.IsAbs(win) {
			return errBadPath
		}
		if folder {
			c = exec.Command(filepath.Join(win, "explorer.exe"), v)
		} else {
			c = exec.Command(filepath.Join(win, "System32", "rundll32.exe"), "url.dll,FileProtocolHandler", v)
		}
	default:
		return errors.New("不支持当前系统")
	}
	if err := c.Start(); err != nil {
		return err
	}
	go c.Wait()
	return nil
}

type request struct {
	Action, Project, Session, Note string
	BaseNote                       *string
}
type localUI struct {
	store
	host, secret string
	active       atomic.Int64
}

func (u *localUI) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	h := w.Header()
	h.Set("Cache-Control", "no-store")
	h.Set("Content-Security-Policy", "default-src 'none'; script-src 'unsafe-inline'; style-src 'unsafe-inline'; img-src 'self' data:; connect-src 'self'; base-uri 'none'; frame-ancestors 'none'; form-action 'none'")
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("X-Frame-Options", "DENY")
	h.Set("Referrer-Policy", "same-origin")
	h.Set("Cross-Origin-Resource-Policy", "same-origin")
	if r.Host != u.host {
		http.Error(w, "Forbidden", 403)
		return
	}
	if r.URL.Path == "/" && r.Method == "GET" {
		h.Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write(index)
		return
	}
	if r.URL.Path != "/api" {
		http.NotFound(w, r)
		return
	}
	h.Set("Content-Type", "application/json; charset=utf-8")
	respond := func(v any) { _ = json.NewEncoder(w).Encode(v) }
	fail := func(n int, reason string) { w.WriteHeader(n); respond(map[string]string{"error": reason}) }
	if r.Method != "POST" || r.Header.Get("Origin") != "http://"+u.host || r.Header.Get("Content-Type") != "application/json" ||
		subtle.ConstantTimeCompare([]byte(r.Header.Get("X-Relay-Key")), []byte(u.secret)) != 1 {
		fail(403, "请从接续应用打开本机控制台。")
		return
	}
	u.active.Store(time.Now().Unix())
	var req request
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10))
	dec.DisallowUnknownFields()
	if dec.Decode(&req) != nil || dec.Decode(new(any)) != io.EOF {
		fail(400, "请求格式不正确")
		return
	}
	var err error
	switch req.Action {
	case "state":
		respond(u.state())
		return
	case "detail":
		var t thread
		t, err = u.load(req.Project, req.Session)
		if err == nil {
			respond(map[string]any{"progress": t.Progress, "note": t.Note, "messages": t.Messages})
			return
		}
	case "note":
		var saved string
		saved, err = u.saveNote(req.Project, req.Session, req.Note, req.BaseNote)
		if errors.Is(err, errNoteConflict) {
			fail(409, err.Error())
			return
		}
		if err == nil {
			respond(map[string]any{"ok": true, "note": saved})
			return
		}
	case "install", "uninstall":
		err = u.configure(req.Action == "install")
	case "open":
		var d string
		d, err = u.directory(req.Project, req.Session, false)
		if err == nil {
			err = openLocal(d, true)
		}
	default:
		fail(400, "不支持该操作")
		return
	}
	if err != nil {
		fail(400, describe(err))
		return
	}
	respond(map[string]bool{"ok": true})
}
func (s store) serve(launch bool) error {
	ln, e := net.Listen("tcp4", "127.0.0.1:0")
	if e != nil {
		return e
	}
	defer ln.Close()
	var buf [32]byte
	if _, e = rand.Read(buf[:]); e != nil {
		return e
	}
	ui := &localUI{store: s, host: ln.Addr().String(), secret: hex.EncodeToString(buf[:])}
	ui.active.Store(time.Now().Unix())
	address := "http://" + ui.host + "/#" + ui.secret
	server := &http.Server{Handler: ui, ReadHeaderTimeout: 4 * time.Second, ReadTimeout: 10 * time.Second, WriteTimeout: 30 * time.Second, IdleTimeout: 45 * time.Second, MaxHeaderBytes: 8192}
	if launch {
		if e = openLocal(address, false); e != nil {
			return e
		}
	} else {
		fmt.Println(strings.TrimSpace(address))
	}
	go func() {
		tick := time.NewTicker(15 * time.Second)
		defer tick.Stop()
		for now := range tick.C {
			if now.Unix()-ui.active.Load() > 240 {
				ctx, cancel := context.WithTimeout(context.Background(), time.Second*4)
				defer cancel()
				_ = server.Shutdown(ctx)
				return
			}
		}
	}()
	err := server.Serve(ln)
	if errors.Is(err, http.ErrServerClosed) {
		return nil
	}
	return err
}
