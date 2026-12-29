package core

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// ChmlClient calls the official ChmlFrp v2 API (https://cf-v2.uapis.cn).
// Access tokens are used per request and never persisted by core.
type ChmlClient struct {
	base string
	hc   *http.Client
}

func NewChmlClient(base string) *ChmlClient {
	return &ChmlClient{
		base: strings.TrimRight(base, "/"),
		hc:   &http.Client{Timeout: 25 * time.Second},
	}
}

type chmlResp struct {
	Code  int             `json:"code"`
	State string          `json:"state"`
	Msg   string          `json:"msg"`
	Data  json.RawMessage `json:"data"`
}

func (ch *ChmlClient) do(method, path string, query url.Values, form url.Values, body interface{}, bearer string, out interface{}) error {
	u := ch.base + "/" + strings.TrimLeft(path, "/")
	if len(query) > 0 {
		u += "?" + query.Encode()
	}
	var reader io.Reader
	if form != nil {
		reader = strings.NewReader(form.Encode())
	} else if body != nil {
		b, _ := json.Marshal(body)
		reader = bytes.NewReader(b)
	}
	req, err := http.NewRequest(method, u, reader)
	if err != nil {
		return err
	}
	if bearer != "" {
		req.Header.Set("Authorization", "Bearer "+bearer)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	} else if form != nil {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	resp, err := ch.hc.Do(req)
	if err != nil {
		return fmt.Errorf("请求官方 API 失败: %w", err)
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
	if err != nil {
		return err
	}
	var cr chmlResp
	if err := json.Unmarshal(b, &cr); err != nil {
		return fmt.Errorf("API 返回非 JSON (HTTP %d): %s", resp.StatusCode, truncate(string(b), 200))
	}
	if cr.State != "" && cr.State != "success" {
		return errors.New(nonEmpty(cr.Msg, "接口返回失败"))
	}
	if cr.State == "" && cr.Code != 0 && cr.Code != 200 {
		return errors.New(nonEmpty(cr.Msg, fmt.Sprintf("接口错误 (code %d)", cr.Code)))
	}
	if resp.StatusCode >= 400 {
		return errors.New(nonEmpty(cr.Msg, fmt.Sprintf("HTTP %d", resp.StatusCode)))
	}
	if out != nil {
		if len(cr.Data) > 0 {
			return json.Unmarshal(cr.Data, out)
		}
		return json.Unmarshal(b, out)
	}
	return nil
}

func nonEmpty(a, b string) string {
	if a != "" {
		return a
	}
	return b
}
func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "..."
}

type UserInfo struct {
	ID        interface{} `json:"id"`
	Username  string      `json:"username"`
	UserToken string      `json:"usertoken"`
	Email     string      `json:"email"`
	UserGroup string      `json:"usergroup"`
	Realname  string      `json:"realname"`
	Tunnel    int         `json:"tunnel"`
	Raw       interface{} `json:"-"`
}

func (ch *ChmlClient) UserInfo(accessToken string) (*UserInfo, error) {
	var raw map[string]interface{}
	if err := ch.do(http.MethodGet, "/userinfo", nil, nil, nil, accessToken, &raw); err != nil {
		return nil, err
	}
	b, _ := json.Marshal(raw)
	var u UserInfo
	_ = json.Unmarshal(b, &u)
	u.Raw = raw
	if u.UserToken == "" {
		return nil, errors.New("userinfo 未返回 usertoken")
	}
	return &u, nil
}

type Tunnel struct {
	ID        int    `json:"id"`
	Name      string `json:"name"`
	Node      string `json:"node"`
	NodeState string `json:"nodestate"`
	Type      string `json:"type"`
	LocalIP   string `json:"localip"`
	LocalPort int    `json:"nport"`
	Remote    string `json:"dorp"`
	IP        string `json:"ip"`
	State     string `json:"state"`
	Uptime    string `json:"uptime"`
	CurConns  int    `json:"cur_conns"`
	Extra     string `json:"ap"`
}

func (ch *ChmlClient) ListTunnels(accessToken string) ([]Tunnel, error) {
	var list []Tunnel
	if err := ch.do(http.MethodGet, "/tunnel", nil, nil, nil, accessToken, &list); err != nil {
		return nil, err
	}
	return list, nil
}

func (ch *ChmlClient) TunnelConfig(accessToken, node string, names []string) (string, error) {
	q := url.Values{}
	if node != "" {
		q.Set("node", node)
	}
	if len(names) > 0 {
		q.Set("tunnel_names", strings.Join(names, ","))
	}
	var cfg string
	if err := ch.do(http.MethodGet, "/tunnel_config", q, nil, nil, accessToken, &cfg); err != nil {
		return "", err
	}
	if strings.TrimSpace(cfg) == "" {
		return "", errors.New("生成配置为空")
	}
	return cfg, nil
}

func (ch *ChmlClient) CreateTunnel(accessToken string, p map[string]interface{}) (interface{}, error) {
	body := map[string]interface{}{
		"tunnelname":  p["tunnelname"],
		"node":        p["node"],
		"porttype":    nonEmptyStr(p["porttype"], "tcp"),
		"localip":     nonEmptyStr(p["localip"], "127.0.0.1"),
		"localport":   p["localport"],
		"encryption":  toBool(p["encryption"]),
		"compression": toBool(p["compression"]),
		"extraparams": nonEmptyStr(p["extraparams"], ""),
	}
	if body["porttype"] == "tcp" || body["porttype"] == "udp" {
		body["remoteport"] = p["remoteport"]
	} else {
		body["banddomain"] = nonEmptyStr(p["banddomain"], "")
	}
	var out interface{}
	if err := ch.do(http.MethodPost, "/create_tunnel", nil, nil, body, accessToken, &out); err != nil {
		return nil, err
	}
	return out, nil
}

func (ch *ChmlClient) UpdateTunnel(accessToken string, p map[string]interface{}) (interface{}, error) {
	form := url.Values{}
	form.Set("tunnelid", fmt.Sprint(p["tunnelid"]))
	form.Set("tunnelname", nonEmptyStr(p["tunnelname"], ""))
	form.Set("node", nonEmptyStr(p["node"], ""))
	pt := nonEmptyStr(p["porttype"], "tcp")
	form.Set("porttype", pt)
	form.Set("localip", nonEmptyStr(p["localip"], ""))
	form.Set("localport", fmt.Sprint(p["localport"]))
	if toBool(p["encryption"]) {
		form.Set("encryption", "true")
	} else {
		form.Set("encryption", "false")
	}
	if toBool(p["compression"]) {
		form.Set("compression", "true")
	} else {
		form.Set("compression", "false")
	}
	form.Set("extraparams", nonEmptyStr(p["extraparams"], ""))
	if pt == "tcp" || pt == "udp" {
		form.Set("remoteport", fmt.Sprint(p["remoteport"]))
	} else {
		form.Set("banddomain", nonEmptyStr(p["banddomain"], ""))
	}
	var out interface{}
	if err := ch.do(http.MethodPost, "/update_tunnel", nil, form, nil, accessToken, &out); err != nil {
		return nil, err
	}
	return out, nil
}

func (ch *ChmlClient) DeleteTunnel(accessToken, tunnelID string) (interface{}, error) {
	q := url.Values{}
	q.Set("tunnelid", tunnelID)
	var out interface{}
	if err := ch.do(http.MethodGet, "/delete_tunnel", q, nil, nil, accessToken, &out); err != nil {
		return nil, err
	}
	return out, nil
}

func (ch *ChmlClient) ListNodes() (interface{}, error) {
	var out interface{}
	if err := ch.do(http.MethodGet, "/node", nil, nil, nil, "", &out); err != nil {
		return nil, err
	}
	return out, nil
}

func (ch *ChmlClient) NodeStats() (interface{}, error) {
	var out interface{}
	if err := ch.do(http.MethodGet, "/node_stats", nil, nil, nil, "", &out); err != nil {
		return nil, err
	}
	return out, nil
}

func nonEmptyStr(v interface{}, def string) string {
	if v == nil {
		return def
	}
	s := fmt.Sprint(v)
	if s == "" || s == "<nil>" {
		return def
	}
	return s
}

func toBool(v interface{}) bool {
	switch x := v.(type) {
	case bool:
		return x
	case string:
		return x == "true" || x == "1" || x == "yes"
	case float64:
		return x != 0
	case int:
		return x != 0
	default:
		return false
	}
}

// SSORefresh exchanges a refresh token for a new access token.
// Official error shape: {"success":false,"message":"..."} ; success may wrap data.
func (ch *ChmlClient) SSORefresh(refreshToken string) (accessToken, newRefresh string, expiresAt int64, err error) {
	if refreshToken == "" {
		return "", "", 0, errors.New("缺少 refresh_token")
	}
	b, _ := json.Marshal(map[string]string{"refresh_token": refreshToken})
	req, err := http.NewRequest(http.MethodPost, ch.base+"/sso/refresh", bytes.NewReader(b))
	if err != nil {
		return "", "", 0, err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := ch.hc.Do(req)
	if err != nil {
		return "", "", 0, fmt.Errorf("刷新令牌请求失败: %w", err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	var raw map[string]interface{}
	if err := json.Unmarshal(body, &raw); err != nil {
		return "", "", 0, fmt.Errorf("刷新令牌返回非 JSON (HTTP %d)", resp.StatusCode)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		msg, _ := raw["message"].(string)
		if msg == "" {
			msg = fmt.Sprintf("HTTP %d", resp.StatusCode)
		}
		return "", "", 0, errors.New("刷新令牌失败: " + msg)
	}
	if s, ok := raw["success"].(bool); ok && !s {
		msg, _ := raw["message"].(string)
		if msg == "" {
			msg = "refresh_token 可能已失效，请重新 SSO 登录"
		}
		return "", "", 0, errors.New(msg)
	}
	d := raw
	if inner, ok := raw["data"].(map[string]interface{}); ok {
		d = inner
	}
	if v, ok := d["access_token"].(string); ok {
		accessToken = v
	} else if v, ok := d["token"].(string); ok {
		accessToken = v
	}
	if accessToken == "" {
		msg, _ := raw["message"].(string)
		if msg == "" {
			msg = "接口未返回 access_token"
		}
		return "", "", 0, errors.New("刷新令牌失败: " + msg)
	}
	newRefresh = refreshToken
	if v, ok := d["refresh_token"].(string); ok && v != "" {
		newRefresh = v
	}
	if v, ok := d["expires_at"].(float64); ok && v > 0 {
		expiresAt = int64(v)
		if expiresAt < 1_000_000_000_000 {
			expiresAt *= 1000
		}
	} else if v, ok := d["expires_in"].(float64); ok && v > 0 {
		expiresAt = time.Now().UnixMilli() + int64(v)*1000
	}
	return accessToken, newRefresh, expiresAt, nil
}

// SSOLogout is best-effort logout on the official side.
func (ch *ChmlClient) SSOLogout(refreshToken string) {
	if refreshToken == "" {
		return
	}
	b, _ := json.Marshal(map[string]string{"refresh_token": refreshToken})
	req, err := http.NewRequest(http.MethodPost, ch.base+"/sso/logout", bytes.NewReader(b))
	if err != nil {
		return
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := ch.hc.Do(req)
	if err == nil {
		_, _ = io.Copy(io.Discard, resp.Body)
		_ = resp.Body.Close()
	}
}
