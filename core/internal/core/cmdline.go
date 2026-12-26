package core

import (
	"errors"
	"path/filepath"
	"strings"
)

// SplitCommand splits a command line into arguments supporting single and
// double quotes, without invoking any shell.
func SplitCommand(s string) ([]string, error) {
	var args []string
	var cur strings.Builder
	var quote rune
	started := false
	for _, r := range s {
		if quote != 0 {
			if r == quote {
				quote = 0
			} else {
				cur.WriteRune(r)
			}
			started = true
			continue
		}
		switch {
		case r == '\'' || r == '"':
			quote = r
			started = true
		case r == ' ' || r == '\t' || r == '\r' || r == '\n':
			if started {
				args = append(args, cur.String())
				cur.Reset()
				started = false
			}
		default:
			cur.WriteRune(r)
			started = true
		}
	}
	if quote != 0 {
		return nil, errors.New("引号未闭合")
	}
	if started {
		args = append(args, cur.String())
	}
	return args, nil
}

func isFrpcName(tok string) bool {
	base := strings.ToLower(filepath.Base(strings.ReplaceAll(tok, "\\", "/")))
	return base == "frpc" || base == "frpc.exe"
}

// ParseFrpcCommand cleans a pasted one-click command line (e.g.
// "chmod +x frpc && ./frpc -u TOKEN -p 1,2") and returns arguments for frpc.
// It never runs a shell; shell redirections are stripped safely.
func ParseFrpcCommand(cmd string) ([]string, error) {
	cmd = strings.TrimSpace(cmd)
	if cmd == "" {
		return nil, errors.New("命令为空")
	}
	// Strip leading wrappers like: nohup ..., sudo ..., chmod +x frpc && ...
	for {
		low := strings.ToLower(cmd)
		switch {
		case strings.HasPrefix(low, "sudo "):
			cmd = strings.TrimSpace(cmd[len("sudo "):])
		case strings.HasPrefix(low, "nohup "):
			cmd = strings.TrimSpace(cmd[len("nohup "):])
		case strings.HasPrefix(low, "chmod "):
			idx := strings.Index(cmd, "&&")
			if idx >= 0 {
				cmd = strings.TrimSpace(cmd[idx+2:])
			} else {
				parts, err := SplitCommand(cmd)
				if err != nil || len(parts) < 3 {
					return nil, errors.New("无法解析 chmod 前缀")
				}
				cmd = strings.Join(parts[3:], " ")
			}
		default:
			goto doneStrip
		}
	}
doneStrip:
	// Strip trailing background '&' and output redirections
	cmd = strings.TrimSpace(cmd)
	cmd = strings.TrimSpace(strings.TrimSuffix(cmd, "&"))
	if idx := strings.Index(cmd, "2>&1"); idx >= 0 {
		cmd = strings.TrimSpace(cmd[:idx] + " " + cmd[idx+4:])
	}
	if idx := strings.Index(cmd, ">"); idx >= 0 {
		cmd = strings.TrimSpace(cmd[:idx])
	}

	args, err := SplitCommand(cmd)
	if err != nil {
		return nil, err
	}
	if len(args) == 0 {
		return nil, errors.New("命令为空")
	}
	// Drop leading env assignments VAR=value
	for len(args) > 0 && strings.Contains(args[0], "=") && !strings.HasPrefix(args[0], "-") {
		k := strings.SplitN(args[0], "=", 2)[0]
		if strings.ContainsAny(k, "./\\") {
			break
		}
		args = args[1:]
	}
	if len(args) > 0 && isFrpcName(args[0]) {
		args = args[1:]
	}
	if len(args) == 0 {
		return nil, errors.New("未提供 frpc 参数（例如 -u <token> -p <ids> 或 -c frpc.ini）")
	}
	return args, nil
}
