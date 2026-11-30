package main

import (
	"fmt"
	"os"
	"strconv"
	"strings"
)

func applyEnvironmentSettings(s Settings) (Settings, error) {
	envString("LUMASHARE_ROOT", &s.Root)
	envPassword("LUMASHARE_PASSWORD", &s.Password)
	envString("LUMASHARE_USERNAME", &s.Username)
	envString("LUMASHARE_SMB_SHARE", &s.SMBShare)
	envString("LUMASHARE_SMB_WORKGROUP", &s.SMBWorkgroup)

	for name, target := range map[string]*bool{
		"LUMASHARE_AUTO_START":   &s.AutoStart,
		"LUMASHARE_AUTH_ENABLED": &s.AuthEnabled,
		"LUMASHARE_READ_ONLY":    &s.ReadOnly,
		"LUMASHARE_UPLOAD_ONLY":  &s.UploadOnly,
		"LUMASHARE_NO_DELETE":    &s.NoDelete,
	} {
		if err := envBool(name, target); err != nil {
			return s, err
		}
	}
	if err := envInt("LUMASHARE_ADMIN_PORT", &s.AdminPort); err != nil {
		return s, err
	}

	for _, name := range protocolNames {
		p := s.Protocols[name]
		prefix := "LUMASHARE_" + strings.ToUpper(name)
		if err := envBool(prefix+"_ENABLED", &p.Enabled); err != nil {
			return s, err
		}
		if err := envBool(prefix+"_AUTO_PORT", &p.AutoPort); err != nil {
			return s, err
		}
		if err := envInt(prefix+"_PORT", &p.Port); err != nil {
			return s, err
		}
		s.Protocols[name] = p
	}
	return s, nil
}

func envString(name string, target *string) {
	value, ok := os.LookupEnv(name)
	if !ok || strings.TrimSpace(value) == "" {
		return
	}
	*target = strings.TrimSpace(value)
}

func envPassword(name string, target *string) {
	value, ok := os.LookupEnv(name)
	if !ok || value == "" {
		return
	}
	*target = value
}

func envBool(name string, target *bool) error {
	value, ok := os.LookupEnv(name)
	if !ok || strings.TrimSpace(value) == "" {
		return nil
	}
	parsed, err := strconv.ParseBool(strings.TrimSpace(value))
	if err != nil {
		return fmt.Errorf("%s 必须是布尔值: %w", name, err)
	}
	*target = parsed
	return nil
}

func envInt(name string, target *int) error {
	value, ok := os.LookupEnv(name)
	if !ok || strings.TrimSpace(value) == "" {
		return nil
	}
	parsed, err := strconv.Atoi(strings.TrimSpace(value))
	if err != nil {
		return fmt.Errorf("%s 必须是整数: %w", name, err)
	}
	*target = parsed
	return nil
}

func envBoolValue(name string) bool {
	value := strings.TrimSpace(os.Getenv(name))
	if value == "" {
		return false
	}
	parsed, err := strconv.ParseBool(value)
	return err == nil && parsed
}

func adminBindHost() string {
	value := strings.TrimSpace(os.Getenv("LUMASHARE_ADMIN_BIND"))
	if value == "" {
		return "127.0.0.1"
	}
	return value
}

func adminAllowsRemote() bool {
	return envBoolValue("LUMASHARE_ADMIN_ALLOW_REMOTE")
}
