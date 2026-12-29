package core

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

const ssoFileName = "sso.json"

const ssoAuthorizeURL = "https://cf-v2.uapis.cn/sso/authorize?return_url=" + "https%3A%2F%2Fexample.com%2F"

// SSOState is persisted in the core data directory as sso.json (0600).
type SSOState struct {
	AccessToken  string `json:"access_token"`
	RefreshToken string `json:"refresh_token"`
	ExpiresAt    int64  `json:"expires_at"` // unix milliseconds, 0 = unknown
	Username     string `json:"username"`
	UserID       string `json:"userid"`
	Email        string `json:"email"`
	UpdatedAt    int64  `json:"updated_at"`
}

func (c *Core) ssoPath() string { return filepath.Join(c.dataDir, ssoFileName) }

// ReadSSO reads sso.json; a missing file returns an error.
func (c *Core) ReadSSO() (*SSOState, error) {
	var s SSOState
	b, err := os.ReadFile(c.ssoPath())
	if err != nil {
		return nil, err
	}
	if json.Unmarshal(b, &s) != nil || s.AccessToken == "" {
		return nil, errors.New("sso.json 内容无效")
	}
	return &s, nil
}

func (c *Core) writeSSO(s *SSOState) error {
	s.UpdatedAt = time.Now().Unix()
	b, _ := json.MarshalIndent(s, "", "  ")
	tmp := c.ssoPath() + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	_ = os.Chmod(tmp, 0o600)
	if err := os.Rename(tmp, c.ssoPath()); err != nil {
		if rm := os.Remove(c.ssoPath()); rm == nil || os.IsNotExist(rm) {
			return os.Rename(tmp, c.ssoPath())
		}
		return err
	}
	return nil
}

// ClearSSO removes sso.json (missing file is fine).
func (c *Core) ClearSSO() error {
	if err := os.Remove(c.ssoPath()); err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}

// ParseSSOCallback accepts a full redirect URL (hash or query params) or a raw param string.
func ParseSSOCallback(raw string) (access, refresh string, expiresAt int64, err error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return "", "", 0, errors.New("回调地址为空")
	}
	paramStr := s
	if strings.Contains(s, "://") {
		if u, e := url.Parse(s); e == nil {
			if u.Fragment != "" {
				paramStr = u.Fragment
			} else if u.RawQuery != "" {
				paramStr = u.RawQuery
			}
		}
	} else {
		paramStr = strings.TrimPrefix(s, "#")
		paramStr = strings.TrimPrefix(paramStr, "?")
	}
	q, e := url.ParseQuery(paramStr)
	if e != nil {
		return "", "", 0, errors.New("回调地址参数无法解析")
	}
	access = strings.TrimSpace(q.Get("access_token"))
	if access == "" {
		access = strings.TrimSpace(q.Get("token"))
	}
	refresh = strings.TrimSpace(q.Get("refresh_token"))
	if access == "" {
		return "", "", 0, errors.New("回调地址里没有 access_token；请复制登录后跳转回来的完整地址")
	}
	if exp := strings.TrimSpace(q.Get("expires_at")); exp != "" {
		if n, e2 := strconv.ParseFloat(exp, 64); e2 == nil && n > 0 {
			expiresAt = int64(n)
			if expiresAt < 1_000_000_000_000 {
				expiresAt *= 1000
			}
		}
	} else if in := strings.TrimSpace(q.Get("expires_in")); in != "" {
		if n, e2 := strconv.ParseFloat(in, 64); e2 == nil && n > 0 {
			expiresAt = time.Now().UnixMilli() + int64(n)*1000
		}
	}
	return access, refresh, expiresAt, nil
}

// SSOLogin validates the callback tokens with /userinfo and persists them to sso.json.
func (c *Core) SSOLogin(callback string) (*SSOState, error) {
	access, refresh, exp, err := ParseSSOCallback(callback)
	if err != nil {
		return nil, err
	}
	user, err := c.api.UserInfo(access)
	if err != nil {
		return nil, fmt.Errorf("令牌校验失败: %w", err)
	}
	id := ""
	if user.ID != nil {
		id = fmt.Sprint(user.ID)
	}
	s := &SSOState{
		AccessToken:  access,
		RefreshToken: refresh,
		ExpiresAt:    exp,
		Username:     user.Username,
		UserID:       id,
		Email:        user.Email,
	}
	if err := c.writeSSO(s); err != nil {
		return nil, err
	}
	return s, nil
}

// SSORefresh refreshes the access token using the stored refresh token.
func (c *Core) SSORefresh() (*SSOState, error) {
	s, err := c.ReadSSO()
	if err != nil {
		return nil, errors.New("尚未登录 SSO")
	}
	if s.RefreshToken == "" {
		return nil, errors.New("缺少 refresh_token，请重新 SSO 登录")
	}
	at, rt, exp, err := c.api.SSORefresh(s.RefreshToken)
	if err != nil {
		return nil, err
	}
	s.AccessToken = at
	if rt != "" {
		s.RefreshToken = rt
	}
	if exp > 0 {
		s.ExpiresAt = exp
	}
	if err := c.writeSSO(s); err != nil {
		return nil, err
	}
	return s, nil
}

// SSOAccess returns a usable access token, refreshing it when it is about to expire.
func (c *Core) SSOAccess() (string, error) {
	s, err := c.ReadSSO()
	if err != nil {
		return "", errors.New("尚未登录 ChmlFrp：请先调用 chmlfrp_sso_login（或终端 sso）完成 SSO 登录")
	}
	if s.ExpiresAt > 0 && s.ExpiresAt <= time.Now().UnixMilli()+60000 {
		ns, e := c.SSORefresh()
		if e != nil {
			return "", fmt.Errorf("登录已过期且刷新失败（请重新 SSO 登录）: %w", e)
		}
		s = ns
	}
	return s.AccessToken, nil
}

// SSOLogout calls the official logout endpoint then removes sso.json.
func (c *Core) SSOLogout() error {
	if s, err := c.ReadSSO(); err == nil {
		c.api.SSOLogout(s.RefreshToken)
	}
	return c.ClearSSO()
}

func isAuthErrText(msg string) bool {
	low := strings.ToLower(msg)
	for _, k := range []string{"token", "令牌", "登录", "过期", "未授权", "unauthorized", "401"} {
		if strings.Contains(low, k) {
			return true
		}
	}
	return false
}

// WithSSO runs fn with a valid access token and retries once after a refresh on auth errors.
func (c *Core) WithSSO(fn func(token string) error) error {
	tok, err := c.SSOAccess()
	if err != nil {
		return err
	}
	err = fn(tok)
	if err == nil {
		return nil
	}
	if isAuthErrText(err.Error()) {
		ns, e2 := c.SSORefresh()
		if e2 != nil {
			return fmt.Errorf("登录已失效，请重新 SSO 登录: %v", err)
		}
		return fn(ns.AccessToken)
	}
	return err
}

// SSOAuthorizeURL returns the official SSO authorize URL.
func SSOAuthorizeURL() string { return ssoAuthorizeURL }
