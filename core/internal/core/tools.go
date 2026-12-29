package core

import (
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
)

// MCPTool is one tool exposed over MCP.
type MCPTool struct {
	Name        string                 `json:"name"`
	Description string                 `json:"description"`
	InputSchema map[string]interface{} `json:"inputSchema"`
	run         func(args map[string]interface{}) (interface{}, error)
}

func tProp(t, desc string) map[string]interface{} {
	return map[string]interface{}{"type": t, "description": desc}
}

func tEnum(desc string, values ...string) map[string]interface{} {
	return map[string]interface{}{"type": "string", "description": desc, "enum": values}
}

func tObj(props map[string]interface{}, required ...string) map[string]interface{} {
	m := map[string]interface{}{"type": "object", "properties": props}
	if len(required) > 0 {
		m["required"] = required
	}
	return m
}

func argString(a map[string]interface{}, k string) string {
	v, ok := a[k]
	if !ok || v == nil {
		return ""
	}
	switch x := v.(type) {
	case string:
		return x
	case float64:
		if x == float64(int64(x)) {
			return strconv.FormatInt(int64(x), 10)
		}
		return fmt.Sprintf("%v", x)
	case bool:
		return strconv.FormatBool(x)
	default:
		return fmt.Sprint(x)
	}
}

func argInt(a map[string]interface{}, k string, def int) int {
	v, ok := a[k]
	if !ok || v == nil {
		return def
	}
	switch x := v.(type) {
	case float64:
		return int(x)
	case int:
		return x
	case string:
		if n, e := strconv.Atoi(strings.TrimSpace(x)); e == nil {
			return n
		}
	}
	return def
}

func argBool(a map[string]interface{}, k string) bool {
	v, ok := a[k]
	if !ok || v == nil {
		return false
	}
	switch x := v.(type) {
	case bool:
		return x
	case string:
		return x == "true" || x == "1" || x == "yes"
	case float64:
		return x != 0
	}
	return false
}

func defStr(v, def string) string {
	if v == "" {
		return def
	}
	return v
}

// Tools returns all MCP tools.
func (c *Core) Tools() []MCPTool {
	return []MCPTool{
		{
			Name:        "chmlfrp_status",
			Description: "查看核心程序状态：版本、SSO 是否已登录、本地 frpc 实例。",
			InputSchema: tObj(map[string]interface{}{}),
			run: func(args map[string]interface{}) (interface{}, error) {
				return c.statusPayload(), nil
			},
		},
		{
			Name:        "chmlfrp_tunnels",
			Description: "列出当前账号的全部 ChmlFrp 隧道（需要已登录 SSO）以及本地 frpc 实例。",
			InputSchema: tObj(map[string]interface{}{}),
			run: func(args map[string]interface{}) (interface{}, error) {
				var list []Tunnel
				err := c.WithSSO(func(tok string) error {
					var e error
					list, e = c.api.ListTunnels(tok)
					return e
				})
				if err != nil {
					return nil, err
				}
				return map[string]interface{}{"tunnels": list, "instances": c.mgr.List()}, nil
			},
		},
		{
			Name:        "chmlfrp_nodes",
			Description: "列出 ChmlFrp 节点列表及节点状态。",
			InputSchema: tObj(map[string]interface{}{}),
			run: func(args map[string]interface{}) (interface{}, error) {
				list, err := c.api.ListNodes()
				if err != nil {
					return nil, err
				}
				stats, _ := c.api.NodeStats()
				return map[string]interface{}{"list": list, "stats": stats}, nil
			},
		},
		{
			Name:        "chmlfrp_start",
			Description: "启动隧道（需要已登录 SSO，除非传 command 一键启动命令）。ids 为隧道 ID，多个用英文逗号分隔（如 \"123,456\"）。mode 默认 auto（先 -u/-p 一键参数，失败自动切换到配置文件模式）。也支持直接传 command 粘贴官方一键启动命令（不需要登录）。",
			InputSchema: tObj(map[string]interface{}{
				"ids":      tProp("string", "隧道 ID，逗号分隔，如 \"123,456\"；command 模式下可省略"),
				"mode":     tEnum("启动模式；默认 auto", "auto", "args", "config"),
				"node":     tProp("string", "节点名（config 模式可选）"),
				"protocol": tProp("string", "协议参数，如 quic（可选）"),
				"command":  tProp("string", "官方一键启动命令/参数（如 frpc -u <token> -p 1,2）"),
				"key":      tProp("string", "自定义实例 key（可选）"),
			}),
			run: func(args map[string]interface{}) (interface{}, error) {
				mode := argString(args, "mode")
				if mode == "" {
					mode = "auto"
				}
				req := StartRequest{
					Mode:     mode,
					Node:     argString(args, "node"),
					Protocol: argString(args, "protocol"),
					Command:  argString(args, "command"),
					Key:      argString(args, "key"),
				}
				if v, ok := args["ids"]; ok && v != nil {
					if b, e := json.Marshal(v); e == nil {
						req.IDs = b
					}
				}
				if req.Command != "" {
					return c.StartTunnels(req, "")
				}
				var res *StartResult
				err := c.WithSSO(func(tok string) error {
					var e error
					res, e = c.StartTunnels(req, tok)
					return e
				})
				if err != nil {
					return nil, err
				}
				return res, nil
			},
		},
		{
			Name:        "chmlfrp_stop",
			Description: "停止本地运行的 frpc 实例。key 为实例 key（从 chmlfrp_status/chmlfrp_instances 获取）；all=true 停止全部。",
			InputSchema: tObj(map[string]interface{}{
				"key": tProp("string", "实例 key"),
				"all": tProp("boolean", "为 true 时停止全部本地实例"),
			}),
			run: func(args map[string]interface{}) (interface{}, error) {
				key := argString(args, "key")
				if argBool(args, "all") {
					key = "all"
				}
				if key == "" {
					return nil, errors.New("请提供 key 或 all:true")
				}
				if _, err := c.mgr.Stop(key); err != nil {
					return nil, err
				}
				return map[string]interface{}{"stopped": true, "key": key}, nil
			},
		},
		{
			Name:        "chmlfrp_restart",
			Description: "重启一个本地 frpc 实例（按 key）。",
			InputSchema: tObj(map[string]interface{}{"key": tProp("string", "实例 key")}, "key"),
			run: func(args map[string]interface{}) (interface{}, error) {
				inst, err := c.mgr.Restart(argString(args, "key"))
				if err != nil {
					return nil, err
				}
				return inst, nil
			},
		},
		{
			Name:        "chmlfrp_logs",
			Description: "读取某个本地 frpc 实例的日志尾部。",
			InputSchema: tObj(map[string]interface{}{
				"key":   tProp("string", "实例 key"),
				"lines": tProp("integer", "返回行数，默认 120"),
			}, "key"),
			run: func(args map[string]interface{}) (interface{}, error) {
				key := argString(args, "key")
				log, err := c.mgr.Logs(key, argInt(args, "lines", 120))
				if err != nil {
					return nil, err
				}
				return map[string]interface{}{"key": key, "log": log}, nil
			},
		},
		{
			Name:        "chmlfrp_instances",
			Description: "列出本地 frpc 实例（key、pid、是否运行、令牌已脱敏的参数）。",
			InputSchema: tObj(map[string]interface{}{}),
			run: func(args map[string]interface{}) (interface{}, error) {
				return map[string]interface{}{"instances": c.mgr.List()}, nil
			},
		},
		{
			Name:        "chmlfrp_config",
			Description: "生成 ChmlFrp 节点配置文件内容（frpc.ini/toml）；node 为节点名，names 可选（逗号分隔隧道名）。",
			InputSchema: tObj(map[string]interface{}{
				"node":  tProp("string", "节点名"),
				"names": tProp("string", "隧道名，英文逗号分隔（可选）"),
			}, "node"),
			run: func(args map[string]interface{}) (interface{}, error) {
				node := argString(args, "node")
				var names []string
				for _, n := range strings.Split(argString(args, "names"), ",") {
					n = strings.TrimSpace(n)
					if n != "" {
						names = append(names, n)
					}
				}
				var cfg string
				err := c.WithSSO(func(tok string) error {
					var e error
					cfg, e = c.api.TunnelConfig(tok, node, names)
					return e
				})
				if err != nil {
					return nil, err
				}
				return map[string]interface{}{"config": cfg}, nil
			},
		},
		{
			Name:        "chmlfrp_create",
			Description: "创建新的 ChmlFrp 隧道（需要已登录 SSO）。tcp/udp 需传 remoteport；http/https 需传 banddomain。",
			InputSchema: tObj(map[string]interface{}{
				"tunnelname":  tProp("string", "隧道名"),
				"node":        tProp("string", "节点名"),
				"porttype":    tEnum("隧道类型，默认 tcp", "tcp", "udp", "http", "https"),
				"localip":     tProp("string", "内网 IP，默认 127.0.0.1"),
				"localport":   tProp("integer", "内网端口"),
				"remoteport":  tProp("integer", "外网端口（tcp/udp）"),
				"banddomain":  tProp("string", "绑定域名（http/https）"),
				"encryption":  tProp("boolean", "是否加密"),
				"compression": tProp("boolean", "是否压缩"),
				"extraparams": tProp("string", "frp 额外参数（可选）"),
			}, "tunnelname", "node", "localport"),
			run: func(args map[string]interface{}) (interface{}, error) {
				p := map[string]interface{}{
					"tunnelname":  argString(args, "tunnelname"),
					"node":        argString(args, "node"),
					"porttype":    defStr(argString(args, "porttype"), "tcp"),
					"localip":     defStr(argString(args, "localip"), "127.0.0.1"),
					"localport":   argInt(args, "localport", 0),
					"remoteport":  argInt(args, "remoteport", 0),
					"banddomain":  argString(args, "banddomain"),
					"encryption":  argBool(args, "encryption"),
					"compression": argBool(args, "compression"),
					"extraparams": argString(args, "extraparams"),
				}
				var out interface{}
				err := c.WithSSO(func(tok string) error {
					var e error
					out, e = c.api.CreateTunnel(tok, p)
					return e
				})
				if err != nil {
					return nil, err
				}
				return map[string]interface{}{"data": out}, nil
			},
		},
		{
			Name:        "chmlfrp_update",
			Description: "修改已有的 ChmlFrp 隧道（需要已登录 SSO）。tunnelid 必填（隧道 ID）。",
			InputSchema: tObj(map[string]interface{}{
				"tunnelid":    tProp("string", "隧道 ID"),
				"tunnelname":  tProp("string", "隧道名"),
				"node":        tProp("string", "节点名"),
				"porttype":    tEnum("隧道类型", "tcp", "udp", "http", "https"),
				"localip":     tProp("string", "内网 IP"),
				"localport":   tProp("integer", "内网端口"),
				"remoteport":  tProp("integer", "外网端口（tcp/udp）"),
				"banddomain":  tProp("string", "绑定域名（http/https）"),
				"encryption":  tProp("boolean", "是否加密"),
				"compression": tProp("boolean", "是否压缩"),
				"extraparams": tProp("string", "frp 额外参数"),
			}, "tunnelid"),
			run: func(args map[string]interface{}) (interface{}, error) {
				p := map[string]interface{}{
					"tunnelid":    argString(args, "tunnelid"),
					"tunnelname":  argString(args, "tunnelname"),
					"node":        argString(args, "node"),
					"porttype":    defStr(argString(args, "porttype"), "tcp"),
					"localip":     defStr(argString(args, "localip"), "127.0.0.1"),
					"localport":   argInt(args, "localport", 0),
					"remoteport":  argInt(args, "remoteport", 0),
					"banddomain":  argString(args, "banddomain"),
					"encryption":  argBool(args, "encryption"),
					"compression": argBool(args, "compression"),
					"extraparams": argString(args, "extraparams"),
				}
				var out interface{}
				err := c.WithSSO(func(tok string) error {
					var e error
					out, e = c.api.UpdateTunnel(tok, p)
					return e
				})
				if err != nil {
					return nil, err
				}
				return map[string]interface{}{"data": out}, nil
			},
		},
		{
			Name:        "chmlfrp_delete",
			Description: "删除指定的 ChmlFrp 隧道（不可恢复，需要已登录 SSO）。",
			InputSchema: tObj(map[string]interface{}{"id": tProp("string", "隧道 ID")}, "id"),
			run: func(args map[string]interface{}) (interface{}, error) {
				var out interface{}
				err := c.WithSSO(func(tok string) error {
					var e error
					out, e = c.api.DeleteTunnel(tok, argString(args, "id"))
					return e
				})
				if err != nil {
					return nil, err
				}
				return map[string]interface{}{"data": out}, nil
			},
		},
		{
			Name:        "chmlfrp_run",
			Description: "转发官方一键启动命令（frpc -u <token> -p <ids> 或 ./frpc 参数）给核心程序直接启动，不需要 SSO 登录。",
			InputSchema: tObj(map[string]interface{}{"command": tProp("string", "从 ChmlFrp 面板复制的官方一键启动命令/参数")}, "command"),
			run: func(args map[string]interface{}) (interface{}, error) {
				cmd := argString(args, "command")
				if strings.TrimSpace(cmd) == "" {
					return nil, errors.New("command 不能为空")
				}
				return c.StartTunnels(StartRequest{Command: cmd}, "")
			},
		},
		{
			Name:        "chmlfrp_sso_status",
			Description: "查看 ChmlFrp SSO 登录状态（是否已登录、用户名、令牌到期时间）。",
			InputSchema: tObj(map[string]interface{}{}),
			run: func(args map[string]interface{}) (interface{}, error) {
				if s, err := c.ReadSSO(); err == nil {
					return map[string]interface{}{"logged_in": true, "username": s.Username, "email": s.Email, "expires_at": s.ExpiresAt, "sso_file": c.ssoPath()}, nil
				}
				return map[string]interface{}{"logged_in": false, "sso_file": c.ssoPath()}, nil
			},
		},
		{
			Name:        "chmlfrp_sso_login",
			Description: "ChmlFrp SSO 登录。不传 url 时返回授权链接与步骤；传入登录后浏览器跳转回来的完整地址（含 #access_token=...）完成登录，并把登录状态保存到核心程序的数据目录 sso.json。",
			InputSchema: tObj(map[string]interface{}{"url": tProp("string", "可选：SSO 回调完整地址")}),
			run: func(args map[string]interface{}) (interface{}, error) {
				raw := argString(args, "url")
				if raw == "" {
					return map[string]interface{}{
						"authorize_url": SSOAuthorizeURL(),
						"instructions":  "1) 在浏览器打开 authorize_url 并登录 ChmlFrp；2) 复制登录后跳转回来的完整地址；3) 用 url 参数再次调用 chmlfrp_sso_login。",
					}, nil
				}
				s, err := c.SSOLogin(raw)
				if err != nil {
					return nil, err
				}
				return map[string]interface{}{"logged_in": true, "username": s.Username, "email": s.Email, "expires_at": s.ExpiresAt}, nil
			},
		},
		{
			Name:        "chmlfrp_sso_refresh",
			Description: "使用保存的 refresh_token 刷新 ChmlFrp SSO 令牌（一般会自动完成，可手动调用）。",
			InputSchema: tObj(map[string]interface{}{}),
			run: func(args map[string]interface{}) (interface{}, error) {
				s, err := c.SSORefresh()
				if err != nil {
					return nil, err
				}
				return map[string]interface{}{"logged_in": true, "username": s.Username, "expires_at": s.ExpiresAt}, nil
			},
		},
		{
			Name:        "chmlfrp_sso_logout",
			Description: "退出 ChmlFrp SSO 登录并删除核心数据目录里的 sso.json。",
			InputSchema: tObj(map[string]interface{}{}),
			run: func(args map[string]interface{}) (interface{}, error) {
				if err := c.SSOLogout(); err != nil {
					return nil, err
				}
				return map[string]interface{}{"logged_in": false}, nil
			},
		},
	}
}

func (c *Core) statusPayload() map[string]interface{} {
	out := map[string]interface{}{
		"version":   Version,
		"instances": c.mgr.List(),
		"data_dir":  c.dataDir,
	}
	if s, err := c.ReadSSO(); err == nil {
		out["sso"] = map[string]interface{}{"logged_in": true, "username": s.Username, "email": s.Email, "expires_at": s.ExpiresAt}
	} else {
		out["sso"] = map[string]interface{}{"logged_in": false}
	}
	return out
}

// CallTool runs one tool by name.
func (c *Core) CallTool(name string, args map[string]interface{}) (interface{}, error) {
	if args == nil {
		args = map[string]interface{}{}
	}
	for _, t := range c.Tools() {
		if t.Name == name {
			return t.run(args)
		}
	}
	return nil, fmt.Errorf("unknown tool: %s", name)
}
