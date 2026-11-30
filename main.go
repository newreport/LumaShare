package main

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"
)

type runtimeInfo struct {
	PID       int    `json:"pid"`
	AdminPort int    `json:"adminPort"`
	StartedAt string `json:"startedAt"`
	Version   string `json:"version"`
	CSRF      string `json:"csrf"`
}

func main() {
	noBrowser := flag.Bool("no-browser", false, "启动后不自动打开管理面板")
	stop := flag.Bool("stop", false, "停止正在运行的 LumaShare")
	flag.Parse()

	baseDir := executableDir()
	if err := os.MkdirAll(filepath.Join(baseDir, "data", "logs"), 0755); err != nil {
		panic(err)
	}
	if *stop {
		stopRunningInstance(baseDir)
		return
	}

	release, already, err := acquireSingleInstance(`Local\LumaShare.GuangYu.Singleton`)
	if err != nil {
		panic(err)
	}
	defer release()
	if already {
		openExistingAdmin(baseDir)
		return
	}

	config, err := loadConfigStore(baseDir)
	if err != nil {
		panic(err)
	}
	manager, err := NewManager(baseDir, config)
	if err != nil {
		panic(err)
	}
	defer manager.Close()
	manager.Logger().Printf("============================================================")
	manager.Logger().Printf("%s %s 启动，共享目录 %s", appName, appVersion, config.Get().Root)

	admin, err := NewAdminServer(manager)
	if err != nil {
		manager.Logger().Printf("管理面板启动失败: %v", err)
		panic(err)
	}
	defer admin.Close()

	manager.StartAuto()
	if !*noBrowser {
		_ = openBrowser(admin.URL())
	}

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, os.Interrupt, syscall.SIGTERM)
	select {
	case <-sigCh:
		manager.Logger().Printf("收到系统退出信号")
	case <-admin.Done():
	}

	manager.StopAll()
	manager.Logger().Printf("%s 已安全退出", appName)
}

func executableDir() string {
	exe, err := os.Executable()
	if err != nil {
		dir, _ := os.Getwd()
		return dir
	}
	abs, err := filepath.Abs(exe)
	if err != nil {
		return filepath.Dir(exe)
	}
	return filepath.Dir(abs)
}

func readRuntime(baseDir string) (runtimeInfo, error) {
	var rt runtimeInfo
	raw, err := os.ReadFile(filepath.Join(baseDir, "data", "runtime.json"))
	if err != nil {
		return rt, err
	}
	err = json.Unmarshal(raw, &rt)
	return rt, err
}

func openExistingAdmin(baseDir string) {
	rt, err := readRuntime(baseDir)
	if err != nil || rt.AdminPort <= 0 {
		_ = openBrowser("http://127.0.0.1:7788/")
		return
	}
	client := &http.Client{Timeout: 1200 * time.Millisecond}
	resp, err := client.Get(fmt.Sprintf("http://127.0.0.1:%d/api/ping", rt.AdminPort))
	if err == nil {
		_ = resp.Body.Close()
		if resp.StatusCode == http.StatusOK {
			_ = openBrowser(fmt.Sprintf("http://127.0.0.1:%d/", rt.AdminPort))
			return
		}
	}
	_ = openBrowser(fmt.Sprintf("http://127.0.0.1:%d/", rt.AdminPort))
}

func stopRunningInstance(baseDir string) {
	rt, err := readRuntime(baseDir)
	if err != nil || rt.AdminPort <= 0 {
		return
	}
	body, _ := json.Marshal(map[string]any{})
	req, err := http.NewRequest(http.MethodPost, fmt.Sprintf("http://127.0.0.1:%d/api/shutdown", rt.AdminPort), bytes.NewReader(body))
	if err != nil {
		return
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Luma-Admin", rt.CSRF)
	client := &http.Client{Timeout: 3 * time.Second}
	resp, err := client.Do(req)
	if err == nil {
		_ = resp.Body.Close()
	}
}
