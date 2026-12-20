//go:build !windows

package browser

import "errors"

// ReadRegistryEntries is only supported on Windows Chrome.
func ReadRegistryEntries() ([]RegistryEntry, error) {
	return nil, errors.New("仅支持 Windows 的 Chrome 本机桥接注册表")
}

// WriteHKCURegistration is only supported on Windows Chrome.
func WriteHKCURegistration(manifestPath string) error {
	return errors.New("仅支持 Windows 的 Chrome 本机桥接注册表")
}
