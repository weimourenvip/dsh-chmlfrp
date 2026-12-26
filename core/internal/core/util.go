package core

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"regexp"
	"strings"
)

var ansiRe = regexp.MustCompile("\x1b\\[[0-9;?]*[a-zA-Z]")

func stripANSI(s string) string { return ansiRe.ReplaceAllString(s, "") }

func randHex(n int) string {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return hex.EncodeToString(b)
}

func maskToken(tok string) string {
	if len(tok) <= 6 {
		if tok == "" {
			return ""
		}
		return "****"
	}
	return tok[:4] + "****" + tok[len(tok)-2:]
}

func maskArgs(args []string) []string {
	out := append([]string(nil), args...)
	for i := 0; i < len(out); i++ {
		if out[i] == "-u" || out[i] == "--token" || out[i] == "-t" {
			if i+1 < len(out) {
				out[i+1] = maskToken(out[i+1])
				i++
			}
		} else if strings.HasPrefix(out[i], "--token=") {
			out[i] = "--token=" + maskToken(strings.TrimPrefix(out[i], "--token="))
		}
	}
	return out
}

func parseJSON(data []byte, v interface{}) error { return json.Unmarshal(data, v) }
