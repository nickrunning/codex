package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"github.com/pelletier/go-toml/v2"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

func save(path string, data []byte) error {
	f, e := os.CreateTemp(filepath.Dir(path), ".health-*")
	if e != nil {
		return e
	}
	defer os.Remove(f.Name())
	if _, e = f.Write(data); e != nil {
		f.Close()
		return e
	}
	if e = f.Close(); e != nil {
		return e
	}
	return os.Rename(f.Name(), path)
}
func read(path string) ([]byte, error) {
	info, e := os.Lstat(path)
	if os.IsNotExist(e) {
		return nil, nil
	}
	if e != nil {
		return nil, e
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("expected regular file: %s", path)
	}
	return os.ReadFile(path)
}
func shell(s string) string { return "'" + strings.ReplaceAll(s, "'", "'\\''") + "'" }

const provider = "status_line_provider = { server = \"codex-health\", tool = \"statusline\" } # codex-health"
const marker = "# codex-health mcp begin"

func editConfig(data []byte, exe string, add bool) ([]byte, error) {
	var cfg M
	if e := toml.Unmarshal(data, &cfg); e != nil {
		return nil, e
	}
	text := string(data)
	if add {
		if strings.Contains(text, marker) {
			servers, _ := cfg["mcp_servers"].(M)
			prior, _ := servers["codex-health"].(M)
			if prior["command"] != exe {
				return nil, fmt.Errorf("existing monitor installed at another path; uninstall it before relocating")
			}
			return data, nil
		}
		servers, _ := cfg["mcp_servers"].(M)
		if servers["codex-health"] != nil {
			return nil, fmt.Errorf("existing codex-health MCP configuration is unmanaged")
		}
		tui, _ := cfg["tui"].(M)
		if tui["status_line_provider"] == nil {
			table := regexp.MustCompile(`(?m)^\s*\[tui\][ \t]*(?:#[^\n]*)?$`).FindStringIndex(text)
			if table != nil {
				text = text[:table[1]] + "\n" + provider + text[table[1]:]
			} else {
				text += "\n[tui]\n" + provider + "\n"
			}
		} else {
			fmt.Fprintln(os.Stderr, "Existing provider preserved. Select codex-health in /statusline.")
		}
		block, e := toml.Marshal(M{"command": exe, "args": []string{"serve"}, "env": M{"CODEX_HOME": home}})
		if e != nil {
			return nil, e
		}
		text += "\n" + marker + "\n[mcp_servers.codex-health]\n" + strings.Replace(string(block), "[env]\n", "[mcp_servers.codex-health.env]\n", 1) + "# codex-health mcp end\n"
	} else {
		text = strings.Replace(text, provider+"\n", "", 1)
		text = regexp.MustCompile(`(?m)^# codex-health mcp begin\n\[mcp_servers\.codex-health\]\nargs = [^\n]+\ncommand = [^\n]+\n\n\[mcp_servers\.codex-health\.env\]\nCODEX_HOME = [^\n]+\n`).ReplaceAllString(text, "")
		if strings.Contains(text, marker) {
			return nil, fmt.Errorf("MCP block was edited, refusing to delete unrelated settings")
		}
		text = strings.Replace(text, "# codex-health mcp end\n", "", 1)
	}
	var checked M
	if e := toml.Unmarshal([]byte(text), &checked); e != nil {
		return nil, e
	}
	if add {
		servers, _ := checked["mcp_servers"].(M)
		s, _ := servers["codex-health"].(M)
		t, _ := checked["tui"].(M)
		if s["command"] != exe || t["status_line_provider"] == nil {
			return nil, fmt.Errorf("cannot safely edit config.toml")
		}
	}
	return []byte(text), nil
}
func editHooks(data []byte, cmd string, add bool) ([]byte, error) {
	obj := M{}
	if len(bytes.TrimSpace(data)) > 0 {
		d := json.NewDecoder(bytes.NewReader(data))
		d.UseNumber()
		if !json.Valid(data) || d.Decode(&obj) != nil || obj == nil {
			return nil, fmt.Errorf("invalid hooks.json")
		}
	}
	hooks, ok := obj["hooks"].(M)
	if !ok {
		if obj["hooks"] != nil {
			return nil, fmt.Errorf("invalid hooks map")
		}
		hooks = M{}
		obj["hooks"] = hooks
	}
	groups, ok := hooks["PostModelRequest"].([]any)
	if !ok && hooks["PostModelRequest"] != nil {
		return nil, fmt.Errorf("invalid PostModelRequest groups")
	}
	keep := []any{}
	for _, group := range groups {
		g, _ := group.(M)
		hs, _ := g["hooks"].([]any)
		if len(hs) == 1 {
			h, _ := hs[0].(M)
			if h["command"] == cmd {
				if add {
					return data, nil
				}
				continue
			}
		}
		keep = append(keep, group)
	}
	if add {
		keep = append(keep, M{"hooks": []M{{"type": "command", "command": cmd, "async": true}}})
	}
	if len(keep) == 0 {
		delete(hooks, "PostModelRequest")
	} else {
		hooks["PostModelRequest"] = keep
	}
	return json.MarshalIndent(obj, "", "  ")
}
func register(add bool) error {
	if e := os.MkdirAll(dir, 0700); e != nil {
		return e
	}
	exe, e := os.Executable()
	if e != nil {
		return e
	}
	cp, hp := filepath.Join(home, "config.toml"), filepath.Join(home, "hooks.json")
	c, e := read(cp)
	if e != nil {
		return e
	}
	h, e := read(hp)
	if e != nil {
		return e
	}
	nc, e := editConfig(c, exe, add)
	if e != nil {
		return e
	}
	nh := h
	command := "CODEX_HOME=" + shell(home) + " " + shell(exe) + " collect"
	var original M
	if e = toml.Unmarshal(c, &original); e != nil {
		return e
	}
	inline := false
	events, _ := original["hooks"].(M)
	for key := range events {
		if key != "state" {
			inline = true
		}
	}
	const hookBegin = "# codex-health handler begin"
	if inline {
		if add && !bytes.Contains(c, []byte(hookBegin)) {
			encoded, _ := json.Marshal(command)
			nc = append(nc, []byte("\n"+hookBegin+"\n[[hooks.PostModelRequest]]\nhooks = [{type = \"command\", command = "+string(encoded)+", async = true}]\n# codex-health handler end\n")...)
		} else if !add {
			nc = regexp.MustCompile(`(?m)^# codex-health handler begin\n\[\[hooks\.PostModelRequest\]\]\nhooks = [^\n]+\n`).ReplaceAll(nc, nil)
			if bytes.Contains(nc, []byte(hookBegin)) {
				return fmt.Errorf("hook block changed, inspect config.toml")
			}
			nc = bytes.Replace(nc, []byte("# codex-health handler end\n"), nil, 1)
		}
		var checked M
		if e = toml.Unmarshal(nc, &checked); e != nil {
			return fmt.Errorf("cannot safely extend inline hooks: %w", e)
		}
	} else {
		nh, e = editHooks(h, command, add)
		if e != nil {
			return e
		}
	}
	if bytes.Equal(c, nc) && bytes.Equal(h, nh) {
		return nil
	}
	backup, e := os.MkdirTemp(dir, "backup-")
	if e != nil {
		return e
	}
	for name, src := range map[string][]byte{"config.toml": c, "hooks.json": h} {
		if e = save(filepath.Join(backup, name), src); e != nil {
			return e
		}
	}
	fmt.Fprintln(os.Stderr, "Config backup:", backup)
	if e = save(cp, nc); e != nil {
		return e
	}
	if !bytes.Equal(h, nh) {
		e = save(hp, nh)
	}
	if e != nil {
		_ = save(cp, c)
		return e
	}
	return nil
}
