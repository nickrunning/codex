package main

import (
	"encoding/json"
	"fmt"
	"github.com/pelletier/go-toml/v2"
	"strings"
	"testing"
)

func TestRegister(t *testing.T) {
	home = t.TempDir()
	exe := "/tmp/user's data/codex-health"
	old := "# preserved\n[hooks.state.example]\nenabled = true\n[tui]\nstatus_line = ['model']\n[mcp_servers.other]\ncommand='other'\n"
	data, err := editConfig([]byte(old), exe, true)
	if err != nil {
		t.Fatal(err)
	}
	var cfg M
	if err = toml.Unmarshal(data, &cfg); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), "status_line_provider") || cfg["env"] != nil || cfg["mcp_servers"].(M)["codex-health"].(M)["env"].(M)["CODEX_HOME"] != home {
		t.Fatal(string(data))
	}
	again, err := editConfig(data, exe, true)
	if err != nil || string(data) != string(again) {
		t.Fatal(err)
	}
	back, err := editConfig(again, exe, false)
	if err != nil || strings.TrimSpace(string(back)) != strings.TrimSpace(old) {
		t.Fatal(string(back), err)
	}
	h := []byte(`{"hooks":{"PostModelRequest":[{"hooks":[{"command":"existing","type":"command"}]}]}}`)
	h, err = editHooks(h, "custom", true)
	if err != nil {
		t.Fatal(err)
	}
	h, err = editHooks(h, "custom", true)
	if err != nil || strings.Count(string(h), "custom") != 1 {
		t.Fatal(err)
	}
	h, err = editHooks(h, "custom", false)
	if err != nil || !strings.Contains(string(h), "existing") || strings.Contains(string(h), "custom") {
		t.Fatal(err)
	}
}
func TestCollector(t *testing.T) {
	dir = t.TempDir()
	db, err := database()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	for i := 0; i < 23; i++ {
		h := M{}
		if i%2 == 0 {
			h[enabled] = "false"
		}
		if i == 21 {
			h[faster] = "a"
		}
		b, _ := json.Marshal(M{"hook_event_name": "PostModelRequest", "kind": "sampling", "status": "completed", "model": "m", "thread_id": "t", "request_id": fmt.Sprint(i), "attempt_number": 1, "response_metadata": M{"top_p": 0.93, "headers_available": i != 22, "headers": h}, "cwd": "private"})
		for j := 0; j < 2; j++ {
			if err = collect(db, strings.NewReader(string(b))); err != nil {
				t.Fatal(err)
			}
		}
	}
	for _, tc := range []struct {
		thread, model string
		n, want       int
	}{{"t", "m", 100, 23}, {"t", "m", 10, 10}, {"t", "m", 20, 20}, {"t", "other", 10, 0}, {"sub", "m", 10, 0}} {
		a, e := history(db, tc.thread, tc.model, tc.n)
		if e != nil || len(a) != tc.want {
			t.Fatal(e, len(a))
		}
	}
	out := rpc(db, []byte(`{"id":1,"method":"resources/read","params":{"uri":"ui://codex-health/footer","_meta":{"progressToken":2,"com.openai/codex-statusline-state":{"thread":{"id":"t","model":{"id":"m"}}}}}}`))
	b, _ := json.Marshal(out)
	if !strings.Contains(string(b), "●●? ×4/9 44%") || !strings.Contains(string(b), "top_p=0.93") || strings.Contains(string(b), "private") {
		t.Fatal(string(b))
	}
	if rpc(db, []byte(`{"method":"notifications/initialized"}`)) != nil {
		t.Fatal("notifications must have no reply")
	}
}

func TestInstallInline(t *testing.T) {
	home = t.TempDir()
	dir = home + "/codex-health"
	p := home + "/config.toml"
	if e := save(p, []byte("[tui]\nstatus_line = ['model']\n[[hooks.Stop]]\nhooks = [{type='command',command='existing'}]\n")); e != nil {
		t.Fatal(e)
	}
	for _, add := range []bool{true, true, false} {
		if e := register(add); e != nil {
			t.Fatal(e)
		}
		b, e := read(p)
		if e != nil || !strings.HasPrefix(string(b), "[tui]\nstatus_line = ['model']\n") || strings.Contains(string(b), "mcp_servers") || !strings.Contains(string(b), "existing") || strings.Count(string(b), "[[hooks.PostModelRequest]]") != map[bool]int{true: 1, false: 0}[add] {
			t.Fatal(string(b), e)
		}
	}
}

func TestTrustStateAfterInstall(t *testing.T) {
	home = t.TempDir()
	b, e := editConfig(nil, "/tmp/example", true)
	if e != nil {
		t.Fatal(e)
	}
	s := strings.Replace(string(b), "# codex-health mcp end", "\n[hooks.state.other]\nenabled = true\n# codex-health mcp end", 1)
	result, e := editConfig([]byte(s), "/tmp/example", false)
	if e != nil || !strings.Contains(string(result), "[hooks.state.other]") || strings.Contains(string(result), "mcp_servers.codex-health") {
		t.Fatal(string(result), e)
	}
}
