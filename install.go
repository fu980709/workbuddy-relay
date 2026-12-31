package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"unicode/utf8"
)

// Only releases with a known command format are eligible for migration.
const previousRelease = "1.0.0"

var events = []string{"UserPromptSubmit", "PostToolUse", "Stop"}
var badSettings = errors.New("WorkBuddy 的设置不是标准 JSON 或 Hook 结构异常，已保留原文件")
var pathError = errors.New("用户目录含有当前系统无法安全引用的特殊字符，未安装")
var unknownRelease = errors.New("已检测到其他版本的接续，请先使用对应版本停用归档")
var changedSettings = errors.New("设置刚被其他程序更改，请退出 WorkBuddy 后重试")
var rollbackFailed = errors.New("启用失败，配置已变化，未覆盖其他更改。请核对 WorkBuddy 设置与备份。")

func (s store) exePath() string {
	return s.releasePath(version)
}
func (s store) releasePath(release string) string {
	name := "relay-" + release
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	return filepath.Join(s.root, "bin", name)
}

// Keep the full command deterministic so unrelated hooks always survive an edit.
func command(path, event, platform string) (string, error) {
	if strings.ContainsAny(path, "\x00\r\n") {
		return "", pathError
	}
	if platform == "windows" {
		p := strings.ReplaceAll(path, "\\", "/")
		if strings.ContainsAny(p, "\x60$%!\"") {
			return "", pathError
		}
		if !strings.ContainsAny(p, " '&();[]{}#^") {
			return p + " hook " + event, nil
		}
		// WorkBuddy may start a hook via Git Bash, cmd or PowerShell. A path
		// containing spaces needs the PowerShell call operator for that last case.
		win := strings.ReplaceAll(os.Getenv("SystemRoot"), "\\", "/")
		if win == "" {
			win = "C:/Windows"
		}
		if strings.ContainsAny(win, " \x60$%!\"'&();[]{}#^\r\n") {
			return "", pathError
		}
		return win + "/System32/WindowsPowerShell/v1.0/powershell.exe -NoLogo -NoProfile -NonInteractive -Command \"& '" + strings.ReplaceAll(p, "'", "''") + "' hook " + event + "\"", nil
	}
	return "'" + strings.ReplaceAll(path, "'", "'\\''") + "' hook " + event, nil
}

// Refuse ambiguous settings instead of silently collapsing duplicate keys.
func uniqueKeys(raw []byte) bool {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var value func(int) bool
	value = func(depth int) bool {
		if depth > 100 {
			return false
		}
		token, err := dec.Token()
		if err != nil {
			return false
		}
		sep, ok := token.(json.Delim)
		if !ok {
			return true
		}
		seen := map[string]bool{}
		for dec.More() {
			if sep == '{' {
				k, e := dec.Token()
				if e != nil {
					return false
				}
				name, ok := k.(string)
				if !ok || seen[name] {
					return false
				}
				seen[name] = true
			}
			if !value(depth + 1) {
				return false
			}
		}
		_, err = dec.Token()
		return err == nil
	}
	return value(0)
}
func (s store) settings() (map[string]any, []byte, error) {
	file := filepath.Join(s.wb, "settings.json")
	if err := checkDir(s.wb); err != nil {
		return nil, nil, err
	}
	data, err := regular(file, 8<<20)
	if os.IsNotExist(err) {
		return map[string]any{}, nil, nil
	}
	if err != nil {
		return nil, nil, err
	}
	var conf map[string]any
	raw := bytes.TrimPrefix(data, []byte{0xef, 0xbb, 0xbf})
	if !utf8.Valid(raw) || !json.Valid(raw) || !uniqueKeys(raw) {
		return nil, nil, badSettings
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	if dec.Decode(&conf) != nil || conf == nil {
		return nil, nil, badSettings
	}
	return conf, data, nil
}
func (s store) merge(conf map[string]any, install bool) (bool, error) {
	hooks, ok := conf["hooks"].(map[string]any)
	if !ok {
		if _, exists := conf["hooks"]; exists {
			return false, badSettings
		}
		hooks = map[string]any{}
	}
	complete := true
	removedAny := false
	for _, ev := range events {
		cmd, err := command(s.exePath(), ev, runtime.GOOS)
		if err != nil {
			return false, err
		}
		// Match the full event command, including the user's install directory.
		// Never remove another installation just because its filename is similar.
		old, err := command(s.releasePath(previousRelease), ev, runtime.GOOS)
		if err != nil {
			return false, err
		}
		raw, exists := hooks[ev]
		items, ok := raw.([]any)
		if exists && !ok {
			return false, badSettings
		}
		current, removed := 0, 0
		out := []any{}
		for _, item := range items {
			group, ok := item.(map[string]any)
			if !ok {
				return false, badSettings
			}
			children, ok := group["hooks"].([]any)
			if !ok {
				out = append(out, item)
				continue
			}
			rest := []any{}
			for _, child := range children {
				obj, _ := child.(map[string]any)
				if obj["type"] == "command" && (obj["command"] == cmd || obj["command"] == old) {
					removed++
					if obj["command"] == cmd {
						current++
					}
					continue
				}
				rest = append(rest, child)
			}
			if len(rest) == len(children) {
				out = append(out, item)
			} else if len(rest) > 0 {
				group["hooks"] = rest
				out = append(out, group)
			}
		}
		complete = complete && current == 1 && removed == 1
		removedAny = removedAny || removed > 0
		if install {
			entry := map[string]any{"hooks": []any{map[string]any{"type": "command", "command": cmd, "timeout": 10}}}
			if ev == "PostToolUse" {
				entry["matcher"] = ".*"
			}
			out = append(out, entry)
		}
		if len(out) > 0 {
			hooks[ev] = out
		} else if removed > 0 {
			delete(hooks, ev)
		}
	}
	if len(hooks) == 0 && removedAny {
		delete(conf, "hooks")
	} else if len(hooks) > 0 {
		conf["hooks"] = hooks
	}
	return complete, nil
}
func (s store) markedRelease() (string, error) {
	if err := checkDir(s.root); err != nil {
		if os.IsNotExist(err) {
			return "", nil
		}
		return "", err
	}
	b, err := regular(filepath.Join(s.root, "enabled"), 128)
	if os.IsNotExist(err) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	release := string(b)
	if release != version && release != previousRelease {
		return "", unknownRelease
	}
	return release, nil
}
func (s store) upgradeAvailable() bool {
	v, err := s.markedRelease()
	return err == nil && previousRelease != version && v == previousRelease
}
func (s store) enabled() bool {
	v, err := s.markedRelease()
	return err == nil && v == version
}
func (s store) installed() (bool, error) {
	release, err := s.markedRelease()
	if err != nil {
		return false, err
	}
	if _, x := os.Lstat(s.wb); os.IsNotExist(x) {
		return false, nil
	}
	conf, _, e := s.settings()
	if e != nil {
		return false, e
	}
	ok, e := s.merge(conf, false)
	if e != nil || !ok || release != version {
		return false, e
	}
	if _, err := s.dir(false, "bin"); err != nil {
		return false, nil
	}
	st, err := os.Lstat(s.exePath())
	return err == nil && st.Mode().IsRegular() && st.Size() > 0 && (runtime.GOOS == "windows" || st.Mode().Perm()&0100 != 0), nil
}
func (s store) deploy() error {
	path, e := os.Executable()
	if e != nil {
		return e
	}
	if _, e = s.dir(true, "bin"); e != nil {
		return e
	}
	b, e := regular(path, 90<<20)
	if e != nil {
		return e
	}
	if current, err := regular(s.exePath(), 90<<20); err == nil && bytes.Equal(current, b) {
		if runtime.GOOS != "windows" {
			return os.Chmod(s.exePath(), 0700)
		}
		return nil
	}
	return atomicWrite(s.exePath(), b, 0700)
}
func (s store) configure(install bool) error {
	unlock, err := s.lock("settings")
	if err != nil {
		return err
	}
	defer unlock()
	release, err := s.markedRelease()
	if err != nil {
		return err
	}
	marker := filepath.Join(s.root, "enabled")
	if !install {
		// Disable the handler even when another application damaged the settings.
		if err = os.Remove(marker); err != nil && !os.IsNotExist(err) {
			return err
		}
		if _, err = os.Lstat(s.wb); os.IsNotExist(err) {
			return nil
		}
	}
	if install {
		if err = os.Mkdir(s.wb, 0700); err != nil && !os.IsExist(err) {
			return err
		}
	}
	conf, orig, err := s.settings()
	if err != nil {
		return err
	}
	before, err := json.MarshalIndent(conf, "", "  ")
	if err != nil {
		return err
	}
	if _, err = s.merge(conf, install); err != nil {
		return err
	}
	raw, err := json.MarshalIndent(conf, "", "  ")
	if err != nil {
		return err
	}
	// Do not touch the user's formatting, BOM or previous backup on a no-op.
	changed := !bytes.Equal(before, raw)
	if changed {
		raw = append(raw, '\n')
		if len(raw) > 8<<20 {
			return badSettings
		}
	}
	if install {
		if err = s.deploy(); err != nil {
			return err
		}
	}
	setting := filepath.Join(s.wb, "settings.json")
	if orig != nil && changed {
		backup := setting + ".relay-backup"
		if err = atomicWrite(backup, orig, 0600); err != nil {
			return errors.New("无法备份原设置，未更改配置")
		}
	}
	_, current, err := s.settings()
	if err != nil || !bytes.Equal(orig, current) {
		return changedSettings
	}
	if changed {
		if err = atomicWrite(setting, raw, 0600); err != nil {
			return err
		}
	}
	if install && release != version {
		if err = atomicWrite(marker, []byte(version), 0600); err != nil {
			// A failed activation must not strand an existing installation with
			// its old marker and only new (therefore inactive) hook commands.
			if changed {
				if _, latest, e := s.settings(); e != nil || !bytes.Equal(latest, raw) {
					return rollbackFailed
				}
				var revert error
				if orig == nil {
					revert = os.Remove(setting)
				} else {
					revert = atomicWrite(setting, orig, 0600)
				}
				if revert != nil {
					return rollbackFailed
				}
			}
			return err
		}
		_ = os.Remove(filepath.Join(s.root, "status.json"))
	}
	return nil
}
func describe(err error) string {
	if err == nil {
		return ""
	}
	if errors.Is(err, badSettings) || errors.Is(err, errBadPath) || errors.Is(err, pathError) || errors.Is(err, errMissing) ||
		errors.Is(err, unknownRelease) || errors.Is(err, changedSettings) || errors.Is(err, rollbackFailed) {
		return err.Error()
	}
	if errors.Is(err, os.ErrPermission) {
		return "没有读写权限，请检查个人目录和 WorkBuddy 设置权限。"
	}
	if errors.Is(err, os.ErrNotExist) {
		return "找不到对应的文件或会话。"
	}
	if errors.Is(err, io.EOF) {
		return "读取本地数据时遇到空文件。"
	}
	return "操作未成功，请检查本机目录、文件格式与磁盘空间。"
}
