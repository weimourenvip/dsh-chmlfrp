package core

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

type Instance struct {
	Key        string   `json:"key"`
	Mode       string   `json:"mode"`
	PID        int      `json:"pid"`
	Args       []string `json:"-"`
	SafeArgs   []string `json:"args"`
	WorkDir    string   `json:"workdir"`
	ConfigPath string   `json:"config_path,omitempty"`
	LogPath    string   `json:"log_path"`
	StartedAt  int64    `json:"started_at"`
	Running    bool     `json:"running"`
	Exited     bool     `json:"exited"`
	ExitCode   *int     `json:"exit_code,omitempty"`
	Already    bool     `json:"already_running,omitempty"`
}

type metaFile struct {
	Key        string   `json:"key"`
	Mode       string   `json:"mode"`
	PID        int      `json:"pid"`
	Args       []string `json:"args"`
	WorkDir    string   `json:"workdir"`
	ConfigPath string   `json:"config_path,omitempty"`
	StartedAt  int64    `json:"started_at"`
}

type managedProc struct {
	inst *Instance
	cmd  *exec.Cmd
}

type Manager struct {
	mu       sync.Mutex
	frpcPath string
	dataDir  string
	procs    map[string]*managedProc
}

func NewManager(frpcPath, dataDir string) *Manager {
	return &Manager{
		frpcPath: frpcPath,
		dataDir:  dataDir,
		procs:    make(map[string]*managedProc),
	}
}

func (m *Manager) dirFor(key string) string {
	return filepath.Join(m.dataDir, "instances", key)
}

// Start launches frpc with args under a named instance key.
// If the same key is already running, it returns Already=true without duplicating.
func (m *Manager) Start(key, mode string, args []string, configPath string) (*Instance, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	key = sanitizeKey(key)
	if key == "" {
		key = shortKey(mode + strings.Join(args, " "))
	}

	if mp, ok := m.procs[key]; ok {
		if !mp.inst.Exited && pidAlive(mp.inst.PID) {
			cp := *mp.inst
			cp.Already = true
			cp.Running = true
			cp.SafeArgs = maskArgs(cp.Args)
			return &cp, nil
		}
		delete(m.procs, key)
	}

	dir := m.dirFor(key)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	logPath := filepath.Join(dir, "frpc.log")
	lf, err := os.OpenFile(logPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return nil, err
	}

	cmd := exec.Command(m.frpcPath, args...)
	cmd.Dir = dir
	cmd.Stdin = nil
	cmd.Stdout = lf
	cmd.Stderr = lf
	configureProc(cmd)
	if err := cmd.Start(); err != nil {
		_ = lf.Close()
		return nil, fmt.Errorf("启动 frpc 失败: %w", err)
	}

	inst := &Instance{
		Key:        key,
		Mode:       mode,
		PID:        cmd.Process.Pid,
		Args:       append([]string(nil), args...),
		SafeArgs:   maskArgs(args),
		WorkDir:    dir,
		ConfigPath: configPath,
		LogPath:    logPath,
		StartedAt:  time.Now().Unix(),
		Running:    true,
	}
	mp := &managedProc{inst: inst, cmd: cmd}
	m.procs[key] = mp

	mf := metaFile{Key: key, Mode: mode, PID: inst.PID, Args: inst.Args, WorkDir: dir, ConfigPath: configPath, StartedAt: inst.StartedAt}
	mb, _ := json.MarshalIndent(mf, "", "  ")
	_ = os.WriteFile(filepath.Join(dir, "instance.json"), mb, 0o600)

	go func(k string, p *managedProc, f *os.File) {
		err := p.cmd.Wait()
		_ = f.Close()
		m.mu.Lock()
		defer m.mu.Unlock()
		if cur, ok := m.procs[k]; ok && cur == p {
			p.inst.Running = false
			p.inst.Exited = true
			code := -1
			if p.cmd.ProcessState != nil {
				code = p.cmd.ProcessState.ExitCode()
			}
			_ = err
			p.inst.ExitCode = &code
		}
	}(key, mp, lf)

	cp := *inst
	cp.SafeArgs = maskArgs(cp.Args)
	return &cp, nil
}

func (m *Manager) List() []Instance {
	m.mu.Lock()
	defer m.mu.Unlock()
	seen := map[string]bool{}
	out := make([]Instance, 0)
	for k, mp := range m.procs {
		inst := *mp.inst
		inst.Running = !mp.inst.Exited && pidAlive(mp.inst.PID)
		inst.SafeArgs = maskArgs(inst.Args)
		out = append(out, inst)
		seen[k] = true
	}
	// Discover instances started by an earlier core process
	dirs, _ := os.ReadDir(filepath.Join(m.dataDir, "instances"))
	for _, de := range dirs {
		if !de.IsDir() {
			continue
		}
		key := sanitizeKey(de.Name())
		if key == "" || seen[key] {
			continue
		}
		mfPath := filepath.Join(m.dirFor(key), "instance.json")
		b, err := os.ReadFile(mfPath)
		if err != nil {
			continue
		}
		var mf metaFile
		if json.Unmarshal(b, &mf) != nil {
			continue
		}
		alive := pidAlive(mf.PID)
		inst := Instance{
			Key: key, Mode: mf.Mode, PID: mf.PID, Args: mf.Args, SafeArgs: maskArgs(mf.Args),
			WorkDir: mf.WorkDir, ConfigPath: mf.ConfigPath,
			LogPath:   filepath.Join(m.dirFor(key), "frpc.log"),
			StartedAt: mf.StartedAt, Running: alive, Exited: !alive,
		}
		if !alive {
			_ = os.Remove(mfPath)
		}
		out = append(out, inst)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Running != out[j].Running {
			return out[i].Running
		}
		return out[i].StartedAt > out[j].StartedAt
	})
	return out
}

func (m *Manager) lookup(key string) (*Instance, bool) {
	key = sanitizeKey(key)
	m.mu.Lock()
	if mp, ok := m.procs[key]; ok {
		cp := *mp.inst
		m.mu.Unlock()
		return &cp, true
	}
	m.mu.Unlock()
	b, err := os.ReadFile(filepath.Join(m.dirFor(key), "instance.json"))
	if err != nil {
		return nil, false
	}
	var mf metaFile
	if json.Unmarshal(b, &mf) != nil {
		return nil, false
	}
	alive := pidAlive(mf.PID)
	return &Instance{
		Key: key, Mode: mf.Mode, PID: mf.PID, Args: mf.Args, SafeArgs: maskArgs(mf.Args),
		WorkDir: mf.WorkDir, ConfigPath: mf.ConfigPath,
		LogPath:   filepath.Join(m.dirFor(key), "frpc.log"),
		StartedAt: mf.StartedAt, Running: alive, Exited: !alive,
	}, true
}

func (m *Manager) Stop(key string) (bool, error) {
	if key == "all" || key == "*" {
		return m.StopAll()
	}
	inst, ok := m.lookup(key)
	if !ok {
		return false, errors.New("未找到该实例: " + key)
	}
	if inst.PID > 0 && pidAlive(inst.PID) {
		// Safety: only kill processes recorded in our own instance metadata
		stopPID(inst.PID)
	}
	m.mu.Lock()
	if mp, ok := m.procs[inst.Key]; ok {
		mp.inst.Running = false
		mp.inst.Exited = true
		delete(m.procs, inst.Key)
	}
	m.mu.Unlock()
	_ = os.Remove(filepath.Join(m.dirFor(inst.Key), "instance.json"))
	return true, nil
}

func (m *Manager) StopAll() (bool, error) {
	list := m.List()
	stopped := 0
	for _, inst := range list {
		if inst.Running {
			_, _ = m.Stop(inst.Key)
			stopped++
		}
	}
	return true, nil
}

// StopChildrenOnExit stops running instances owned by this process (called on quit).
func (m *Manager) StopOwnedChildren() {
	m.mu.Lock()
	keys := make([]string, 0, len(m.procs))
	for k, mp := range m.procs {
		if !mp.inst.Exited {
			keys = append(keys, k)
		}
	}
	m.mu.Unlock()
	for _, k := range keys {
		_, _ = m.Stop(k)
	}
}

func (m *Manager) Restart(key string) (*Instance, error) {
	inst, ok := m.lookup(key)
	if !ok {
		return nil, errors.New("未找到实例: " + key)
	}
	cfg := inst.ConfigPath
	mode := inst.Mode
	args := append([]string(nil), inst.Args...)
	_, _ = m.Stop(inst.Key)
	if mode == "config" && cfg == "" {
		return nil, errors.New("原配置路径未知，请重新启动")
	}
	return m.Start(inst.Key, mode, args, cfg)
}

func (m *Manager) Logs(key string, lines int) (string, error) {
	if lines <= 0 || lines > 2000 {
		lines = 200
	}
	key = sanitizeKey(key)
	path := filepath.Join(m.dirFor(key), "frpc.log")
	f, err := os.Open(path)
	if err != nil {
		return "", errors.New("日志不存在: " + key)
	}
	defer f.Close()
	st, _ := f.Stat()
	const maxRead = 4 << 20
	off := int64(0)
	if st != nil && st.Size() > maxRead {
		off = st.Size() - maxRead
	}
	if _, err := f.Seek(off, io.SeekStart); err != nil {
		return "", err
	}
	b, err := io.ReadAll(io.LimitReader(f, maxRead))
	if err != nil {
		return "", err
	}
	s := stripANSI(string(b))
	all := strings.Split(s, "\n")
	if len(all) > lines {
		all = all[len(all)-lines:]
	}
	return strings.Join(all, "\n"), nil
}

func sanitizeKey(s string) string {
	s = strings.TrimSpace(s)
	var b strings.Builder
	for _, r := range s {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' || r == '_' {
			b.WriteRune(r)
		} else {
			b.WriteByte('_')
		}
	}
	out := b.String()
	if len(out) > 64 {
		out = out[:64]
	}
	if out == ".." {
		return "_"
	}
	return out
}
