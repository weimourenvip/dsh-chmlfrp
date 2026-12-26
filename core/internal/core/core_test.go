package core

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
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

func TestHTTPFlow(t *testing.T) {
	fakeBin := t.TempDir() + "/fake-frpc"
	script := "#!/bin/sh\necho FAKE_FRPC \"$@\"\nsleep 30\n"
	if err := os.WriteFile(fakeBin, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}

	mux := http.NewServeMux()
	mux.HandleFunc("/userinfo", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer good-at" {
			w.Write([]byte("{\"state\":\"error\",\"msg\":\"bad token\"}"))
			return
		}
		w.Write([]byte("{\"code\":200,\"state\":\"success\",\"data\":{\"usertoken\":\"ut-secret-1\",\"username\":\"tester\"}}"))
	})
	mux.HandleFunc("/tunnel", func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte("{\"code\":200,\"state\":\"success\",\"data\":[{\"id\":101,\"name\":\"mc\",\"node\":\"node-a\",\"type\":\"tcp\",\"state\":\"online\"}]}"))
	})
	mux.HandleFunc("/tunnel_config", func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte("{\"code\":200,\"state\":\"success\",\"data\":\"[common]\\nserver_addr = 127.0.0.1\\n\"}"))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	c, err := NewCore(Options{DataDir: t.TempDir(), FrpcPath: fakeBin, APIBase: srv.URL, Port: 19600})
	if err != nil {
		t.Fatal(err)
	}
	sess, renew := c.Tokens()
	if sess == renew || len(renew) < 32 {
		t.Fatal("bad tokens")
	}

	ts := httptest.NewServer(c.Handler())
	defer ts.Close()
	resp, _ := http.Get(ts.URL + "/api/status")
	if resp.StatusCode != 401 {
		t.Fatalf("expected 401, got %d", resp.StatusCode)
	}
	resp.Body.Close()

	r2, err := http.Post(ts.URL+"/api/auth/renew", "application/json", strings.NewReader("{\"renew_token\":\""+renew+"\"}"))
	if err != nil || r2.StatusCode != 200 {
		t.Fatalf("renew failed: %v", err)
	}
	r2.Body.Close()

	call := func(method, path, body string, chmlTok string) map[string]interface{} {
		req, _ := http.NewRequest(method, ts.URL+path, strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+sess)
		if chmlTok != "" {
			req.Header.Set("X-Chmlfrp-Token", chmlTok)
		}
		r, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer r.Body.Close()
		var m map[string]interface{}
		_ = json.NewDecoder(r.Body).Decode(&m)
		return m
	}

	m := call("POST", "/api/start", "{\"mode\":\"args\",\"ids\":[101,102],\"access_token\":\"good-at\"}", "")
	if m["ok"] != true {
		t.Fatalf("start failed: %v", m)
	}
	time.Sleep(300 * time.Millisecond)
	m = call("GET", "/api/instances", "", "")
	list := m["list"].([]interface{})
	if len(list) != 1 {
		t.Fatalf("expected 1 instance, got %d", len(list))
	}
	key := list[0].(map[string]interface{})["key"].(string)
	b, _ := json.Marshal(list[0])
	if strings.Contains(string(b), "ut-secret-1") {
		t.Fatalf("usertoken leaked in list: %s", string(b))
	}

	lm := call("GET", "/api/logs?key="+key+"&lines=10", "", "")
	if !strings.Contains(lm["log"].(string), "FAKE_FRPC") {
		t.Fatalf("unexpected log: %v", lm)
	}

	sm := call("POST", "/api/stop", "{\"key\":\""+key+"\"}", "")
	if sm["ok"] != true {
		t.Fatalf("stop failed: %v", sm)
	}
}
