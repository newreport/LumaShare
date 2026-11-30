package main

import (
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"time"
)

var protocolNames = []string{"http", "webdav", "ftp", "smb"}

func protocolLabel(name string) string {
	switch name {
	case "http":
		return "HTTP"
	case "webdav":
		return "WebDAV"
	case "ftp":
		return "FTP"
	case "smb":
		return "SMB"
	default:
		return name
	}
}

type ProtocolState struct {
	Name          string   `json:"name"`
	Label         string   `json:"label"`
	Enabled       bool     `json:"enabled"`
	Running       bool     `json:"running"`
	PreferredPort int      `json:"preferredPort"`
	Port          int      `json:"port"`
	AutoPort      bool     `json:"autoPort"`
	Error         string   `json:"error,omitempty"`
	StartedAt     string   `json:"startedAt,omitempty"`
	Endpoints     []string `json:"endpoints"`
	Note          string   `json:"note,omitempty"`
}

type AppState struct {
	Version      string          `json:"version"`
	Name         string          `json:"name"`
	NameCN       string          `json:"nameCN"`
	StartedAt    string          `json:"startedAt"`
	Hostname     string          `json:"hostname"`
	PrimaryIP    string          `json:"primaryIP"`
	IPs          []string        `json:"ips"`
	AdminPort    int             `json:"adminPort"`
	AdminURL     string          `json:"adminURL"`
	Settings     Settings        `json:"settings"`
	Protocols    []ProtocolState `json:"protocols"`
	EnginePath   string          `json:"enginePath"`
	EngineReady  bool            `json:"engineReady"`
	EngineVer    string          `json:"engineVersion"`
	RuntimeError string          `json:"runtimeError,omitempty"`
	CSRFToken    string          `json:"csrfToken"`
}

func isPortFree(port int) bool {
	ln, err := net.Listen("tcp4", net.JoinHostPort("0.0.0.0", strconv.Itoa(port)))
	if err != nil {
		return false
	}
	_ = ln.Close()
	return true
}

func waitForTCP(port int, timeout time.Duration) bool {
	deadline := time.Now().Add(timeout)
	addr := net.JoinHostPort("127.0.0.1", strconv.Itoa(port))
	for time.Now().Before(deadline) {
		conn, err := net.DialTimeout("tcp", addr, 250*time.Millisecond)
		if err == nil {
			_ = conn.Close()
			return true
		}
		time.Sleep(120 * time.Millisecond)
	}
	return false
}

func localIPv4s() []string {
	if overrides := configuredPublicIPs(); len(overrides) > 0 {
		return overrides
	}
	ifaces, err := net.Interfaces()
	if err != nil {
		return nil
	}
	type candidate struct {
		ip    string
		iface string
		score int
	}
	var candidates []candidate
	seen := map[string]bool{}
	for _, iface := range ifaces {
		if iface.Flags&net.FlagUp == 0 || iface.Flags&net.FlagLoopback != 0 {
			continue
		}
		addrs, err := iface.Addrs()
		if err != nil {
			continue
		}
		for _, addr := range addrs {
			ipNet, ok := addr.(*net.IPNet)
			if !ok {
				continue
			}
			ip := ipNet.IP.To4()
			if ip == nil || ip.IsLoopback() || ip.IsLinkLocalUnicast() {
				continue
			}
			text := ip.String()
			if !seen[text] {
				seen[text] = true
				candidates = append(candidates, candidate{
					ip:    text,
					iface: iface.Name,
					score: interfacePenalty(iface.Name)*100 + ipRank(text),
				})
			}
		}
	}
	sort.Slice(candidates, func(i, j int) bool {
		if candidates[i].score != candidates[j].score {
			return candidates[i].score < candidates[j].score
		}
		return candidates[i].ip < candidates[j].ip
	})
	out := make([]string, 0, len(candidates))
	for _, c := range candidates {
		out = append(out, c.ip)
	}
	return out
}

func configuredPublicIPs() []string {
	raw := strings.TrimSpace(os.Getenv("LUMASHARE_PUBLIC_IP"))
	if raw == "" {
		return nil
	}
	var out []string
	seen := map[string]bool{}
	for _, item := range strings.Split(raw, ",") {
		ip := net.ParseIP(strings.TrimSpace(item))
		if ip == nil || ip.To4() == nil {
			continue
		}
		text := ip.String()
		if !seen[text] {
			seen[text] = true
			out = append(out, text)
		}
	}
	return out
}

func interfacePenalty(name string) int {
	n := strings.ToLower(name)
	for _, preferred := range []string{"wlan", "wi-fi", "wifi", "ethernet", "以太网", "无线"} {
		if strings.Contains(n, preferred) {
			return -2
		}
	}
	for _, virtual := range []string{"tailscale", "nodebabylink", "bluetooth", "蓝牙", "vpn", "tap", "virtual", "vmware", "hyper-v", "veth", "本地连接*"} {
		if strings.Contains(n, virtual) {
			return 2
		}
	}
	return 0
}

func ipRank(s string) int {
	ip := net.ParseIP(s)
	if ip == nil {
		return 99
	}
	if ip.IsPrivate() {
		return 0
	}
	if strings.HasPrefix(s, "100.") {
		return 1
	}
	return 2
}

func copyFileIfMissing(src, dst string) error {
	if fileExists(dst) {
		return nil
	}
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	if err := os.MkdirAll(filepath.Dir(dst), 0755); err != nil {
		return err
	}
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0755)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		return err
	}
	return out.Close()
}

func fileExists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && !info.IsDir()
}

func humanBytes(n int64) string {
	const unit = 1024
	if n < unit {
		return fmt.Sprintf("%d B", n)
	}
	div, exp := int64(unit), 0
	for v := n / unit; v >= unit; v /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.1f %cB", float64(n)/float64(div), "KMGTPE"[exp])
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

func apiError(w http.ResponseWriter, status int, err error) {
	writeJSON(w, status, map[string]any{"ok": false, "error": err.Error()})
}

func engineBinaryName() string {
	if runtime.GOOS == "windows" {
		return "goshs.exe"
	}
	return "goshs"
}

func runtimeOS() string {
	if runtime.GOOS == "windows" {
		return "Windows"
	}
	return runtime.GOOS
}

func readLogTail(path string, maxBytes int64) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return "", err
	}
	start := info.Size() - maxBytes
	if start < 0 {
		start = 0
	}
	if _, err := f.Seek(start, io.SeekStart); err != nil {
		return "", err
	}
	raw, err := io.ReadAll(f)
	if err != nil {
		return "", err
	}
	return string(raw), nil
}

func newFileLogger(path string) (*log.Logger, *os.File, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		return nil, nil, err
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0644)
	if err != nil {
		return nil, nil, err
	}
	return log.New(f, "", log.Ldate|log.Ltime|log.Lmicroseconds), f, nil
}
