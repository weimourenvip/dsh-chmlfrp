package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/weimourenvip/chmlfrp-MCP/core/internal/core"
	"github.com/weimourenvip/chmlfrp-MCP/core/internal/embedded"
)

func stdinIsTerminal() bool {
	st, err := os.Stdin.Stat()
	if err != nil {
		return false
	}
	return (st.Mode() & os.ModeCharDevice) != 0
}

func main() {
	initConsole()
	// Subcommand: chmlfrp exec [args...] -> run embedded frpc directly in foreground
	if len(os.Args) > 1 && os.Args[1] == "exec" {
		runExec(os.Args[2:])
		return
	}

	fs := flag.NewFlagSet("chmlfrp", flag.ExitOnError)
	port := fs.Int("port", core.DefaultPort, "监听端口")
	bind := fs.String("bind", core.DefaultBind, "监听地址（默认 0.0.0.0）")
	dataDir := fs.String("data-dir", "", "数据目录（默认 exe 旁 chmlfrp-data）")
	frpcBin := fs.String("frpc", "", "指定 frpc 路径（默认使用内嵌的）")
	apiBase := fs.String("api-base", "", "ChmlFrp API 地址（默认 https://cf-v2.uapis.cn）")
	silent := fs.Bool("silent", false, "后台模式：不进入交互命令循环")
	keepFrpc := fs.Bool("keep-frpc", false, "退出核心时不停止已启动的 frpc 进程")
	noInteract := fs.Bool("non-interactive", false, "非交互模式：端口冲突时直接报错退出")
	_ = fs.Parse(os.Args[1:])

	c, err := core.NewCore(core.Options{
		Port: *port, Bind: *bind, DataDir: *dataDir, FrpcPath: *frpcBin,
		APIBase: *apiBase, Silent: *silent, KeepFrpc: *keepFrpc, NonInteractive: *noInteract,
	})
	if err != nil {
		msg := fmt.Sprintf("初始化失败：%v\n\n请检查：\n1) 是否有安全软件（如 360）拦截了写文件，可将本程序加入信任/白名单后重试；\n2) 或使用 --data-dir 指定一个可写目录（例如 --data-dir C:\\chmlfrp-data）。", err)
		fmt.Fprintln(os.Stderr, msg)
		showStartupError("ChmlFrp Core 启动失败", msg)
		os.Exit(1)
	}

	interactive := !*silent && !*noInteract && stdinIsTerminal()
	ln, actualPort := listenWithRetry(*bind, *port, interactive, os.Stdin)
	if ln == nil {
		fmt.Fprintln(os.Stderr, "无法监听端口，程序退出。")
		os.Exit(2)
	}
	c.SetPort(actualPort)

	srv := &http.Server{Handler: c.MCPHandler()}
	go func() {
		if err := srv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
			fmt.Fprintln(os.Stderr, "HTTP 服务异常:", err)
		}
	}()

	printBanner(c, actualPort)

	stopCh := make(chan struct{})
	var stopOnce sync.Once
	shutdown := func() {
		stopOnce.Do(func() {
			if !*keepFrpc {
				fmt.Println("正在停止本进程启动的 frpc…")
				c.Manager().StopOwnedChildren()
			}
			_ = srv.Shutdown(context.Background())
			close(stopCh)
		})
	}

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, os.Interrupt, syscall.SIGTERM)
	go func() { <-sigCh; shutdown() }()

	if interactive {
		go terminalLoop(c, shutdown)
	} else {
		fmt.Println("提示：当前为非交互输入模式，服务在后台监听中（Ctrl+C 或发送 SIGTERM 退出）。")
		fmt.Println("如需在终端输入一键启动命令，请在交互式终端运行本程序。")
	}

	<-stopCh
}

func listenWithRetry(bind string, port int, interactive bool, stdin io.Reader) (net.Listener, int) {
	reader := bufio.NewReader(stdin)
	cur := port
	for {
		ln, err := net.Listen("tcp", fmt.Sprintf("%s:%d", bind, cur))
		if err == nil {
			return ln, cur
		}
		pids := findPids(cur)
		fmt.Printf("\n[!] 端口 %d 被占用（%v）\n", cur, pids)
		if !interactive {
			fmt.Fprintln(os.Stderr, "非交互模式下无法处理端口冲突，请用 --port 指定其他端口后重试。")
			return nil, 0
		}
		fmt.Println("请选择： [c] 更换端口   [k] 结束占用进程并重试   [q] 退出")
		fmt.Print("输入选择 (c/k/q): ")
		line, _ := reader.ReadString('\n')
		choice := strings.ToLower(strings.TrimSpace(line))
		switch choice {
		case "c":
			fmt.Print("请输入新端口: ")
			pl, _ := reader.ReadString('\n')
			p, err := strconv.Atoi(strings.TrimSpace(pl))
			if err != nil || p <= 0 || p > 65535 {
				fmt.Println("端口无效")
				continue
			}
			cur = p
		case "k":
			for _, pid := range pids {
				if pid != os.Getpid() {
					fmt.Printf("正在结束进程 PID=%d …\n", pid)
					killPID(pid)
				}
			}
			time.Sleep(600 * time.Millisecond)
		case "q":
			return nil, 0
		default:
			fmt.Println("无效输入，请输入 c、k 或 q。")
		}
	}
}

func localIPv4s() []string {
	var ips []string
	addrs, err := net.InterfaceAddrs()
	if err != nil {
		return ips
	}
	for _, a := range addrs {
		if ipnet, ok := a.(*net.IPNet); ok && ipnet.IP.To4() != nil && !ipnet.IP.IsLoopback() {
			ips = append(ips, ipnet.IP.String())
		}
	}
	return ips
}

func printBanner(c *core.Core, port int) {
	tok := c.Token()
	fmt.Println("====================================================================")
	fmt.Printf("  ChmlFrp Core v%s 已启动  (PID %d)\n", core.Version, os.Getpid())
	fmt.Printf("  监听:     http://%s:%d\n", c.BindAddr(), port)
	fmt.Printf("  数据目录: %s\n", c.DataDir())
	fmt.Printf("  frpc:     %s\n", c.FrpcPath())
	fmt.Println("--------------------------------------------------------------------")
	fmt.Println("  MCP HTTP 端点（Streamable HTTP, JSON-RPC 2.0）:")
	fmt.Printf("    本地:   http://127.0.0.1:%d/mcp\n", port)
	for _, ip := range localIPv4s() {
		fmt.Printf("    远程:   http://%s:%d/mcp\n", ip, port)
	}
	fmt.Println("  鉴权头（任一）:")
	fmt.Printf("    Authorization: Bearer %s\n", tok)
	fmt.Printf("    X-Chmlfrp-Core-Token: %s\n", tok)
	fmt.Println("--------------------------------------------------------------------")
	fmt.Println("  可直接粘贴给 MCP 客户端的配置（本地）:")
	snippet := map[string]interface{}{
		"mcpServers": map[string]interface{}{
			"chmlfrp": map[string]interface{}{
				"type": "http",
				"url":  fmt.Sprintf("http://127.0.0.1:%d/mcp", port),
				"headers": map[string]string{
					"Authorization": "Bearer " + tok,
				},
			},
		},
	}
	if b, err := json.MarshalIndent(snippet, "  ", "  "); err == nil {
		fmt.Printf("  %s\n", string(b))
	}
	fmt.Println("  （远程/局域网使用时把上面配置里的 url 换成对应“远程”地址；token 不变）")
	fmt.Println("====================================================================")
	fmt.Println("现在可以输入：")
	fmt.Println("  · sso（查看授权链接/登录状态） | sso <回调完整URL> | sso status | sso refresh | sso logout")
	fmt.Println("  · 直接粘贴官方一键启动代码（如 frpc -u <token> -p 123,456）或 frpc 参数")
	fmt.Println("  · list / log <key> / stop <key|all> / restart <key> / revoke（重置 MCP token）/ help / quit")
	fmt.Print("> ")
}

func terminalLoop(c *core.Core, shutdown func()) {
	scanner := bufio.NewScanner(os.Stdin)
	scanner.Buffer(make([]byte, 1024*1024), 4*1024*1024)
	for {
		if !scanner.Scan() {
			return
		}
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			fmt.Print("> ")
			continue
		}
		switch {
		case line == "quit" || line == "exit":
			shutdown()
			return
		case line == "help":
			fmt.Println("命令：sso（授权链接）| sso <回调URL> | sso status | sso refresh | sso logout | 直接粘贴一键启动命令/frpc参数 | list | log <key> | stop <key|all> | restart <key> | revoke | quit")
		case line == "revoke":
			_ = c.RotateToken()
			fmt.Println("已重置 MCP token，旧配置立即失效。请使用下方新配置：")
			printBanner(c, c.Port())
		case line == "sso" || line == "sso status":
			printSSOStatus(c)
		case strings.HasPrefix(line, "sso "):
			arg := strings.TrimSpace(strings.TrimPrefix(line, "sso "))
			switch arg {
			case "status":
				printSSOStatus(c)
			case "logout":
				if err := c.SSOLogout(); err != nil {
					fmt.Println("退出失败:", err)
				} else {
					fmt.Println("已退出 SSO 登录（已删除 sso.json）")
				}
			case "refresh":
				if s, err := c.SSORefresh(); err != nil {
					fmt.Println("刷新失败:", err)
				} else {
					fmt.Printf("已刷新：%s（expires_at=%d）\n", s.Username, s.ExpiresAt)
				}
			default:
				if s, err := c.SSOLogin(arg); err != nil {
					fmt.Println("SSO 登录失败:", err)
				} else {
					fmt.Printf("SSO 登录成功：%s（%s）\n", s.Username, s.Email)
				}
			}
		case line == "list" || line == "status":
			for _, inst := range c.Manager().List() {
				st := "已停止"
				if inst.Running {
					st = fmt.Sprintf("运行中(pid=%d)", inst.PID)
				}
				fmt.Printf("  %-24s %-18s %v\n", inst.Key, st, inst.SafeArgs)
			}
		case strings.HasPrefix(line, "stop "):
			_, err := c.Manager().Stop(strings.TrimSpace(strings.TrimPrefix(line, "stop ")))
			if err != nil {
				fmt.Println("错误:", err)
			} else {
				fmt.Println("已停止")
			}
		case strings.HasPrefix(line, "restart "):
			inst, err := c.Manager().Restart(strings.TrimSpace(strings.TrimPrefix(line, "restart ")))
			if err != nil {
				fmt.Println("错误:", err)
			} else {
				fmt.Printf("已重启 pid=%d\n", inst.PID)
			}
		case strings.HasPrefix(line, "log "):
			l, err := c.Manager().Logs(strings.TrimSpace(strings.TrimPrefix(line, "log ")), 60)
			if err != nil {
				fmt.Println("错误:", err)
			} else {
				fmt.Println(l)
			}
		default:
			res, err := c.StartTunnels(core.StartRequest{Command: line}, "")
			if err != nil {
				fmt.Println("启动失败:", err)
			} else {
				for _, inst := range res.Instances {
					fmt.Printf("已启动: key=%s pid=%d  查看日志: log %s\n", inst.Key, inst.PID, inst.Key)
				}
			}
		}
		fmt.Print("> ")
	}
}

func printSSOStatus(c *core.Core) {
	if s, err := c.ReadSSO(); err == nil {
		fmt.Printf("已登录 ChmlFrp：%s（%s），令牌到期: %d\n", s.Username, s.Email, s.ExpiresAt)
		fmt.Printf("SSO 状态文件：%s\n", c.DataDir()+string(os.PathSeparator)+"sso.json")
		return
	}
	fmt.Println("尚未登录 SSO。")
	fmt.Println("1) 在浏览器打开以下授权链接并登录 ChmlFrp：")
	fmt.Println("   " + core.SSOAuthorizeURL())
	fmt.Println("2) 登录后把浏览器跳转回来的完整地址（含 #access_token=...）粘贴到终端：")
	fmt.Println("   sso <回调完整地址>")
}

func runExec(args []string) {
	// Materialize embedded frpc into temp dir and run it directly
	dir, err := os.MkdirTemp("", "chmlfrp-exec-*")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	defer os.RemoveAll(dir)
	bin := filepathJoin(dir, embedded.FrpcFileName)
	if len(embedded.FrpcData) < 4096 {
		fmt.Fprintln(os.Stderr, "当前二进制未内嵌 frpc 核心")
		os.Exit(1)
	}
	if err := os.WriteFile(bin, embedded.FrpcData, 0o755); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	cmd := exec.Command(bin, args...)
	cmd.Stdin = os.Stdin
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	if err := cmd.Run(); err != nil {
		var ee *exec.ExitError
		if errors.As(err, &ee) {
			os.Exit(ee.ExitCode())
		}
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func filepathJoin(a, b string) string {
	sep := string(os.PathSeparator)
	return strings.TrimRight(a, "/\\") + sep + b
}
