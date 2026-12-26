//go:build windows

package main

import (
	"os/exec"
	"strconv"
	"strings"
)

func findPids(port int) []int {
	out, err := exec.Command("netstat", "-ano", "-p", "TCP").CombinedOutput()
	if err != nil {
		return nil
	}
	seen := map[int]bool{}
	var res []int
	tag := ":" + strconv.Itoa(port)
	for _, line := range strings.Split(string(out), "\r\n") {
		if !strings.Contains(line, "LISTENING") {
			continue
		}
		f := strings.Fields(line)
		if len(f) >= 5 && strings.HasSuffix(f[1], tag) {
			pid, _ := strconv.Atoi(f[len(f)-1])
			if pid > 0 && !seen[pid] {
				seen[pid] = true
				res = append(res, pid)
			}
		}
	}
	return res
}
func killPID(pid int) { _ = exec.Command("taskkill", "/PID", strconv.Itoa(pid), "/T", "/F").Run() }
