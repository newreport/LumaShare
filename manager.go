package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"sync"
	"time"
)

type engineProc struct {
	name    string
	port    int
	cmd     *exec.Cmd
	logFile *os.File
	done    chan error
	started time.Time

	mu      sync.Mutex
	exited  bool
	exitErr error
}

type Manager struct {
	baseDir    string
	dataDir    string
	logDir     string
	enginePath string
	config     *ConfigStore
	logger     *log.Logger
	logFile    *os.File

	accessLogger *log.Logger
	accessFile   *os.File

	csrf      string
	startedAt time.Time
	adminPort int
	engineVer string
	jobHandle uintptr

	mu            sync.Mutex
	httpPort      int
	httpStartedAt time.Time
	httpServer    *http.Server
	httpLn        net.Listener
	engines       map[string]*engineProc
	lastErrors    map[string]string
}

func NewManager(baseDir string, config *ConfigStore) (*Manager, error) {
	dataDir := filepath.Join(baseDir, "data")
	logDir := filepath.Join(dataDir, "logs")
	if err := os.MkdirAll(logDir, 0755); err != nil {
		return nil, err
	}
	logger, logFile, err := newFileLogger(filepath.Join(logDir, "lumashare.log"))
	if err != nil {
		return nil, err
	}
	accessLogger, accessFile, err := newFileLogger(filepath.Join(logDir, "http.log"))
	if err != nil {
		_ = logFile.Close()
		return nil, err
	}
	m := &Manager{
		baseDir:      baseDir,
		dataDir:      dataDir,
		logDir:       logDir,
		enginePath:   filepath.Join(baseDir, "bin", engineBinaryName()),
		config:       config,
		logger:       logger,
		logFile:      logFile,
		accessLogger: accessLogger,
		accessFile:   accessFile,
		csrf:         randomToken(32),
		startedAt:    time.Now(),
		adminPort:    config.Get().AdminPort,
		engines:      map[string]*engineProc{},
		lastErrors:   map[string]string{},
	}
	m.engineVer = detectEngineVersion(m.enginePath)
	if job, err := newKillJob(); err == nil {
		m.jobHandle = job
	} else {
		m.logger.Printf("创建进程守护作业失败: %v", err)
	}
	return m, nil
}

func detectEngineVersion(path string) string {
	if !fileExists(path) {
		return ""
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, path, "-v")
	applyHiddenWindow(cmd)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return ""
	}
	match := regexp.MustCompile(`v\d+\.\d+\.\d+`).FindString(string(out))
	if match != "" {
		return "goshs " + match
	}
	return "goshs"
}

func (m *Manager) Logger() *log.Logger {
	return m.logger
}

func (m *Manager) SetAdminPort(port int) {
	m.mu.Lock()
	m.adminPort = port
	m.mu.Unlock()
}

func (m *Manager) AdminPort() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.adminPort
}

func (m *Manager) StartAuto() {
	m.mu.Lock()
	defer m.mu.Unlock()
	s := m.config.Get()
	if !s.AutoStart {
		m.logger.Printf("自动启动已关闭，协议等待手动开启")
		return
	}
	for _, name := range protocolNames {
		if s.Protocols[name].Enabled {
			if err := m.startProtocolLocked(name); err != nil {
				m.lastErrors[name] = err.Error()
				m.logger.Printf("[%s] 启动失败: %v", protocolLabel(name), err)
			}
		}
	}
}

func (m *Manager) Apply(s Settings, restart bool) ([]string, error) {
	s = normalizeSettings(s)
	if s.ReadOnly && s.UploadOnly {
		return nil, errors.New("只读模式与仅上传模式不能同时启用")
	}
	if err := validateSettings(s); err != nil {
		return nil, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.stopAllLocked()
	if err := m.config.Save(s); err != nil {
		return nil, err
	}
	m.logger.Printf("配置已保存: %s", m.config.Path())
	var warnings []string
	if restart {
		for _, name := range protocolNames {
			if s.Protocols[name].Enabled {
				if err := m.startProtocolLocked(name); err != nil {
					m.lastErrors[name] = err.Error()
					warnings = append(warnings, fmt.Sprintf("%s: %v", protocolLabel(name), err))
				}
			}
		}
	}
	return warnings, nil
}

func (m *Manager) SetProtocol(name string, enabled bool) error {
	if !isProtocolName(name) {
		return errors.New("未知协议")
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	s := m.config.Get()
	p := s.Protocols[name]
	p.Enabled = enabled
	s.Protocols[name] = p
	if err := m.config.Save(s); err != nil {
		return err
	}
	if enabled {
		return m.startProtocolLocked(name)
	}
	m.stopProtocolLocked(name)
	return nil
}

func (m *Manager) RestartProtocol(name string) error {
	if !isProtocolName(name) {
		return errors.New("未知协议")
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.stopProtocolLocked(name)
	return m.startProtocolLocked(name)
}

func (m *Manager) ApplyProtocolPort(name string, port int, autoPort bool) error {
	if !isProtocolName(name) {
		return errors.New("未知协议")
	}
	if port < 1024 || port > 65535 {
		return errors.New("端口必须在 1024-65535 之间")
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	s := m.config.Get()
	ps := s.Protocols[name]
	wasEnabled := ps.Enabled
	ps.Port = port
	ps.AutoPort = autoPort
	s.Protocols[name] = ps
	if err := m.config.Save(s); err != nil {
		return err
	}
	if wasEnabled {
		m.stopProtocolLocked(name)
		if err := m.startProtocolLocked(name); err != nil {
			m.lastErrors[name] = err.Error()
			return err
		}
	}
	m.logger.Printf("[%s] 端口设置已应用: %d (自动避让: %t)", protocolLabel(name), port, autoPort)
	return nil
}

func (m *Manager) StartProtocol(name string) error {
	if !isProtocolName(name) {
		return errors.New("未知协议")
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.startProtocolLocked(name)
}

func (m *Manager) StopProtocol(name string) error {
	if !isProtocolName(name) {
		return errors.New("未知协议")
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.stopProtocolLocked(name)
	return nil
}

func (m *Manager) StopAll() {
	m.mu.Lock()
	m.stopAllLocked()
	m.mu.Unlock()
}

func (m *Manager) Close() {
	m.StopAll()
	if m.accessFile != nil {
		_ = m.accessFile.Close()
	}
	if m.logFile != nil {
		_ = m.logFile.Close()
	}
	closeJob(m.jobHandle)
	m.jobHandle = 0
}

func (m *Manager) State() AppState {
	s := m.config.Get()
	ips := localIPv4s()
	primaryIP := ""
	if len(ips) > 0 {
		primaryIP = ips[0]
	}
	host, _ := os.Hostname()

	m.mu.Lock()
	adminPort := m.adminPort
	httpPort := m.httpPort
	httpStartedAt := m.httpStartedAt
	httpRunning := m.httpServer != nil && httpPort > 0
	startedAt := m.startedAt
	engineVer := m.engineVer
	states := make([]ProtocolState, 0, len(protocolNames))
	for _, name := range protocolNames {
		p := s.Protocols[name]
		st := ProtocolState{
			Name:          name,
			Label:         protocolLabel(name),
			Enabled:       p.Enabled,
			PreferredPort: p.Port,
			AutoPort:      p.AutoPort,
			Port:          p.Port,
		}
		if name == "http" {
			st.Running = httpRunning
			if httpRunning {
				st.Port = httpPort
				if !httpStartedAt.IsZero() {
					st.StartedAt = httpStartedAt.Format(time.RFC3339)
				} else {
					st.StartedAt = startedAt.Format(time.RFC3339)
				}
			}
		} else if proc := m.engines[name]; proc != nil {
			st.Running = true
			st.Port = proc.port
			st.StartedAt = proc.started.Format(time.RFC3339)
		}
		st.Error = m.lastErrors[name]
		st.Endpoints = protocolEndpoints(name, primaryIP, st.Port, s)
		if name == "smb" && st.Port != 445 {
			st.Note = "标准端口 445 可能已被系统服务占用；当前端口适合支持自定义端口的 SMB 客户端。"
		}
		if name == "webdav" {
			st.Note = "建议使用 Finder、RaiDrive、WinSCP 或支持 WebDAV 的客户端挂载。"
		}
		if name == "ftp" {
			st.Note = "浏览器通常不支持 FTP 上传，建议使用 FileZilla 或 WinSCP。"
		}
		if name == "http" {
			st.Note = "内置文件门户，支持浏览、上传、下载、重命名和删除。"
		}
		states = append(states, st)
	}
	runtimeErr := ""
	m.mu.Unlock()

	return AppState{
		Version:      appVersion,
		Name:         appName,
		NameCN:       appNameCN,
		StartedAt:    startedAt.Format(time.RFC3339),
		Hostname:     host,
		PrimaryIP:    primaryIP,
		IPs:          ips,
		AdminPort:    adminPort,
		AdminURL:     fmt.Sprintf("http://127.0.0.1:%d/", adminPort),
		Settings:     s,
		Protocols:    states,
		EnginePath:   m.enginePath,
		EngineReady:  fileExists(m.enginePath),
		EngineVer:    engineVer,
		RuntimeError: runtimeErr,
		CSRFToken:    m.csrf,
	}
}

func (m *Manager) ResetPassword() (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	s := m.config.Get()
	s.Password = "Luma-" + randomToken(12)
	m.stopAllLocked()
	if err := m.config.Save(s); err != nil {
		return "", err
	}
	for _, name := range protocolNames {
		if s.Protocols[name].Enabled {
			_ = m.startProtocolLocked(name)
		}
	}
	return s.Password, nil
}

func (m *Manager) startProtocolLocked(name string) error {
	if name == "http" {
		if m.httpServer != nil {
			return nil
		}
		return m.startHTTPLocked()
	}
	if p := m.engines[name]; p != nil {
		return nil
	}
	if !fileExists(m.enginePath) {
		return fmt.Errorf("协议引擎不存在: %s", m.enginePath)
	}
	s := m.config.Get()
	ps := s.Protocols[name]
	port, err := m.choosePortLocked(ps.Port, ps.AutoPort)
	if err != nil {
		return err
	}
	args, err := engineArgs(name, port, s)
	if err != nil {
		return err
	}
	logPath := filepath.Join(m.logDir, name+".log")
	lf, err := os.OpenFile(logPath, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0644)
	if err != nil {
		return err
	}
	_, _ = fmt.Fprintf(lf, "\n[%s] LumaShare starting %s on port %d\n", time.Now().Format("2006-01-02 15:04:05"), protocolLabel(name), port)
	cmd := exec.Command(m.enginePath, args...)
	applyHiddenWindow(cmd)
	cmd.Dir = m.baseDir
	cmd.Stdout = lf
	cmd.Stderr = lf
	if err := cmd.Start(); err != nil {
		_ = lf.Close()
		return err
	}
	if err := assignProcessToJob(m.jobHandle, cmd.Process.Pid); err != nil {
		m.logger.Printf("[%s] 加入进程守护作业失败: %v", protocolLabel(name), err)
	}
	p := &engineProc{
		name:    name,
		port:    port,
		cmd:     cmd,
		logFile: lf,
		done:    make(chan error, 1),
		started: time.Now(),
	}
	m.engines[name] = p
	delete(m.lastErrors, name)
	m.logger.Printf("[%s] 已启动，监听 0.0.0.0:%d (pid %d)", protocolLabel(name), port, cmd.Process.Pid)
	go m.waitEngine(p)

	deadline := time.Now().Add(7 * time.Second)
	for time.Now().Before(deadline) {
		if waitForTCP(port, 300*time.Millisecond) {
			select {
			case err := <-p.done:
				delete(m.engines, name)
				if err != nil {
					m.lastErrors[name] = err.Error()
					return err
				}
				return errors.New("协议引擎提前退出")
			default:
				return nil
			}
		}
		select {
		case err := <-p.done:
			delete(m.engines, name)
			if err == nil {
				err = errors.New("协议引擎提前退出")
			}
			m.lastErrors[name] = err.Error()
			return err
		default:
		}
	}
	killProcessTree(cmd.Process.Pid)
	delete(m.engines, name)
	err = fmt.Errorf("端口 %d 未在限定时间内就绪", port)
	m.lastErrors[name] = err.Error()
	return err
}

func (m *Manager) waitEngine(p *engineProc) {
	err := p.cmd.Wait()
	p.mu.Lock()
	p.exited = true
	p.exitErr = err
	p.mu.Unlock()
	p.done <- err
	close(p.done)
	if p.logFile != nil {
		_ = p.logFile.Close()
	}
	m.mu.Lock()
	if m.engines[p.name] == p {
		delete(m.engines, p.name)
		if err != nil {
			m.lastErrors[p.name] = err.Error()
		}
	}
	m.mu.Unlock()
	if err != nil {
		m.logger.Printf("[%s] 引擎退出: %v", protocolLabel(p.name), err)
	} else {
		m.logger.Printf("[%s] 引擎已停止", protocolLabel(p.name))
	}
}

func (m *Manager) stopProtocolLocked(name string) {
	if name == "http" {
		m.stopHTTPLocked()
		return
	}
	p := m.engines[name]
	if p == nil {
		return
	}
	if p.cmd.Process != nil {
		killProcessTree(p.cmd.Process.Pid)
	}
	select {
	case <-p.done:
	case <-time.After(4 * time.Second):
		if p.cmd.Process != nil {
			_ = p.cmd.Process.Kill()
		}
	}
	delete(m.engines, name)
	m.logger.Printf("[%s] 已停止", protocolLabel(name))
}

func (m *Manager) stopAllLocked() {
	for _, name := range []string{"smb", "ftp", "webdav", "http"} {
		m.stopProtocolLocked(name)
	}
}

func (m *Manager) startHTTPLocked() error {
	s := m.config.Get()
	ps := s.Protocols["http"]
	port, err := m.choosePortLocked(ps.Port, ps.AutoPort)
	if err != nil {
		return err
	}
	ln, err := net.Listen("tcp4", net.JoinHostPort("0.0.0.0", strconv.Itoa(port)))
	if err != nil {
		return fmt.Errorf("HTTP 监听失败: %w", err)
	}
	handler := newFilePortal(m)
	srv := &http.Server{
		Handler:           handler,
		ReadHeaderTimeout: 12 * time.Second,
		IdleTimeout:       3 * time.Minute,
		MaxHeaderBytes:    1 << 20,
	}
	m.httpServer = srv
	m.httpLn = ln
	m.httpPort = port
	m.httpStartedAt = time.Now()
	delete(m.lastErrors, "http")
	m.logger.Printf("[HTTP] 已启动，监听 0.0.0.0:%d", port)
	go func() {
		err := srv.Serve(ln)
		if err != nil && !errors.Is(err, http.ErrServerClosed) {
			m.logger.Printf("[HTTP] 服务退出: %v", err)
		}
	}()
	return nil
}

func (m *Manager) stopHTTPLocked() {
	if m.httpServer == nil {
		return
	}
	srv := m.httpServer
	port := m.httpPort
	m.httpServer = nil
	m.httpPort = 0
	m.httpLn = nil
	m.httpStartedAt = time.Time{}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	_ = srv.Shutdown(ctx)
	_ = srv.Close()
	m.logger.Printf("[HTTP] 已停止 (端口 %d)", port)
}

func (m *Manager) choosePortLocked(preferred int, auto bool) (int, error) {
	reserved := m.reservedPortsLocked()
	if !reserved[preferred] && isPortFree(preferred) {
		return preferred, nil
	}
	if !auto {
		return 0, fmt.Errorf("端口 %d 已被占用", preferred)
	}
	for p := preferred + 1; p <= preferred+120 && p <= 65535; p++ {
		if !reserved[p] && isPortFree(p) {
			m.logger.Printf("端口 %d 被占用，自动切换到 %d", preferred, p)
			return p, nil
		}
	}
	return 0, fmt.Errorf("端口 %d 附近没有可用端口", preferred)
}

func (m *Manager) reservedPortsLocked() map[int]bool {
	out := map[int]bool{}
	if m.adminPort > 0 {
		out[m.adminPort] = true
	}
	if m.httpPort > 0 {
		out[m.httpPort] = true
	}
	for _, p := range m.engines {
		out[p.port] = true
	}
	return out
}

func protocolEndpoints(name, ip string, port int, s Settings) []string {
	if ip == "" {
		ip = "127.0.0.1"
	}
	switch name {
	case "http":
		return []string{fmt.Sprintf("http://%s:%d/", ip, port)}
	case "webdav":
		return []string{fmt.Sprintf("http://%s:%d/", ip, port)}
	case "ftp":
		return []string{fmt.Sprintf("ftp://%s:%d/", ip, port)}
	case "smb":
		if runtime.GOOS == "windows" {
			return []string{fmt.Sprintf(`\\%s\%s`, ip, s.SMBShare), fmt.Sprintf("SMB 端口 %d", port)}
		}
		return []string{fmt.Sprintf("smb://%s:%d/%s", ip, port, s.SMBShare), fmt.Sprintf("SMB 端口 %d", port)}
	default:
		return nil
	}
}

func engineArgs(name string, port int, s Settings) ([]string, error) {
	args := []string{"-d", s.Root, "-i", "0.0.0.0", "-nh"}
	if s.AuthEnabled {
		args = append(args, "-b", s.Username+":"+s.Password)
	}
	if s.ReadOnly {
		args = append(args, "-ro")
	}
	if s.UploadOnly {
		args = append(args, "-uo")
	}
	if s.NoDelete {
		args = append(args, "-nd")
	}
	switch name {
	case "webdav":
		args = append(args, "-w", "-wp", strconv.Itoa(port))
	case "ftp":
		args = append(args, "-ftp", "-ftp-port", strconv.Itoa(port))
	case "smb":
		args = append(args,
			"-smb", "-smb-port", strconv.Itoa(port),
			"-smb-share", s.SMBShare,
			"-smb-domain", s.SMBWorkgroup,
		)
	default:
		return nil, fmt.Errorf("未知引擎协议: %s", name)
	}
	return args, nil
}

func isProtocolName(name string) bool {
	for _, n := range protocolNames {
		if n == name {
			return true
		}
	}
	return false
}
