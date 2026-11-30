package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

type AdminServer struct {
	m       *Manager
	port    int
	ln      net.Listener
	srv     *http.Server
	quitCh  chan struct{}
	quitOne sync.Once
}

func NewAdminServer(m *Manager) (*AdminServer, error) {
	preferred := m.config.Get().AdminPort
	var ln net.Listener
	var err error
	port := 0
	for p := preferred; p <= preferred+100 && p <= 65535; p++ {
		ln, err = net.Listen("tcp4", net.JoinHostPort(adminBindHost(), strconv.Itoa(p)))
		if err == nil {
			port = p
			break
		}
	}
	if ln == nil {
		return nil, fmt.Errorf("无法找到管理面板端口: %w", err)
	}
	a := &AdminServer{
		m:      m,
		port:   port,
		ln:     ln,
		quitCh: make(chan struct{}),
	}
	m.SetAdminPort(port)
	a.srv = &http.Server{
		Handler:           a,
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       2 * time.Minute,
	}
	go func() {
		err := a.srv.Serve(ln)
		if err != nil && !errors.Is(err, http.ErrServerClosed) {
			m.Logger().Printf("管理面板退出: %v", err)
		}
	}()
	a.writeRuntime()
	m.Logger().Printf("管理面板已启动: %s", a.URL())
	return a, nil
}

func (a *AdminServer) Port() int {
	return a.port
}

func (a *AdminServer) URL() string {
	return fmt.Sprintf("http://127.0.0.1:%d/", a.port)
}

func (a *AdminServer) Done() <-chan struct{} {
	return a.quitCh
}

func (a *AdminServer) Close() {
	ctxTimeout := 3 * time.Second
	done := make(chan struct{})
	go func() {
		_ = a.srv.Close()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(ctxTimeout):
	}
	_ = os.Remove(filepath.Join(a.m.dataDir, "runtime.json"))
}

func (a *AdminServer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if !isLoopbackRequest(r) && !adminAllowsRemote() {
		http.Error(w, "管理面板仅限本机访问", http.StatusForbidden)
		return
	}
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("X-Frame-Options", "DENY")
	w.Header().Set("Content-Security-Policy", "default-src 'self'; img-src 'self' data:; style-src 'self' 'unsafe-inline'; script-src 'self'; connect-src 'self'; frame-ancestors 'none'")

	switch {
	case r.URL.Path == "/" || r.URL.Path == "/index.html":
		serveEmbedded(w, r, "web/admin.html", "text/html; charset=utf-8")
	case r.URL.Path == "/assets/admin.css":
		serveEmbedded(w, r, "web/admin.css", "text/css; charset=utf-8")
	case r.URL.Path == "/assets/admin.js":
		serveEmbedded(w, r, "web/admin.js", "text/javascript; charset=utf-8")
	case r.URL.Path == "/api/ping":
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "name": appName, "version": appVersion})
	case r.URL.Path == "/api/state":
		a.handleState(w, r)
	case r.URL.Path == "/api/apply":
		a.handleApply(w, r)
	case r.URL.Path == "/api/protocol":
		a.handleProtocol(w, r)
	case r.URL.Path == "/api/port":
		a.handleProtocolPort(w, r)
	case r.URL.Path == "/api/restart":
		a.handleRestart(w, r)
	case r.URL.Path == "/api/reset-password":
		a.handleResetPassword(w, r)
	case r.URL.Path == "/api/open-folder":
		a.handleOpenFolder(w, r)
	case r.URL.Path == "/api/open-portal":
		a.handleOpenPortal(w, r)
	case r.URL.Path == "/api/logs":
		a.handleLogs(w, r)
	case r.URL.Path == "/api/shutdown":
		a.handleShutdown(w, r)
	default:
		http.NotFound(w, r)
	}
}

func (a *AdminServer) handleState(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		apiError(w, http.StatusMethodNotAllowed, errors.New("仅支持 GET"))
		return
	}
	writeJSON(w, http.StatusOK, a.m.State())
}

func (a *AdminServer) handleApply(w http.ResponseWriter, r *http.Request) {
	if !a.checkAdminMutation(w, r) {
		return
	}
	var req struct {
		Settings Settings `json:"settings"`
		Restart  bool     `json:"restart"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		apiError(w, http.StatusBadRequest, errors.New("配置内容无效"))
		return
	}
	warnings, err := a.m.Apply(req.Settings, req.Restart)
	if err != nil {
		apiError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "warnings": warnings})
}

func (a *AdminServer) handleProtocol(w http.ResponseWriter, r *http.Request) {
	if !a.checkAdminMutation(w, r) {
		return
	}
	var req struct {
		Name    string `json:"name"`
		Enabled bool   `json:"enabled"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		apiError(w, http.StatusBadRequest, errors.New("请求内容无效"))
		return
	}
	if err := a.m.SetProtocol(req.Name, req.Enabled); err != nil {
		apiError(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (a *AdminServer) handleRestart(w http.ResponseWriter, r *http.Request) {
	if !a.checkAdminMutation(w, r) {
		return
	}
	var req struct {
		Name string `json:"name"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		apiError(w, http.StatusBadRequest, errors.New("请求内容无效"))
		return
	}
	if err := a.m.RestartProtocol(req.Name); err != nil {
		apiError(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (a *AdminServer) handleProtocolPort(w http.ResponseWriter, r *http.Request) {
	if !a.checkAdminMutation(w, r) {
		return
	}
	var req struct {
		Name     string `json:"name"`
		Port     int    `json:"port"`
		AutoPort bool   `json:"autoPort"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		apiError(w, http.StatusBadRequest, errors.New("请求内容无效"))
		return
	}
	if err := a.m.ApplyProtocolPort(req.Name, req.Port, req.AutoPort); err != nil {
		apiError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (a *AdminServer) handleResetPassword(w http.ResponseWriter, r *http.Request) {
	if !a.checkAdminMutation(w, r) {
		return
	}
	password, err := a.m.ResetPassword()
	if err != nil {
		apiError(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "password": password})
}

func (a *AdminServer) handleOpenFolder(w http.ResponseWriter, r *http.Request) {
	if !a.checkAdminMutation(w, r) {
		return
	}
	root := a.m.config.Get().Root
	if err := openPath(root); err != nil {
		apiError(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (a *AdminServer) handleOpenPortal(w http.ResponseWriter, r *http.Request) {
	if !a.checkAdminMutation(w, r) {
		return
	}
	state := a.m.State()
	for _, p := range state.Protocols {
		if p.Name == "http" && p.Running && len(p.Endpoints) > 0 {
			if err := openBrowser(p.Endpoints[0]); err != nil {
				apiError(w, http.StatusInternalServerError, err)
				return
			}
			writeJSON(w, http.StatusOK, map[string]any{"ok": true, "url": p.Endpoints[0]})
			return
		}
	}
	apiError(w, http.StatusConflict, errors.New("HTTP 协议当前未启动"))
}

func (a *AdminServer) handleLogs(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		apiError(w, http.StatusMethodNotAllowed, errors.New("仅支持 GET"))
		return
	}
	name := strings.TrimSpace(r.URL.Query().Get("name"))
	var file string
	switch {
	case name == "" || name == "app":
		file = filepath.Join(a.m.logDir, "lumashare.log")
	case name == "http":
		file = filepath.Join(a.m.logDir, "http.log")
	case isProtocolName(name):
		file = filepath.Join(a.m.logDir, name+".log")
	default:
		apiError(w, http.StatusBadRequest, errors.New("未知日志"))
		return
	}
	text, err := readLogTail(file, 256*1024)
	if err != nil {
		if os.IsNotExist(err) {
			text = ""
		} else {
			apiError(w, http.StatusInternalServerError, err)
			return
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "name": name, "path": file, "content": text})
}

func (a *AdminServer) handleShutdown(w http.ResponseWriter, r *http.Request) {
	if !a.checkAdminMutation(w, r) {
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
	a.signalQuit()
}

func (a *AdminServer) checkAdminMutation(w http.ResponseWriter, r *http.Request) bool {
	if r.Method != http.MethodPost {
		apiError(w, http.StatusMethodNotAllowed, errors.New("仅支持 POST"))
		return false
	}
	if r.Header.Get("X-Luma-Admin") != a.m.csrf {
		apiError(w, http.StatusForbidden, errors.New("管理请求校验失败"))
		return false
	}
	return true
}

func (a *AdminServer) signalQuit() {
	a.quitOne.Do(func() {
		a.m.Logger().Printf("收到退出请求")
		close(a.quitCh)
	})
}

func (a *AdminServer) writeRuntime() {
	payload := map[string]any{
		"pid":       os.Getpid(),
		"adminPort": a.port,
		"startedAt": time.Now().Format(time.RFC3339),
		"version":   appVersion,
		"csrf":      a.m.csrf,
	}
	raw, _ := json.MarshalIndent(payload, "", "  ")
	_ = os.MkdirAll(a.m.dataDir, 0755)
	_ = os.WriteFile(filepath.Join(a.m.dataDir, "runtime.json"), raw, 0600)
}

func isLoopbackRequest(r *http.Request) bool {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return false
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}
