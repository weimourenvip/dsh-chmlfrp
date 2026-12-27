package core

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"
)

const (
	DefaultPort       = 19600
	DefaultBind       = "0.0.0.0"
	Version           = "0.1.2"
	authFileName      = "auth.json"
	dataDirFolderName = "chmlfrp-data"
)

type Options struct {
	Port           int
	Bind           string
	DataDir        string
	FrpcPath       string
	APIBase        string
	Silent         bool
	NoInteract     bool
	KeepFrpc       bool
	NonInteractive bool
}

type AuthFile struct {
	RenewToken string `json:"renew_token"`
	CreatedAt  int64  `json:"created_at"`
}

type Core struct {
	mu           sync.RWMutex
	opt          Options
	dataDir      string
	frpcPath     string
	sessionToken string
	auth         AuthFile
	mgr          *Manager
	api          *ChmlClient
}

// ResolveDataDir picks a portable data directory next to the executable,
// falling back to the user's home directory if that directory is not writable.
func ResolveDataDir(explicit string) (string, error) {
	if explicit != "" {
		abs, err := filepath.Abs(explicit)
		if err != nil {
			return "", err
		}
		if err := tryWritableDir(abs); err != nil {
			return "", fmt.Errorf("指定的数据目录不可用 %s: %w", abs, err)
		}
		return abs, nil
	}
	if exe, err := os.Executable(); err == nil {
		exeDir := filepath.Dir(exe)
		candidate := filepath.Join(exeDir, dataDirFolderName)
		if err := tryWritableDir(candidate); err == nil {
			return candidate, nil
		}
	}
	home, err := os.UserHomeDir()
	if err != nil {
		if cwd, e2 := os.Getwd(); e2 == nil {
			candidate := filepath.Join(cwd, dataDirFolderName)
			if err := tryWritableDir(candidate); err == nil {
				return candidate, nil
			}
		}
		return "", err
	}
	fallback := filepath.Join(home, dataDirFolderName)
	if err := tryWritableDir(fallback); err != nil {
		return "", err
	}
	return fallback, nil
}

func tryWritableDir(dir string) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".wtest-*")
	if err != nil {
		return err
	}
	name := f.Name()
	_ = f.Close()
	_ = os.Remove(name)
	return nil
}

func NewCore(opt Options) (*Core, error) {
	if opt.Port <= 0 {
		opt.Port = DefaultPort
	}
	if opt.Bind == "" {
		opt.Bind = DefaultBind
	}
	if opt.APIBase == "" {
		opt.APIBase = os.Getenv("CHMLFRP_API_BASE")
	}
	if opt.APIBase == "" {
		opt.APIBase = "https://cf-v2.uapis.cn"
	}

	dataDir, err := ResolveDataDir(opt.DataDir)
	if err != nil {
		return nil, err
	}

	auth, err := loadOrCreateAuth(filepath.Join(dataDir, authFileName))
	if err != nil {
		return nil, err
	}

	frpcPath, err := materializeFrpc(dataDir, opt.FrpcPath)
	if err != nil {
		return nil, err
	}

	c := &Core{
		opt:          opt,
		dataDir:      dataDir,
		frpcPath:     frpcPath,
		sessionToken: randHex(24),
		auth:         auth,
		api:          NewChmlClient(opt.APIBase),
	}
	c.mgr = NewManager(frpcPath, dataDir)
	return c, nil
}

func loadOrCreateAuth(path string) (AuthFile, error) {
	var a AuthFile
	if b, err := os.ReadFile(path); err == nil {
		if json.Unmarshal(b, &a) == nil && len(a.RenewToken) >= 32 {
			return a, nil
		}
	}
	a = AuthFile{RenewToken: randHex(32), CreatedAt: time.Now().Unix()}
	if err := saveAuth(path, a); err != nil {
		return a, err
	}
	return a, nil
}

func saveAuth(path string, a AuthFile) error {
	b, _ := json.MarshalIndent(a, "", "  ")
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	_ = os.Chmod(tmp, 0o600)
	if err := os.Rename(tmp, path); err != nil {
		// Windows rename fails if target exists
		if rmErr := os.Remove(path); rmErr == nil || os.IsNotExist(rmErr) {
			return os.Rename(tmp, path)
		}
		return err
	}
	return nil
}

func (c *Core) RotateTokens() (string, string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.auth = AuthFile{RenewToken: randHex(32), CreatedAt: time.Now().Unix()}
	c.sessionToken = randHex(24)
	_ = saveAuth(filepath.Join(c.dataDir, authFileName), c.auth)
	return c.sessionToken, c.auth.RenewToken
}

func (c *Core) Tokens() (session string, renew string) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.sessionToken, c.auth.RenewToken
}

func (c *Core) validToken(tok string) bool {
	if tok == "" {
		return false
	}
	c.mu.RLock()
	defer c.mu.RUnlock()
	return tok == c.sessionToken || tok == c.auth.RenewToken
}

func (c *Core) validRenew(tok string) bool {
	if tok == "" {
		return false
	}
	c.mu.RLock()
	defer c.mu.RUnlock()
	return tok == c.auth.RenewToken
}

func (c *Core) DataDir() string   { return c.dataDir }
func (c *Core) FrpcPath() string  { return c.frpcPath }
func (c *Core) Manager() *Manager { return c.mgr }
