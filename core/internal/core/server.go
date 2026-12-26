package core

import (
	"encoding/json"
	"io"
	"net/http"
	"strconv"
	"strings"
)

func writeJSON(w http.ResponseWriter, status int, v interface{}) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(v)
}

func readBodyJSON(r *http.Request, v interface{}) error {
	if r.Body == nil {
		return nil
	}
	b, err := io.ReadAll(io.LimitReader(r.Body, 4<<20))
	if err != nil || len(b) == 0 {
		return err
	}
	return json.Unmarshal(b, v)
}

func extractToken(r *http.Request) string {
	if t := strings.TrimSpace(r.Header.Get("X-Chmlfrp-Core-Token")); t != "" {
		return t
	}
	auth := strings.TrimSpace(r.Header.Get("Authorization"))
	if strings.HasPrefix(strings.ToLower(auth), "bearer ") {
		return strings.TrimSpace(auth[7:])
	}
	return ""
}

// chmlToken reads the per-request ChmlFrp SSO access token (never stored on disk).
func chmlToken(r *http.Request, bodyToken string) string {
	if bodyToken != "" {
		return bodyToken
	}
	return strings.TrimSpace(r.Header.Get("X-Chmlfrp-Token"))
}

func (c *Core) Handler() http.Handler {
	mux := http.NewServeMux()

	// Public liveness check (no secrets exposed). Reports whether provided token is valid.
	mux.HandleFunc("/api/ping", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, map[string]interface{}{
			"ok": true, "service": "chmlfrp-core", "version": Version,
			"token_valid": c.validToken(extractToken(r)),
		})
	})

	// Exchange persistent renew_token for a session token
	mux.HandleFunc("/api/auth/renew", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeJSON(w, 405, map[string]interface{}{"ok": false, "error": "POST only"})
			return
		}
		var b struct {
			RenewToken string `json:"renew_token"`
		}
		_ = readBodyJSON(r, &b)
		rt := b.RenewToken
		if rt == "" {
			rt = strings.TrimSpace(r.Header.Get("X-Chmlfrp-Core-Token"))
		}
		if !c.validRenew(rt) {
			writeJSON(w, http.StatusUnauthorized, map[string]interface{}{"ok": false, "error": "renew_token 无效"})
			return
		}
		sess, _ := c.Tokens()
		writeJSON(w, 200, map[string]interface{}{"ok": true, "session_token": sess, "token": sess})
	})

	auth := func(next http.HandlerFunc) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			if !c.validToken(extractToken(r)) {
				writeJSON(w, http.StatusUnauthorized, map[string]interface{}{"ok": false, "error": "未认证或核心令牌无效（请更新连接地址）"})
				return
			}
			next(w, r)
		}
	}

	mux.HandleFunc("/api/auth/revoke", auth(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeJSON(w, 405, map[string]interface{}{"ok": false, "error": "POST only"})
			return
		}
		sess, renew := c.RotateTokens()
		writeJSON(w, 200, map[string]interface{}{"ok": true, "session_token": sess, "renew_token": renew})
	}))

	mux.HandleFunc("/api/status", auth(func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 200, map[string]interface{}{
			"ok": true, "version": Version, "port": c.opt.Port, "data_dir": c.dataDir,
			"frpc_path": c.frpcPath, "instances": c.mgr.List(),
		})
	}))

	mux.HandleFunc("/api/instances", auth(func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 200, map[string]interface{}{"ok": true, "list": c.mgr.List()})
	}))

	mux.HandleFunc("/api/start", auth(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeJSON(w, 405, map[string]interface{}{"ok": false, "error": "POST only"})
			return
		}
		var req StartRequest
		if err := readBodyJSON(r, &req); err != nil {
			writeJSON(w, 400, map[string]interface{}{"ok": false, "error": "请求体 JSON 无效: " + err.Error()})
			return
		}
		res, err := c.StartTunnels(req, chmlToken(r, req.AccessToken))
		if err != nil {
			writeJSON(w, 200, map[string]interface{}{"ok": false, "error": err.Error()})
			return
		}
		writeJSON(w, 200, map[string]interface{}{"ok": true, "result": res})
	}))

	mux.HandleFunc("/api/stop", auth(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeJSON(w, 405, map[string]interface{}{"ok": false, "error": "POST only"})
			return
		}
		var b struct {
			Key string `json:"key"`
			ID  string `json:"id"`
		}
		_ = readBodyJSON(r, &b)
		key := b.Key
		if key == "" {
			key = b.ID
		}
		if key == "" {
			key = "all"
		}
		_, err := c.mgr.Stop(key)
		if err != nil {
			writeJSON(w, 200, map[string]interface{}{"ok": false, "error": err.Error()})
			return
		}
		writeJSON(w, 200, map[string]interface{}{"ok": true})
	}))

	mux.HandleFunc("/api/restart", auth(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeJSON(w, 405, map[string]interface{}{"ok": false, "error": "POST only"})
			return
		}
		var b struct {
			Key string `json:"key"`
		}
		_ = readBodyJSON(r, &b)
		inst, err := c.mgr.Restart(b.Key)
		if err != nil {
			writeJSON(w, 200, map[string]interface{}{"ok": false, "error": err.Error()})
			return
		}
		writeJSON(w, 200, map[string]interface{}{"ok": true, "instance": inst})
	}))

	mux.HandleFunc("/api/logs", auth(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		key := q.Get("key")
		if key == "" {
			key = q.Get("id")
		}
		n, _ := strconv.Atoi(q.Get("lines"))
		log, err := c.mgr.Logs(key, n)
		if err != nil {
			writeJSON(w, 200, map[string]interface{}{"ok": false, "error": err.Error()})
			return
		}
		writeJSON(w, 200, map[string]interface{}{"ok": true, "log": log})
	}))

	// Official ChmlFrp v2 API operations
	mux.HandleFunc("/api/tunnels", auth(func(w http.ResponseWriter, r *http.Request) {
		tok := chmlToken(r, "")
		if tok == "" {
			writeJSON(w, 200, map[string]interface{}{"ok": false, "error": "缺少 access_token"})
			return
		}
		list, err := c.api.ListTunnels(tok)
		if err != nil {
			writeJSON(w, 200, map[string]interface{}{"ok": false, "error": err.Error()})
			return
		}
		writeJSON(w, 200, map[string]interface{}{"ok": true, "list": list})
	}))

	mux.HandleFunc("/api/nodes", auth(func(w http.ResponseWriter, r *http.Request) {
		list, err := c.api.ListNodes()
		if err != nil {
			writeJSON(w, 200, map[string]interface{}{"ok": false, "error": err.Error()})
			return
		}
		stats, _ := c.api.NodeStats()
		writeJSON(w, 200, map[string]interface{}{"ok": true, "list": list, "stats": stats})
	}))

	mux.HandleFunc("/api/tunnel_config", auth(func(w http.ResponseWriter, r *http.Request) {
		tok := chmlToken(r, "")
		if tok == "" {
			writeJSON(w, 200, map[string]interface{}{"ok": false, "error": "缺少 access_token"})
			return
		}
		q := r.URL.Query()
		var names []string
		if tn := q.Get("tunnel_names"); tn != "" {
			names = strings.Split(tn, ",")
		}
		cfg, err := c.api.TunnelConfig(tok, q.Get("node"), names)
		if err != nil {
			writeJSON(w, 200, map[string]interface{}{"ok": false, "error": err.Error()})
			return
		}
		writeJSON(w, 200, map[string]interface{}{"ok": true, "config": cfg})
	}))

	mux.HandleFunc("/api/tunnels/create", auth(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeJSON(w, 405, map[string]interface{}{"ok": false, "error": "POST only"})
			return
		}
		var b map[string]interface{}
		_ = readBodyJSON(r, &b)
		tok := chmlToken(r, "")
		out, err := c.api.CreateTunnel(tok, b)
		if err != nil {
			writeJSON(w, 200, map[string]interface{}{"ok": false, "error": err.Error()})
			return
		}
		writeJSON(w, 200, map[string]interface{}{"ok": true, "data": out})
	}))

	mux.HandleFunc("/api/tunnels/update", auth(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeJSON(w, 405, map[string]interface{}{"ok": false, "error": "POST only"})
			return
		}
		var b map[string]interface{}
		_ = readBodyJSON(r, &b)
		tok := chmlToken(r, "")
		out, err := c.api.UpdateTunnel(tok, b)
		if err != nil {
			writeJSON(w, 200, map[string]interface{}{"ok": false, "error": err.Error()})
			return
		}
		writeJSON(w, 200, map[string]interface{}{"ok": true, "data": out})
	}))

	mux.HandleFunc("/api/tunnels/delete", auth(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeJSON(w, 405, map[string]interface{}{"ok": false, "error": "POST only"})
			return
		}
		var b struct {
			ID       string `json:"id"`
			TunnelID string `json:"tunnelid"`
		}
		_ = readBodyJSON(r, &b)
		id := b.ID
		if id == "" {
			id = b.TunnelID
		}
		if id == "" {
			writeJSON(w, 200, map[string]interface{}{"ok": false, "error": "缺少隧道 id"})
			return
		}
		out, err := c.api.DeleteTunnel(chmlToken(r, ""), id)
		if err != nil {
			writeJSON(w, 200, map[string]interface{}{"ok": false, "error": err.Error()})
			return
		}
		writeJSON(w, 200, map[string]interface{}{"ok": true, "data": out})
	}))

	return mux
}
