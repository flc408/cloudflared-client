//go:build windows

package autostart

import (
	"errors"
	"strings"

	"golang.org/x/sys/windows/registry"
)

var (
	runKeyPath = `Software\Microsoft\Windows\CurrentVersion\Run`
	valueName  = "cloudflared-client"
)

func commandLine(exePath string) string {
	exePath = strings.Trim(strings.TrimSpace(exePath), `"`)
	if exePath == "" {
		return ""
	}
	return `"` + exePath + `"`
}

func Set(exePath string, enabled bool) error {
	cmd := commandLine(exePath)
	if cmd == "" {
		return errors.New("可执行文件路径为空")
	}
	if !enabled {
		key, err := registry.OpenKey(registry.CURRENT_USER, runKeyPath, registry.SET_VALUE)
		if errors.Is(err, registry.ErrNotExist) {
			return nil
		}
		if err != nil {
			return err
		}
		defer key.Close()
		if err := key.DeleteValue(valueName); err != nil && !errors.Is(err, registry.ErrNotExist) {
			return err
		}
		return nil
	}
	key, _, err := registry.CreateKey(registry.CURRENT_USER, runKeyPath, registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer key.Close()
	return key.SetStringValue(valueName, cmd)
}

func Enabled(exePath string) (bool, error) {
	expected := commandLine(exePath)
	if expected == "" {
		return false, nil
	}
	key, err := registry.OpenKey(registry.CURRENT_USER, runKeyPath, registry.QUERY_VALUE)
	if errors.Is(err, registry.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	defer key.Close()
	value, valueType, err := key.GetStringValue(valueName)
	if errors.Is(err, registry.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if valueType != registry.SZ {
		return false, nil
	}
	return strings.EqualFold(strings.TrimSpace(value), expected), nil
}
