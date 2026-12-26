package core

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/weimourenvip/dsh-chmlfrp/core/internal/embedded"
)

// materializeFrpc writes the embedded ChmlFrp frpc binary into the data dir
// (or uses the --frpc override path when supplied).
func materializeFrpc(dataDir, override string) (string, error) {
	if override != "" {
		abs, err := filepath.Abs(override)
		if err != nil {
			return "", err
		}
		st, err := os.Stat(abs)
		if err != nil {
			return "", fmt.Errorf("指定的 frpc 不存在: %w", err)
		}
		if st.IsDir() {
			return "", errors.New("--frpc 指向的是目录")
		}
		_ = os.Chmod(abs, 0o755)
		return abs, nil
	}
	if len(embedded.FrpcData) < 4096 {
		return "", errors.New("当前二进制未内嵌 frpc 核心（构建时请先运行 scripts/fetch_frpc.py 或使用 --frpc 指定路径）")
	}
	binDir := filepath.Join(dataDir, "bin")
	if err := os.MkdirAll(binDir, 0o755); err != nil {
		return "", err
	}
	target := filepath.Join(binDir, embedded.FrpcFileName)
	wantHash := sha256.Sum256(embedded.FrpcData)
	if f, err := os.Open(target); err == nil {
		h := sha256.New()
		_, _ = io.Copy(h, f)
		_ = f.Close()
		if bytes.Equal(h.Sum(nil), wantHash[:]) {
			_ = os.Chmod(target, 0o755)
			return target, nil
		}
	}
	tmp := target + ".tmp"
	if err := os.WriteFile(tmp, embedded.FrpcData, 0o755); err != nil {
		return "", err
	}
	if err := os.Rename(tmp, target); err != nil {
		_ = os.Remove(target)
		if err := os.Rename(tmp, target); err != nil {
			return "", err
		}
	}
	_ = os.Chmod(target, 0o755)
	_ = hex.EncodeToString(wantHash[:])
	return target, nil
}
