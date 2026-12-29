package core

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestSplitCommand(t *testing.T) {
	args, err := SplitCommand("frpc -u 'tok en' -p 123,456")
	if err != nil || len(args) != 5 || args[2] != "tok en" {
		t.Fatalf("unexpected: %v %v", args, err)
	}
	if _, err := SplitCommand("frpc 'unclosed"); err == nil {
		t.Fatal("expected quote error")
	}
}

func TestParseFrpcCommand(t *testing.T) {
	cases := []struct{ in, want string }{
		{"frpc.exe -u abc -p 12", "-u abc -p 12"},
		{"chmod +x frpc && ./frpc -u tok -p 1,2", "-u tok -p 1,2"},
		{"nohup ./frpc -u tok -p 1 > out.log 2>&1 &", "-u tok -p 1"},
		{"-u abc -p 99", "-u abc -p 99"},
	}
	for _, tc := range cases {
		args, err := ParseFrpcCommand(tc.in)
		if err != nil {
			t.Fatalf("%q: %v", tc.in, err)
		}
		if got := strings.Join(args, " "); got != tc.want {
			t.Fatalf("ParseFrpcCommand(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestMaskArgs(t *testing.T) {
	got := strings.Join(maskArgs([]string{"-u", "secretusertoken123", "-p", "5"}), " ")
	if strings.Contains(got, "secretusertoken123") || !strings.Contains(got, "-p 5") {
		t.Fatalf("bad mask: %s", got)
	}
}

func TestParseSSOCallback(t *testing.T) {
	at, rt, exp, err := ParseSSOCallback("https://example.com/#access_token=at1&refresh_token=rt1&expires_at=1700000000")
	if err != nil || at != "at1" || rt != "rt1" || exp != 1700000000000 {
		t.Fatalf("got %q %q %d %v", at, rt, exp, err)
	}
	if _, _, _, err := ParseSSOCallback("https://example.com/"); err == nil {
		t.Fatal("expected error for missing token")
	}
}

func TestMCPFlow(t *testing.T) {
	fakeBin := t.TempDir() + "/fake-frpc"
	script := "#!/bin/sh\necho FAKE_FRPC \"$@\"\nsleep 30\n"
	if err := os.WriteFile(fakeBin, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}

	mux := http.NewServeMux()
	mux.HandleFunc("/userinfo", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer good-at" {
			_, _ = w.Write([]byte("{\"state\":\"error\",\"msg\":\"bad token\"}"))
			return
		}
		_, _ = w.Write([]byte("{\"code\":200,\"state\":\"success\",\"data\":{\"id\":1,\"username\":\"tester\",\"email\":\"t@example.com\",\"usertoken\":\"ut-1\"}}"))
	})
	mux.HandleFunc("/tunnel", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("{\"code\":200,\"state\":\"success\",\"data\":[{\"id\":101,\"name\":\"demo\",\"node\":\"node-a\",\"type\":\"tcp\",\"state\":\"online\"}]}"))
	})
	mux.HandleFunc("/tunnel_config", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("{\"code\":200,\"state\":\"success\",\"data\":\"[common]\\nserver_addr = 127.0.0.1\\n\"}"))
	})
	deletedID := ""
	mux.HandleFunc("/delete_tunnel", func(w http.ResponseWriter, r *http.Request) {
		deletedID = r.URL.Query().Get("tunnelid")
		_, _ = w.Write([]byte("{\"code\":200,\"state\":\"success\",\"data\":{}}"))
	})
	mux.HandleFunc("/sso/refresh", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("{\"success\":true,\"data\":{\"access_token\":\"good-at\",\"refresh_token\":\"rt-2\",\"expires_at\":4102444800000}}"))
	})
	mux.HandleFunc("/sso/logout", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("{\"success\":true}"))
	})
	apiSrv := httptest.NewServer(mux)
	defer apiSrv.Close()

	dataDir := t.TempDir()
	c, err := NewCore(Options{DataDir: dataDir, FrpcPath: fakeBin, APIBase: apiSrv.URL, Port: 19600})
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(c.MCPHandler())
	defer ts.Close()
	token := c.Token()

	post := func(body string, auth string) (int, string) {
		req, _ := http.NewRequest(http.MethodPost, ts.URL+"/mcp", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Accept", "application/json, text/event-stream")
		if auth != "" {
			req.Header.Set("Authorization", "Bearer "+auth)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, string(b)
	}

	// 1) unauthorized
	if code, _ := post("{\"jsonrpc\":\"2.0\",\"id\":1,\"method\":\"initialize\",\"params\":{}}", ""); code != 401 {
		t.Fatalf("expected 401 got %d", code)
	}

	// 2) initialize
	code, body := post("{\"jsonrpc\":\"2.0\",\"id\":1,\"method\":\"initialize\",\"params\":{\"protocolVersion\":\"2025-06-18\",\"capabilities\":{},\"clientInfo\":{\"name\":\"test\",\"version\":\"1\"}}}", token)
	if code != 200 || !strings.Contains(body, "chmlfrp-core") || !strings.Contains(body, "protocolVersion") {
		t.Fatalf("initialize failed: %d %s", code, body)
	}

	// 3) notification -> 202
	if code, _ := post("{\"jsonrpc\":\"2.0\",\"method\":\"notifications/initialized\"}", token); code != 202 {
		t.Fatalf("expected 202 got %d", code)
	}

	// 4) tools/list
	_, body = post("{\"jsonrpc\":\"2.0\",\"id\":2,\"method\":\"tools/list\",\"params\":{}}", token)
	for _, name := range []string{"chmlfrp_tunnels", "chmlfrp_sso_login", "chmlfrp_start", "chmlfrp_run"} {
		if !strings.Contains(body, name) {
			t.Fatalf("tools/list missing %s", name)
		}
	}

	callTool := func(name string, args map[string]interface{}) (bool, string) {
		payload, _ := json.Marshal(map[string]interface{}{
			"jsonrpc": "2.0", "id": 10, "method": "tools/call",
			"params": map[string]interface{}{"name": name, "arguments": args},
		})
		_, b := post(string(payload), token)
		var rr struct {
			Result struct {
				Content []struct {
					Type string `json:"type"`
					Text string `json:"text"`
				} `json:"content"`
				IsError bool `json:"isError"`
			} `json:"result"`
			Error *struct {
				Code    int    `json:"code"`
				Message string `json:"message"`
			} `json:"error"`
		}
		if err := json.Unmarshal([]byte(b), &rr); err != nil {
			t.Fatalf("callTool %s unmarshal: %v | %s", name, err, b)
		}
		text := ""
		if len(rr.Result.Content) > 0 {
			text = rr.Result.Content[0].Text
		}
		return rr.Result.IsError, text
	}

	// sso_login without url returns authorize_url
	isErr, txt := callTool("chmlfrp_sso_login", nil)
	if isErr || !strings.Contains(txt, "authorize_url") {
		t.Fatalf("sso_login prompt: %s", txt)
	}
	// sso_login with callback url
	futureMs := time.Now().Add(time.Hour).UnixMilli()
	cb := "https://example.com/#access_token=good-at&refresh_token=rt-1&expires_at=" + strconv.FormatInt(futureMs, 10)
	isErr, txt = callTool("chmlfrp_sso_login", map[string]interface{}{"url": cb})
	if isErr || !strings.Contains(txt, "tester") {
		t.Fatalf("sso_login failed: %s", txt)
	}
	st, err := os.Stat(filepath.Join(dataDir, "sso.json"))
	if err != nil || st.Size() == 0 {
		t.Fatalf("sso.json missing: %v", err)
	}

	// tunnels
	isErr, txt = callTool("chmlfrp_tunnels", nil)
	if isErr || !strings.Contains(txt, "demo") {
		t.Fatalf("tunnels: %s", txt)
	}

	// start (args mode)
	isErr, txt = callTool("chmlfrp_start", map[string]interface{}{"ids": "101"})
	if isErr {
		t.Fatalf("start: %s", txt)
	}
	var startOut struct {
		Instances []struct {
			Key string `json:"key"`
		} `json:"instances"`
		Mode string `json:"mode"`
	}
	if err := json.Unmarshal([]byte(txt), &startOut); err != nil || len(startOut.Instances) == 0 {
		t.Fatalf("start out: %s (%v)", txt, err)
	}
	key := startOut.Instances[0].Key
	time.Sleep(350 * time.Millisecond)

	isErr, txt = callTool("chmlfrp_instances", nil)
	if isErr || !strings.Contains(txt, "\"running\": true") {
		t.Fatalf("instances: %s", txt)
	}
	isErr, txt = callTool("chmlfrp_logs", map[string]interface{}{"key": key, "lines": 10})
	if isErr || !strings.Contains(txt, "FAKE_FRPC") {
		t.Fatalf("logs: %s", txt)
	}
	isErr, txt = callTool("chmlfrp_stop", map[string]interface{}{"all": true})
	if isErr {
		t.Fatalf("stop: %s", txt)
	}

	// delete
	isErr, txt = callTool("chmlfrp_delete", map[string]interface{}{"id": "101"})
	if isErr || deletedID != "101" {
		t.Fatalf("delete: %q %s", deletedID, txt)
	}

	// sso status / logout
	isErr, txt = callTool("chmlfrp_sso_status", nil)
	if isErr || !strings.Contains(txt, "\"logged_in\": true") {
		t.Fatalf("sso status: %s", txt)
	}
	isErr, txt = callTool("chmlfrp_sso_logout", nil)
	if isErr {
		t.Fatalf("sso logout: %s", txt)
	}
	isErr, txt = callTool("chmlfrp_sso_status", nil)
	if isErr || !strings.Contains(txt, "\"logged_in\": false") {
		t.Fatalf("sso status after logout: %s", txt)
	}

	// unknown tool
	isErr, _ = callTool("chmlfrp_nope", nil)
	if !isErr {
		t.Fatal("expected unknown tool isError")
	}
}
