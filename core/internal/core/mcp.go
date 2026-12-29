package core

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"
)

const mcpProtocolVersion = "2025-06-18"

var supportedMcpVersions = []string{"2025-06-18", "2025-03-26", "2024-11-05"}

type rpcRequest struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

type rpcResponse struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Result  interface{}     `json:"result,omitempty"`
	Error   *rpcError       `json:"error,omitempty"`
}

func mcpAuthToken(r *http.Request) string {
	if t := strings.TrimSpace(r.Header.Get("X-Chmlfrp-Core-Token")); t != "" {
		return t
	}
	auth := strings.TrimSpace(r.Header.Get("Authorization"))
	if len(auth) > 7 && strings.EqualFold(auth[:7], "bearer ") {
		return strings.TrimSpace(auth[7:])
	}
	if t := strings.TrimSpace(r.URL.Query().Get("token")); t != "" {
		return t
	}
	return ""
}

func writeHTTPJSON(w http.ResponseWriter, status int, v interface{}) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

// MCPHandler serves the MCP Streamable HTTP endpoint at POST /mcp.
func (c *Core) MCPHandler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Authorization, X-Chmlfrp-Core-Token, Mcp-Session-Id, Accept, MCP-Protocol-Version")
		w.Header().Set("Access-Control-Allow-Methods", "POST, OPTIONS")
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		if r.URL.Path == "/" || r.URL.Path == "" {
			w.Header().Set("Content-Type", "text/plain; charset=utf-8")
			_, _ = w.Write([]byte("chmlfrp-core MCP server. Endpoint: POST /mcp (MCP Streamable HTTP, JSON-RPC 2.0). Auth: Authorization: Bearer <token> or X-Chmlfrp-Core-Token: <token>\n"))
			return
		}
		if r.URL.Path != "/mcp" {
			http.NotFound(w, r)
			return
		}
		if r.Method != http.MethodPost {
			w.Header().Set("Allow", "POST, OPTIONS")
			writeHTTPJSON(w, http.StatusMethodNotAllowed, map[string]interface{}{"error": "method not allowed", "message": "use POST /mcp with JSON-RPC 2.0"})
			return
		}
		if !c.validToken(mcpAuthToken(r)) {
			w.Header().Set("WWW-Authenticate", "Bearer")
			writeHTTPJSON(w, http.StatusUnauthorized, map[string]interface{}{"error": "unauthorized", "message": "missing or invalid token; use Authorization: Bearer <token> or X-Chmlfrp-Core-Token: <token>"})
			return
		}
		body, err := io.ReadAll(io.LimitReader(r.Body, 4<<20))
		if err != nil {
			writeHTTPJSON(w, http.StatusBadRequest, map[string]interface{}{"error": "cannot read body"})
			return
		}
		text := strings.TrimSpace(string(body))
		if text == "" {
			writeHTTPJSON(w, http.StatusBadRequest, map[string]interface{}{"error": "empty body"})
			return
		}
		if text[0] == 91 { // [
			var arr []json.RawMessage
			if err := json.Unmarshal(body, &arr); err != nil {
				writeHTTPJSON(w, http.StatusOK, &rpcResponse{JSONRPC: "2.0", ID: json.RawMessage("null"), Error: &rpcError{Code: -32700, Message: "parse error"}})
				return
			}
			var out []*rpcResponse
			for _, raw := range arr {
				if resp := c.handleRPC(raw); resp != nil {
					out = append(out, resp)
				}
			}
			if len(out) == 0 {
				w.WriteHeader(http.StatusAccepted)
				return
			}
			writeHTTPJSON(w, http.StatusOK, out)
			return
		}
		resp := c.handleRPC(body)
		if resp == nil {
			w.WriteHeader(http.StatusAccepted)
			return
		}
		writeHTTPJSON(w, http.StatusOK, resp)
	})
}

func ensureID(id json.RawMessage) json.RawMessage {
	if len(id) == 0 {
		return json.RawMessage("null")
	}
	return id
}

func (c *Core) handleRPC(raw []byte) *rpcResponse {
	var req rpcRequest
	if err := json.Unmarshal(raw, &req); err != nil {
		return &rpcResponse{JSONRPC: "2.0", ID: json.RawMessage("null"), Error: &rpcError{Code: -32700, Message: "parse error"}}
	}
	if req.JSONRPC != "2.0" || req.Method == "" {
		return &rpcResponse{JSONRPC: "2.0", ID: ensureID(req.ID), Error: &rpcError{Code: -32600, Message: "invalid request"}}
	}
	if len(req.ID) == 0 || req.Method == "notifications/initialized" || strings.HasPrefix(req.Method, "notifications/") {
		return nil
	}
	resp := &rpcResponse{JSONRPC: "2.0", ID: ensureID(req.ID)}
	switch req.Method {
	case "initialize":
		ver := mcpProtocolVersion
		var p struct {
			ProtocolVersion string `json:"protocolVersion"`
		}
		if len(req.Params) > 0 {
			_ = json.Unmarshal(req.Params, &p)
		}
		if p.ProtocolVersion != "" {
			for _, v := range supportedMcpVersions {
				if v == p.ProtocolVersion {
					ver = v
					break
				}
			}
		}
		resp.Result = map[string]interface{}{
			"protocolVersion": ver,
			"capabilities":    map[string]interface{}{"tools": map[string]interface{}{"listChanged": false}},
			"serverInfo":      map[string]interface{}{"name": "chmlfrp-core", "version": Version},
			"instructions":    "ChmlFrp 隧道管理 MCP 服务。先调用 chmlfrp_sso_login 完成 SSO 登录（按返回的 authorize_url 在浏览器登录，再把回跳地址作为 url 参数传入），然后使用 chmlfrp_tunnels / chmlfrp_start / chmlfrp_stop 等工具；chmlfrp_run 可直接转发官方一键启动命令，无需登录。",
		}
	case "ping":
		resp.Result = map[string]interface{}{}
	case "tools/list":
		tools := c.Tools()
		list := make([]map[string]interface{}, 0, len(tools))
		for _, t := range tools {
			list = append(list, map[string]interface{}{"name": t.Name, "description": t.Description, "inputSchema": t.InputSchema})
		}
		resp.Result = map[string]interface{}{"tools": list}
	case "tools/call":
		var p struct {
			Name      string                 `json:"name"`
			Arguments map[string]interface{} `json:"arguments"`
		}
		if err := json.Unmarshal(req.Params, &p); err != nil || p.Name == "" {
			resp.Error = &rpcError{Code: -32602, Message: "invalid params: tools/call requires name"}
			return resp
		}
		val, err := c.CallTool(p.Name, p.Arguments)
		if err != nil {
			resp.Result = map[string]interface{}{
				"content": []map[string]string{{"type": "text", "text": err.Error()}},
				"isError": true,
			}
			return resp
		}
		text, _ := json.MarshalIndent(val, "", "  ")
		resp.Result = map[string]interface{}{
			"content": []map[string]string{{"type": "text", "text": string(text)}},
			"isError": false,
		}
	case "resources/list":
		resp.Result = map[string]interface{}{"resources": []interface{}{}}
	case "prompts/list":
		resp.Result = map[string]interface{}{"prompts": []interface{}{}}
	default:
		resp.Error = &rpcError{Code: -32601, Message: "method not found: " + req.Method}
	}
	return resp
}
