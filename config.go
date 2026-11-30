package main

import (
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"sync"
)

const (
	appName   = "LumaShare"
	appNameCN = "光屿"
)

var appVersion = "1.0.0"

type ProtocolSettings struct {
	Enabled  bool `json:"enabled"`
	Port     int  `json:"port"`
	AutoPort bool `json:"autoPort"`
}

type Settings struct {
	Root         string                      `json:"root"`
	AdminPort    int                         `json:"adminPort"`
	AutoStart    bool                        `json:"autoStart"`
	AuthEnabled  bool                        `json:"authEnabled"`
	Username     string                      `json:"username"`
	Password     string                      `json:"password"`
	ReadOnly     bool                        `json:"readOnly"`
	UploadOnly   bool                        `json:"uploadOnly"`
	NoDelete     bool                        `json:"noDelete"`
	SMBShare     string                      `json:"smbShare"`
	SMBWorkgroup string                      `json:"smbWorkgroup"`
	Protocols    map[string]ProtocolSettings `json:"protocols"`
}

type ConfigStore struct {
	mu   sync.RWMutex
	path string
	data Settings
}

var shareNamePattern = regexp.MustCompile(`^[A-Za-z0-9_-]{1,32}$`)

func defaultSettings() Settings {
	return Settings{
		Root:         defaultShareRoot(),
		AdminPort:    7788,
		AutoStart:    true,
		AuthEnabled:  true,
		Username:     "luma",
		Password:     "Luma-" + randomToken(10),
		ReadOnly:     false,
		UploadOnly:   false,
		NoDelete:     false,
		SMBShare:     "LumaShare",
		SMBWorkgroup: "WORKGROUP",
		Protocols: map[string]ProtocolSettings{
			"http":   {Enabled: true, Port: 8088, AutoPort: true},
			"webdav": {Enabled: true, Port: 8089, AutoPort: true},
			"ftp":    {Enabled: true, Port: 2121, AutoPort: true},
			"smb":    {Enabled: true, Port: 1445, AutoPort: true},
		},
	}
}

func defaultShareRoot() string {
	if runtime.GOOS == "windows" {
		if _, err := os.Stat(`M:\`); err == nil {
			return `M:\SharedFile`
		}
	}
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		return filepath.Join(home, "LumaShare")
	}
	return filepath.Join(os.TempDir(), "LumaShare")
}

func loadConfigStore(baseDir string) (*ConfigStore, error) {
	path := filepath.Join(baseDir, "data", "config.json")
	initial, err := applyEnvironmentSettings(defaultSettings())
	if err != nil {
		return nil, err
	}
	store := &ConfigStore{path: path, data: initial}
	raw, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		if err := os.MkdirAll(store.data.Root, 0755); err != nil {
			return nil, fmt.Errorf("创建默认共享目录失败: %w", err)
		}
		if err := store.Save(store.data); err != nil {
			return nil, err
		}
		return store, nil
	}
	if err != nil {
		return nil, err
	}
	var loaded Settings
	if err := json.Unmarshal(raw, &loaded); err != nil {
		return nil, fmt.Errorf("读取配置失败: %w", err)
	}
	store.data, err = applyEnvironmentSettings(normalizeSettings(loaded))
	if err != nil {
		return nil, err
	}
	if err := store.Save(store.data); err != nil {
		return nil, err
	}
	return store, nil
}

func (c *ConfigStore) Get() Settings {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return cloneSettings(c.data)
}

func (c *ConfigStore) Save(s Settings) error {
	s = normalizeSettings(s)
	if err := validateSettings(s); err != nil {
		return err
	}
	raw, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(c.path), 0755); err != nil {
		return err
	}
	tmp := c.path + ".tmp"
	if err := os.WriteFile(tmp, raw, 0600); err != nil {
		return err
	}
	if err := os.Rename(tmp, c.path); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	c.mu.Lock()
	c.data = cloneSettings(s)
	c.mu.Unlock()
	return nil
}

func (c *ConfigStore) Path() string {
	return c.path
}

func normalizeSettings(s Settings) Settings {
	def := defaultSettings()
	if strings.TrimSpace(s.Root) == "" {
		s.Root = def.Root
	}
	s.Root = filepath.Clean(strings.TrimSpace(s.Root))
	if s.AdminPort < 1024 || s.AdminPort > 65535 {
		s.AdminPort = def.AdminPort
	}
	if strings.TrimSpace(s.Username) == "" {
		s.Username = def.Username
	}
	if s.Password == "" {
		s.Password = def.Password
	}
	if strings.TrimSpace(s.SMBShare) == "" {
		s.SMBShare = def.SMBShare
	}
	if strings.TrimSpace(s.SMBWorkgroup) == "" {
		s.SMBWorkgroup = def.SMBWorkgroup
	}
	if s.Protocols == nil {
		s.Protocols = map[string]ProtocolSettings{}
	}
	for _, name := range protocolNames {
		p, ok := s.Protocols[name]
		if !ok {
			p = def.Protocols[name]
		}
		if p.Port < 1024 || p.Port > 65535 {
			p.Port = def.Protocols[name].Port
		}
		s.Protocols[name] = p
	}
	return s
}

func validateSettings(s Settings) error {
	info, err := os.Stat(s.Root)
	if err != nil {
		return fmt.Errorf("共享目录不可用: %w", err)
	}
	if !info.IsDir() {
		return errors.New("共享路径不是文件夹")
	}
	if s.AuthEnabled {
		if strings.TrimSpace(s.Username) == "" {
			return errors.New("启用访问保护时用户名不能为空")
		}
		if len(s.Password) < 6 {
			return errors.New("密码至少需要 6 个字符")
		}
	}
	if !shareNamePattern.MatchString(s.SMBShare) {
		return errors.New("SMB 共享名仅支持 1-32 位字母、数字、下划线或短横线")
	}
	for _, name := range protocolNames {
		p := s.Protocols[name]
		if p.Port < 1024 || p.Port > 65535 {
			return fmt.Errorf("%s 端口必须在 1024-65535 之间", protocolLabel(name))
		}
	}
	return nil
}

func cloneSettings(s Settings) Settings {
	out := s
	out.Protocols = make(map[string]ProtocolSettings, len(s.Protocols))
	for k, v := range s.Protocols {
		out.Protocols[k] = v
	}
	return out
}

func randomToken(n int) string {
	const alphabet = "ABCDEFGHJKLMNPQRSTUVWXYZabcdefghijkmnopqrstuvwxyz23456789"
	buf := make([]byte, n)
	if _, err := rand.Read(buf); err != nil {
		panic(err)
	}
	for i := range buf {
		buf[i] = alphabet[int(buf[i])%len(alphabet)]
	}
	return string(buf)
}
