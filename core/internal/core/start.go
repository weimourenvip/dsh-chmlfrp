package core

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

type StartRequest struct {
	Mode        string          `json:"mode"`         // auto | args | config | raw
	Command     string          `json:"command"`      // pasted one-click command line
	Args        []string        `json:"args"`         // explicit frpc args
	AccessToken string          `json:"access_token"` // ChmlFrp SSO access_token (never persisted)
	Usertoken   string          `json:"usertoken"`    // explicit ChmlFrp usertoken (-u)
	IDs         json.RawMessage `json:"ids"`          // number, string, or array of tunnel ids
	Protocol    string          `json:"protocol"`     // e.g. quic (optional)
	Node        string          `json:"node"`
	Names       []string        `json:"names"`
	Key         string          `json:"key"`
}

type StartResult struct {
	Instances []Instance `json:"instances"`
	Mode      string     `json:"mode"`
	Note      string     `json:"note,omitempty"`
}

var utCache struct {
	sync.Mutex
	byAccess map[string]cachedUT
}

type cachedUT struct {
	usertoken string
	exp       int64
}

func shortKey(s string) string {
	sum := sha256.Sum256([]byte(s))
	return "inst_" + hex.EncodeToString(sum[:])[:10]
}

func formatIDs(raw json.RawMessage) string {
	if len(raw) == 0 {
		return ""
	}
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return strings.TrimSpace(s)
	}
	var n float64
	if json.Unmarshal(raw, &n) == nil {
		return strconv.FormatInt(int64(n), 10)
	}
	var arr []interface{}
	if json.Unmarshal(raw, &arr) == nil {
		var parts []string
		for _, it := range arr {
			parts = append(parts, strings.TrimSpace(fmt.Sprint(it)))
		}
		return strings.Join(parts, ",")
	}
	return strings.Trim(string(raw), "\"")
}

func (c *Core) resolveUsertoken(accessToken string) (string, error) {
	if accessToken == "" {
		return "", errors.New("缺少 access_token，无法换取 usertoken")
	}
	utCache.Lock()
	if e, ok := utCache.byAccess[accessToken]; ok && e.exp > time.Now().Unix() {
		utCache.Unlock()
		return e.usertoken, nil
	}
	utCache.Unlock()
	u, err := c.api.UserInfo(accessToken)
	if err != nil {
		return "", err
	}
	utCache.Lock()
	if utCache.byAccess == nil {
		utCache.byAccess = map[string]cachedUT{}
	}
	utCache.byAccess[accessToken] = cachedUT{usertoken: u.UserToken, exp: time.Now().Unix() + 1800}
	utCache.Unlock()
	return u.UserToken, nil
}

func (c *Core) StartTunnels(req StartRequest, headerToken string) (*StartResult, error) {
	if req.AccessToken == "" {
		req.AccessToken = headerToken
	}
	mode := req.Mode
	if mode == "" {
		mode = "auto"
	}

	// 1. Explicit pasted command or raw args -> forward straight to frpc
	if req.Command != "" {
		args, err := ParseFrpcCommand(req.Command)
		if err != nil {
			return nil, err
		}
		inst, err := c.mgr.Start(req.KeyOrDefault(shortKey("cmd:"+strings.Join(args, " "))), "raw", args, "")
		if err != nil {
			return nil, err
		}
		return &StartResult{Instances: []Instance{*inst}, Mode: "raw"}, nil
	}
	if mode == "raw" {
		if len(req.Args) == 0 {
			return nil, errors.New("raw 模式需要 args 参数")
		}
		inst, err := c.mgr.Start(req.KeyOrDefault(shortKey("raw:"+strings.Join(req.Args, " "))), "raw", req.Args, "")
		if err != nil {
			return nil, err
		}
		return &StartResult{Instances: []Instance{*inst}, Mode: "raw"}, nil
	}

	ids := formatIDs(req.IDs)
	proto := strings.TrimSpace(req.Protocol)
	protoArgs := []string{}
	if proto != "" {
		protoArgs = []string{"--protocol", proto}
	}

	tryArgs := func() (*StartResult, error) {
		ut := req.Usertoken
		if ut == "" {
			var err error
			ut, err = c.resolveUsertoken(req.AccessToken)
			if err != nil {
				return nil, err
			}
		}
		if ids == "" {
			return nil, errors.New("-u/-p 模式需要隧道 ID（ids）")
		}
		args := append([]string{"-u", ut, "-p", ids}, protoArgs...)
		key := req.KeyOrDefault("u_" + shortHash(ut) + "_p" + sanitizeKey(ids))
		inst, err := c.mgr.Start(key, "args", args, "")
		if err != nil {
			return nil, err
		}
		return &StartResult{Instances: []Instance{*inst}, Mode: "args"}, nil
	}

	tryConfig := func() (*StartResult, error) {
		if req.AccessToken == "" {
			return nil, errors.New("config 模式需要 access_token")
		}
		node := req.Node
		names := append([]string(nil), req.Names...)
		if node == "" {
			// Resolve node & names from tunnel list
			list, err := c.api.ListTunnels(req.AccessToken)
			if err != nil {
				return nil, fmt.Errorf("查询隧道列表失败: %w", err)
			}
			idSet := map[string]bool{}
			for _, id := range strings.Split(ids, ",") {
				id = strings.TrimSpace(id)
				if id != "" {
					idSet[id] = true
				}
			}
			// Group by node so each frpc instance serves one node's tunnels
			byNode := map[string][]string{}
			for _, t := range list {
				tid := strconv.Itoa(t.ID)
				if (len(idSet) == 0 && (len(names) == 0 || containsStr(names, t.Name))) || idSet[tid] {
					byNode[t.Node] = append(byNode[t.Node], t.Name)
				}
			}
			if len(byNode) == 0 {
				return nil, errors.New("未找到匹配的隧道（请检查 ids 或 node）")
			}
			var out []Instance
			var nodes []string
			for n := range byNode {
				nodes = append(nodes, n)
			}
			for _, n := range nodes {
				inst, err := c.startConfigInstance(req.AccessToken, n, byNode[n], req.Key)
				if err != nil {
					return nil, err
				}
				out = append(out, *inst)
			}
			return &StartResult{Instances: out, Mode: "config"}, nil
		}
		inst, err := c.startConfigInstance(req.AccessToken, node, names, req.Key)
		if err != nil {
			return nil, err
		}
		return &StartResult{Instances: []Instance{*inst}, Mode: "config"}, nil
	}

	switch mode {
	case "args":
		return tryArgs()
	case "config":
		return tryConfig()
	default: // auto
		if ids == "" && req.Usertoken == "" {
			if req.Node != "" || len(req.Names) > 0 {
				return tryConfig()
			}
			return nil, errors.New("请提供 ids（隧道ID）、command（启动命令）或 node（节点配置模式）")
		}
		res, err := tryArgs()
		if err == nil {
			// If args-mode process exited within 1s, fall back to config
			time.Sleep(900 * time.Millisecond)
			alive := false
			for _, inst := range res.Instances {
				if pidAlive(inst.PID) {
					alive = true
				}
			}
			if alive || req.AccessToken == "" {
				return res, nil
			}
			logTail := ""
			if l, e := c.mgr.Logs(res.Instances[0].Key, 15); e == nil {
				logTail = l
			}
			c2, err2 := tryConfig()
			if err2 != nil {
				return nil, fmt.Errorf("一键参数模式启动后退出，且配置模式失败: %v；日志: %s", err2, logTail)
			}
			c2.Note = "已自动从 -u/-p 切换到配置文件模式"
			return c2, nil
		}
		c2, err2 := tryConfig()
		if err2 != nil {
			return nil, fmt.Errorf("args 失败(%v)，config 也失败(%v)", err, err2)
		}
		c2.Note = "已自动使用配置文件模式"
		return c2, nil
	}
}

func (r StartRequest) KeyOrDefault(def string) string {
	if r.Key != "" {
		return r.Key
	}
	return def
}

func (c *Core) startConfigInstance(accessToken, node string, names []string, key string) (*Instance, error) {
	cfg, err := c.api.TunnelConfig(accessToken, node, names)
	if err != nil {
		return nil, fmt.Errorf("获取配置失败(node=%s): %w", node, err)
	}
	k := key
	if k == "" {
		k = "cfg_" + sanitizeKey(node)
	}
	k = sanitizeKey(k)
	dir := c.mgr.dirFor(k)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	fname := "frpc.ini"
	if !strings.Contains(cfg, "[common]") && strings.Contains(cfg, "serverAddr") {
		fname = "frpc.toml"
	}
	cfgPath := filepath.Join(dir, fname)
	if err := os.WriteFile(cfgPath, []byte(cfg), 0o600); err != nil {
		return nil, err
	}
	return c.mgr.Start(k, "config", []string{"-c", cfgPath}, cfgPath)
}

func shortHash(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])[:8]
}

func containsStr(arr []string, s string) bool {
	for _, x := range arr {
		if x == s {
			return true
		}
	}
	return false
}
