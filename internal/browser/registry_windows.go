//go:build windows

package browser

import (
	"errors"
	"fmt"
	"strings"

	"golang.org/x/sys/windows/registry"
)

// ReadRegistryEntries is a read-only enumeration of Chrome's Native Messaging
// host registration under HKCU and HKLM in the default, 32-bit and 64-bit
// views. Missing keys are skipped; malformed values become entries with Error.
func ReadRegistryEntries() ([]RegistryEntry, error) {
	views := []struct {
		flag uint32
		name string
	}{
		{0, "默认视图"},
		{registry.WOW64_32KEY, "32 位视图"},
		{registry.WOW64_64KEY, "64 位视图"},
	}
	hives := []struct {
		key  registry.Key
		name string
	}{
		{registry.CURRENT_USER, "HKCU"},
		{registry.LOCAL_MACHINE, "HKLM"},
	}
	entries := make([]RegistryEntry, 0, len(views)*len(hives))
	for _, hive := range hives {
		for _, view := range views {
			entry := RegistryEntry{Hive: hive.name, View: view.name}
			key, err := registry.OpenKey(hive.key, RegistryKey, registry.READ|view.flag)
			if err != nil {
				if errors.Is(err, registry.ErrNotExist) {
					continue
				}
				entry.Error = fmt.Sprintf("无法读取 %s %s 注册项：%v", hive.name, view.name, err)
				entries = append(entries, entry)
				continue
			}
			value, _, valueErr := key.GetStringValue("")
			_ = key.Close()
			switch {
			case valueErr == nil && value != "":
				entry.ManifestPath = value
			case valueErr == nil:
				entry.Error = fmt.Sprintf("%s %s 注册项的清单路径无效", hive.name, view.name)
			case errors.Is(valueErr, registry.ErrNotExist):
				entry.Error = fmt.Sprintf("%s %s 注册项缺少清单路径", hive.name, view.name)
			case errors.Is(valueErr, registry.ErrUnexpectedType):
				entry.Error = fmt.Sprintf("%s %s 注册项的清单路径无效", hive.name, view.name)
			default:
				entry.Error = fmt.Sprintf("无法读取 %s %s 注册值：%v", hive.name, view.name, valueErr)
			}
			entries = append(entries, entry)
		}
	}
	return entries, nil
}

// WriteHKCURegistration explicitly writes the manifest path as HKCU default
// value for Chrome's NativeMessagingHosts key. It is the only write path to the
// real registry; Diagnose never calls it. Tests must inject WriteRegistry instead
// of calling this function.
func WriteHKCURegistration(manifestPath string) error {
	if strings.TrimSpace(manifestPath) == "" {
		return errors.New("本机桥接清单路径无效")
	}
	key, _, err := registry.CreateKey(registry.CURRENT_USER, RegistryKey, registry.SET_VALUE|registry.QUERY_VALUE)
	if err != nil {
		return fmt.Errorf("无法创建 Chrome 本机桥接注册项：%w", err)
	}
	defer key.Close()
	if err := key.SetStringValue("", manifestPath); err != nil {
		return fmt.Errorf("无法写入 Chrome 本机桥接注册值：%w", err)
	}
	return nil
}
