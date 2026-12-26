//go:build !windows

package main

import (
	"os/exec"
	"strconv"
)

func findPids(port int) []int {
	out, err := exec.Command("sh", "-c", "ss -ltnp 2>/dev/null | grep ':"+strconv.Itoa(port)+" ' || true").CombinedOutput()
	if err != nil {
		return nil
	}
	seen := map[int]bool{}
	var res []int
	for _, line := range splitLines(string(out)) {
		i := indexStr(line, "pid=")
		for i >= 0 {
			rest := line[i+4:]
			j := 0
			for j < len(rest) && rest[j] >= '0' && rest[j] <= '9' {
				j++
			}
			if j > 0 {
				pid, _ := strconv.Atoi(rest[:j])
				if pid > 0 && !seen[pid] {
					seen[pid] = true
					res = append(res, pid)
				}
			}
			k := indexStr(rest, "pid=")
			if k < 0 {
				break
			}
			line = rest
			i = k
		}
	}
	return res
}
func splitLines(s string) []string {
	var r []string
	start := 0
	for i := 0; i < len(s); i++ {
		if s[i] == '\n' {
			r = append(r, s[start:i])
			start = i + 1
		}
	}
	r = append(r, s[start:])
	return r
}
func indexStr(s, sub string) int {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return i
		}
	}
	return -1
}
func killPID(pid int) { _ = exec.Command("kill", "-9", strconv.Itoa(pid)).Run() }
