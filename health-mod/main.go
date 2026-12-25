package main

import (
	"bufio"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	_ "modernc.org/sqlite"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"
	"unicode"
)

type M = map[string]any

const uri = "ui://codex-health/footer"
const enabled = "x-codex-safety-buffering-enabled"
const faster = "x-codex-safety-buffering-faster-model"

type metadata struct {
	Available   bool           `json:"headers_available"`
	Headers     map[string]any `json:"headers"`
	Top         *float64       `json:"top_p"`
	Temperature *float64       `json:"temperature"`
	Server      string         `json:"server_model"`
	Transport   string         `json:"transport"`
	Duration    int64          `json:"stream_ms"`
}
type sample struct {
	Thread     string   `json:"thread_id"`
	Request    string   `json:"request_id"`
	Model      string   `json:"model"`
	Agent      string   `json:"agent_id,omitempty"`
	Attempt    int      `json:"attempt_number"`
	Time       int64    `json:"time_ms"`
	HasEnabled bool     `json:"enabled_present"`
	HasFaster  bool     `json:"faster_present"`
	Meta       metadata `json:"response_metadata"`
}
type input struct {
	sample
	Event  string `json:"hook_event_name"`
	Kind   string `json:"kind"`
	Status string `json:"status"`
}
type settings struct {
	Window int    `json:"window"`
	Rule   string `json:"rule"`
	Server bool   `json:"show_server"`
	Top    bool   `json:"show_top_p"`
}

func config() settings {
	c := settings{10, "both-missing", true, true}
	if b, e := os.ReadFile(filepath.Join(dir, "settings.json")); e == nil {
		if json.Unmarshal(b, &c) != nil || c.Window < 1 || c.Window > 100 || (c.Rule != "both-missing" && c.Rule != "either-missing") {
			return settings{10, "both-missing", true, true}
		}
	}
	return c
}
func database() (*sql.DB, error) {
	if e := os.MkdirAll(dir, 0700); e != nil {
		return nil, e
	}
	db, e := sql.Open("sqlite", filepath.Join(dir, "history.db"))
	if e != nil {
		return nil, e
	}
	db.SetMaxOpenConns(1)
	_, e = db.Exec("PRAGMA busy_timeout=3000; CREATE TABLE IF NOT EXISTS samples(id INTEGER PRIMARY KEY,thread TEXT,model TEXT,req TEXT,attempt INTEGER,data TEXT,UNIQUE(thread,req)); CREATE INDEX IF NOT EXISTS timeline ON samples(thread,model,id)")
	return db, e
}
func collect(db *sql.DB, r io.Reader) error {
	var v input
	if e := json.NewDecoder(io.LimitReader(r, 2<<20)).Decode(&v); e != nil {
		return e
	}
	if v.Event != "PostModelRequest" || v.Status != "completed" || v.Kind != "sampling" || v.Thread == "" || v.Request == "" {
		return nil
	}
	s := v.sample
	s.Time = time.Now().UnixMilli()
	_, s.HasEnabled = s.Meta.Headers[enabled]
	_, s.HasFaster = s.Meta.Headers[faster]
	s.Meta.Headers = nil
	b, e := json.Marshal(s)
	if e != nil {
		return e
	}
	_, e = db.Exec("INSERT INTO samples(thread,model,req,attempt,data) VALUES(?,?,?,?,?) ON CONFLICT(thread,req) DO UPDATE SET attempt=excluded.attempt,data=excluded.data WHERE excluded.attempt>samples.attempt", s.Thread, s.Model, s.Request, s.Attempt, string(b))
	if e != nil {
		return e
	}
	_, e = db.Exec("DELETE FROM samples WHERE id <= (SELECT id FROM samples ORDER BY id DESC LIMIT 1 OFFSET 10000)")
	return e
}
func history(db *sql.DB, thread, model string, n int) ([]sample, error) {
	if thread == "" {
		if e := db.QueryRow("SELECT thread,model FROM samples ORDER BY id DESC LIMIT 1").Scan(&thread, &model); e == sql.ErrNoRows {
			return []sample{}, nil
		} else if e != nil {
			return nil, e
		}
	}
	if model == "" {
		if e := db.QueryRow("SELECT model FROM samples WHERE thread=? ORDER BY id DESC LIMIT 1", thread).Scan(&model); e == sql.ErrNoRows {
			return []sample{}, nil
		} else if e != nil {
			return nil, e
		}
	}
	rows, e := db.Query("SELECT data FROM samples WHERE thread=? AND model=? ORDER BY id DESC LIMIT ?", thread, model, n)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	a := []sample{}
	for rows.Next() {
		var b string
		var s sample
		if e = rows.Scan(&b); e != nil {
			return nil, e
		}
		if e = json.Unmarshal([]byte(b), &s); e != nil {
			return nil, e
		}
		a = append(a, s)
	}
	return a, rows.Err()
}
func safe(x string) string {
	var b strings.Builder
	for _, r := range x {
		if unicode.IsPrint(r) {
			b.WriteRune(r)
		}
		if b.Len() >= 64 {
			break
		}
	}
	return b.String()
}
func render(a []sample, c settings) string {
	var b strings.Builder
	b.WriteString("HDR ")
	valid, miss := 0, 0
	for i := len(a) - 1; i >= 0; i-- {
		s := a[i]
		if !s.Meta.Available {
			b.WriteString("?")
			continue
		}
		valid++
		if (!s.HasEnabled && !s.HasFaster) || (c.Rule == "either-missing" && (!s.HasEnabled || !s.HasFaster)) {
			miss++
			b.WriteString("×")
		} else {
			b.WriteString("●")
		}
	}
	if valid > 0 {
		fmt.Fprintf(&b, " ×%d/%d %d%%", miss, valid, (100*miss+valid/2)/valid)
	} else {
		b.WriteString(" —")
	}
	if len(a) > 0 {
		s := a[0]
		if c.Top {
			if s.Meta.Top != nil {
				fmt.Fprintf(&b, " · top_p=%g", *s.Meta.Top)
			} else {
				b.WriteString(" · top_p=?")
			}
		}
		if c.Server && s.Meta.Server != "" {
			b.WriteString(" · srv=" + safe(s.Meta.Server))
		}
	}
	return b.String()
}

type state struct {
	Thread struct {
		ID    string `json:"id"`
		Model struct {
			ID    string `json:"id"`
			Name  string `json:"display_name"`
			Level string `json:"reasoning_level"`
		} `json:"model"`
		Usage struct {
			Context struct {
				Used *int `json:"used_percentage"`
			} `json:"context"`
		} `json:"usage"`
	} `json:"thread"`
}

func rpc(db *sql.DB, b []byte) M {
	var q struct {
		ID     json.RawMessage
		Method string
		Params struct {
			URI      string
			Protocol string                     `json:"protocolVersion"`
			Meta     map[string]json.RawMessage `json:"_meta"`
		}
	}
	if json.Unmarshal(b, &q) != nil || len(q.ID) == 0 {
		return nil
	}
	out := M{"jsonrpc": "2.0", "id": q.ID}
	switch q.Method {
	case "initialize":
		out["result"] = M{"protocolVersion": q.Params.Protocol, "capabilities": M{"tools": M{}, "resources": M{}}, "serverInfo": M{"name": "codex-health", "version": "1.1.0"}}
	case "ping":
		out["result"] = M{}
	case "tools/list":
		out["result"] = M{"tools": []M{{"name": "statusline", "description": "Local Codex status line display", "inputSchema": M{"type": "object", "properties": M{}}, "_meta": M{"openai/ui": M{"entrypoints": []M{{"type": "statusline", "resourceUri": uri}}}}}}}
	case "resources/list":
		out["result"] = M{"resources": []M{{"uri": uri, "name": "statusline", "mimeType": "application/json"}}}
	case "resources/templates/list":
		out["result"] = M{"resourceTemplates": []M{}}
	case "resources/read":
		var snapshot state
		_ = json.Unmarshal(q.Params.Meta["com.openai/codex-statusline-state"], &snapshot)
		t := snapshot.Thread
		if q.Params.URI != uri || t.ID == "" {
			out["error"] = M{"code": -32602, "message": "Missing thread or invalid resource"}
			break
		}
		c := config()
		a, e := history(db, t.ID, t.Model.ID, c.Window)
		line := render(a, c)
		if e != nil {
			line = "HDR unavailable"
		}
		if t.Model.ID != "" {
			line = strings.TrimSpace(safe(t.Model.ID+" "+t.Model.Level)) + " · " + line
		}
		if u := t.Usage.Context.Used; u != nil {
			line += fmt.Sprintf(" · ctx %d%%", *u)
		}
		payload, _ := json.Marshal(M{"type": "text", "children": []string{line}})
		out["result"] = M{"contents": []M{{"uri": uri, "mimeType": "application/json", "text": string(payload)}}}
	case "tools/call":
		out["result"] = M{"content": []M{{"type": "text", "text": "Display only. Use /statusline."}}}
	default:
		out["error"] = M{"code": -32601, "message": "Unknown method"}
	}
	return out
}

var home, dir string

func run() error {
	if len(os.Args) < 2 {
		return fmt.Errorf("use collect | serve | status [thread] [model] | history [thread] [model] | watch [thread] [model] | install | uninstall | mcp enable|disable")
	}
	home = os.Getenv("CODEX_HOME")
	if home == "" {
		h, e := os.UserHomeDir()
		if e != nil {
			return e
		}
		home = filepath.Join(h, ".codex")
	}
	if !filepath.IsAbs(home) {
		return fmt.Errorf("CODEX_HOME must be absolute")
	}
	dir = filepath.Join(home, "codex-health")
	if os.Args[1] == "check-hook-only-install" {
		return nil
	}
	if os.Args[1] == "install" || os.Args[1] == "uninstall" {
		return register(os.Args[1] == "install")
	}
	if os.Args[1] == "mcp" {
		if len(os.Args) != 3 || (os.Args[2] != "enable" && os.Args[2] != "disable") {
			return fmt.Errorf("use codex-health mcp enable|disable")
		}
		return configure(os.Args[2] == "enable", true)
	}
	db, e := database()
	if e != nil {
		return e
	}
	defer db.Close()
	switch os.Args[1] {
	case "watch":
		if len(os.Args) > 4 {
			return fmt.Errorf("use codex-health watch [thread] [model]")
		}
		args := append(os.Args[2:], "", "")
		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
		defer stop()
		return watch(ctx, db, args[0], args[1], os.Stdout)
	case "collect":
		return collect(db, os.Stdin)
	case "serve":
		sc := bufio.NewScanner(os.Stdin)
		sc.Buffer(nil, 4<<20)
		enc := json.NewEncoder(os.Stdout)
		for sc.Scan() {
			if v := rpc(db, sc.Bytes()); v != nil {
				if e := enc.Encode(v); e != nil {
					return e
				}
			}
		}
		return sc.Err()
	case "status", "history":
		args := append(os.Args[2:], "", "")
		c := config()
		a, e := history(db, args[0], args[1], c.Window)
		if e != nil {
			return e
		}
		if os.Args[1] == "history" {
			return json.NewEncoder(os.Stdout).Encode(a)
		}
		fmt.Println(render(a, c))
	default:
		return fmt.Errorf("unknown command")
	}
	return nil
}
func main() {
	syscall.Umask(0077)
	if e := run(); e != nil {
		fmt.Fprintln(os.Stderr, e)
		os.Exit(1)
	}
}

const missingThreshold = 3

// Missing headers alone are normal on some WebSocket responses.
func missingMetadata(a []sample) bool {
	if len(a) < missingThreshold {
		return false
	}
	for _, s := range a[:missingThreshold] {
		m := s.Meta
		if m.Transport != "" || m.Available || m.Top != nil || m.Temperature != nil || m.Server != "" || m.Duration != 0 {
			return false
		}
	}
	return true
}

// Print snapshots on change so a pipe or terminal can follow identical consecutive scores.
func watch(ctx context.Context, db *sql.DB, thread, model string, out io.Writer) error {
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	var last, lastRequest string
	var lastAttempt int
	warned := false
	for {
		c := config()
		a, err := history(db, thread, model, max(c.Window, missingThreshold))
		if err != nil {
			return err
		}
		line, request, attempt := "Waiting for completed requests…", "", 0
		if len(a) > 0 {
			s := a[0]
			request, attempt = s.Request, s.Attempt
			line = fmt.Sprintf("%s %s %s · %s", time.UnixMilli(s.Time).Format("15:04:05"), safe(s.Thread), safe(s.Model), render(a[:min(len(a), c.Window)], c))
		}
		if line != last || request != lastRequest || attempt != lastAttempt {
			if _, err := fmt.Fprintln(out, line); err != nil {
				return err
			}
			last, lastRequest, lastAttempt = line, request, attempt
		}
		missing := missingMetadata(a)
		if missing && !warned {
			if _, err := fmt.Fprintf(out, "连续 %d 次未收到响应元数据，请检查 CODEX_RESPONSE_METADATA 和 Mod 后台服务（codex app-server daemon version）\n", missingThreshold); err != nil {
				return err
			}
		}
		warned = missing
		select {
		case <-ctx.Done():
			return nil
		case <-tick.C:
		}
	}
}
