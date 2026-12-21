package browser

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// RegistryKey is the per-user Chrome Native Messaging host registry key.
// The installer registered HKLM for all users in the old build; source
// development and Repair use HKCU only.
const RegistryKey = "Software\\Google\\Chrome\\NativeMessagingHosts\\" + HostName

// RegistryEntry is one Chrome Native Messaging host registration value read
// from a registry hive/view. Error describes a malformed or unreadable value;
// it is empty for a valid entry.
type RegistryEntry struct {
	Hive         string `json:"hive"`
	View         string `json:"view"`
	ManifestPath string `json:"manifest_path"`
	Error        string `json:"error,omitempty"`
}

// Diagnosis is the read-only result shown by the settings "本机组件" card.
type Diagnosis struct {
	OK                bool     `json:"ok"`
	CanRepair         bool     `json:"can_repair"`
	Issues            []string `json:"issues"`
	ExtensionDir      string   `json:"extension_dir"`
	ExpectedManifest  string   `json:"expected_manifest"`
	RegisteredCurrent bool     `json:"registered_current"`
}

// DiagnoseOptions configures Diagnose.
type DiagnoseOptions struct {
	Layout Layout
	// RegistryEntries, when non-nil, replaces the real registry read. Pass a
	// non-nil empty slice to represent "no registrations" in tests.
	RegistryEntries []RegistryEntry
	// ProbeHost, when non-nil, replaces running <host> --bridge-capabilities.
	ProbeHost func(hostPath string) []string
}

// normalizedPath mirrors the old _normalized_path: resolve symlinks when
// possible, make absolute and case-fold for Windows comparisons.
func normalizedPath(value string) string {
	value = strings.TrimSpace(value)
	if value == "" {
		return ""
	}
	resolved := resolvePath(value)
	return strings.ToLower(filepath.Clean(resolved))
}

// resolvePath makes path absolute and resolves symlinks. When the full path
// does not exist (for example a missing file referenced by an extension
// manifest), resolve the nearest existing ancestor and append the remaining
// components. This keeps containment comparisons on the same canonical root
// even when TEMP or the install directory is reached through a junction or
// symlink (as on GitHub-hosted Windows runners).
func resolvePath(path string) string {
	absolute, err := filepath.Abs(path)
	if err != nil {
		absolute = filepath.Clean(path)
	}
	current := absolute
	var missing []string
	for {
		if evaluated, err := filepath.EvalSymlinks(current); err == nil {
			parts := append([]string{evaluated}, missing...)
			return filepath.Join(parts...)
		}
		parent := filepath.Dir(current)
		if parent == current {
			return absolute
		}
		missing = append([]string{filepath.Base(current)}, missing...)
		current = parent
	}
}

func sameFilesystemPath(a, b string) bool {
	return strings.EqualFold(filepath.Clean(a), filepath.Clean(b))
}

// isWithinRoot reports whether candidate is root or lies below it.
func isWithinRoot(root, candidate string) bool {
	rootClean := strings.ToLower(filepath.Clean(root))
	candidateClean := strings.ToLower(filepath.Clean(candidate))
	if rootClean == candidateClean {
		return true
	}
	if !strings.HasSuffix(rootClean, string(filepath.Separator)) {
		rootClean += string(filepath.Separator)
	}
	return strings.HasPrefix(candidateClean, rootClean)
}

// extensionIDFromPublicKey derives the Chrome extension ID from the manifest
// "key" field (base64 DER public key): sha256 digest's first 16 bytes mapped to
// a-p. Invalid keys yield "".
func extensionIDFromPublicKey(key string) string {
	for _, r := range key {
		switch {
		case r >= 'A' && r <= 'Z', r >= 'a' && r <= 'z', r >= '0' && r <= '9', r == '+', r == '/', r == '=':
		default:
			return ""
		}
	}
	decoded, err := base64.StdEncoding.DecodeString(key)
	if err != nil {
		return ""
	}
	digest := sha256.Sum256(decoded)
	var builder strings.Builder
	for _, value := range digest[:16] {
		builder.WriteByte(byte('a' + (value >> 4)))
		builder.WriteByte(byte('a' + (value & 15)))
	}
	return builder.String()
}

// extensionManifestIssues checks the unpacked extension directory: manifest
// V3, pinned public key/ID, nativeMessaging permission, service worker,
// content scripts and every referenced file staying inside the directory.
func extensionManifestIssues(extensionDir string) []string {
	manifestPath := filepath.Join(extensionDir, "manifest.json")
	if info, err := os.Stat(extensionDir); err != nil || !info.IsDir() {
		return []string{"未找到扩展目录：" + extensionDir}
	}
	if info, err := os.Stat(manifestPath); err != nil || info.IsDir() {
		return []string{"缺少扩展清单：" + manifestPath}
	}
	data, err := os.ReadFile(manifestPath)
	if err != nil {
		return []string{fmt.Sprintf("扩展清单无法读取：%s（%v）", manifestPath, err)}
	}
	value, err := decodeConfigJSON(data)
	if err != nil {
		return []string{fmt.Sprintf("扩展清单无法读取：%s（%v）", manifestPath, err)}
	}
	manifest, ok := value.(map[string]any)
	if !ok {
		return []string{"扩展清单格式无效：" + manifestPath}
	}

	issues := make([]string, 0)
	version, versionOK := manifest["manifest_version"].(interface{ String() string })
	if !versionOK || version.String() != "3" {
		issues = append(issues, "扩展清单不是 Manifest V3："+manifestPath)
	}
	key, _ := manifest["key"].(string)
	if extensionIDFromPublicKey(key) != ExtensionID {
		issues = append(issues, fmt.Sprintf("扩展清单固定 ID 不匹配（应为 %s）", ExtensionID))
	}

	hasNativePermission := false
	if permissions, ok := manifest["permissions"].([]any); ok {
		for _, permission := range permissions {
			if text, ok := permission.(string); ok && text == "nativeMessaging" {
				hasNativePermission = true
				break
			}
		}
	}
	if !hasNativePermission {
		issues = append(issues, "扩展清单缺少 nativeMessaging 权限："+manifestPath)
	}

	references := make([]string, 0)
	hasServiceWorker := false
	if background, ok := manifest["background"].(map[string]any); ok {
		if worker, ok := background["service_worker"].(string); ok && strings.TrimSpace(worker) != "" {
			references = append(references, worker)
			hasServiceWorker = true
		}
	}
	if !hasServiceWorker {
		issues = append(issues, "扩展清单缺少 background.service_worker："+manifestPath)
	}

	hasContentScript := false
	if scripts, ok := manifest["content_scripts"].([]any); ok {
		for _, item := range scripts {
			script, ok := item.(map[string]any)
			if !ok {
				continue
			}
			validJS := make([]string, 0)
			if jsFiles, ok := script["js"].([]any); ok {
				for _, file := range jsFiles {
					if text, ok := file.(string); ok && strings.TrimSpace(text) != "" {
						validJS = append(validJS, text)
					}
				}
			}
			references = append(references, validJS...)
			if matches, ok := script["matches"].([]any); ok && len(validJS) > 0 {
				for _, match := range matches {
					if text, ok := match.(string); ok && strings.TrimSpace(text) != "" {
						hasContentScript = true
						break
					}
				}
			}
			if cssFiles, ok := script["css"].([]any); ok {
				for _, file := range cssFiles {
					if text, ok := file.(string); ok && strings.TrimSpace(text) != "" {
						references = append(references, text)
					}
				}
			}
		}
	}
	if !hasContentScript {
		issues = append(issues, "扩展清单缺少有效的 content_scripts 匹配项或脚本："+manifestPath)
	}

	if icons, ok := manifest["icons"].(map[string]any); ok {
		for _, value := range icons {
			if text, ok := value.(string); ok {
				references = append(references, text)
			}
		}
	}
	if resources, ok := manifest["web_accessible_resources"].([]any); ok {
		for _, group := range resources {
			object, ok := group.(map[string]any)
			if !ok {
				continue
			}
			list, ok := object["resources"].([]any)
			if !ok {
				continue
			}
			for _, resource := range list {
				if text, ok := resource.(string); ok && !strings.Contains(text, "*") {
					references = append(references, text)
				}
			}
		}
	}

	root := resolvePath(extensionDir)
	seen := make(map[string]struct{}, len(references))
	for _, reference := range references {
		if _, duplicate := seen[reference]; duplicate {
			continue
		}
		seen[reference] = struct{}{}
		target := reference
		if !filepath.IsAbs(target) {
			target = filepath.Join(extensionDir, reference)
		}
		candidate := resolvePath(target)
		if !isWithinRoot(root, candidate) {
			issues = append(issues, "扩展清单引用了目录外文件："+reference)
			continue
		}
		if info, err := os.Stat(candidate); err != nil || info.IsDir() {
			issues = append(issues, "扩展缺少清单引用文件："+candidate)
		}
	}
	return issues
}

// hostManifestIssues validates one com.sookit.browser.json: name, stdio type,
// allowed_origins pinned to ExtensionOrigin, host executable exists and is the
// layout's expected file.
func hostManifestIssues(manifestPath string, expectedHost string) []string {
	if strings.TrimSpace(manifestPath) == "" {
		return []string{"本机桥接清单路径无效"}
	}
	info, err := os.Stat(manifestPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return []string{"注册清单不存在：" + manifestPath}
		}
		return []string{fmt.Sprintf("本机桥接清单路径无效：%s（%v）", manifestPath, err)}
	}
	if info.IsDir() {
		return []string{"注册清单不存在：" + manifestPath}
	}
	data, err := os.ReadFile(manifestPath)
	if err != nil {
		return []string{fmt.Sprintf("本机桥接清单无法读取：%s（%v）", manifestPath, err)}
	}
	value, err := decodeConfigJSON(data)
	if err != nil {
		return []string{fmt.Sprintf("本机桥接清单无法读取：%s（%v）", manifestPath, err)}
	}
	manifest, ok := value.(map[string]any)
	if !ok {
		return []string{"本机桥接清单格式无效：" + manifestPath}
	}

	issues := make([]string, 0)
	if name, _ := manifest["name"].(string); name != HostName {
		issues = append(issues, "本机桥接清单名称错误："+manifestPath)
	}
	if kind, _ := manifest["type"].(string); kind != "stdio" {
		issues = append(issues, "本机桥接清单通信类型不是 stdio："+manifestPath)
	}
	originsOK := false
	if origins, ok := manifest["allowed_origins"].([]any); ok && len(origins) == 1 {
		if origin, ok := origins[0].(string); ok && origin == ExtensionOrigin {
			originsOK = true
		}
	}
	if !originsOK {
		issues = append(issues, "本机桥接清单 allowed_origins 与固定扩展 ID 不一致："+manifestPath)
	}
	hostPath, ok := manifest["path"].(string)
	if !ok || strings.TrimSpace(hostPath) == "" {
		issues = append(issues, "本机桥接清单缺少 host 程序路径："+manifestPath)
		return issues
	}
	executable := hostPath
	if !filepath.IsAbs(executable) {
		executable = filepath.Join(filepath.Dir(manifestPath), executable)
	}
	if info, err := os.Stat(executable); err != nil || info.IsDir() {
		issues = append(issues, "未找到本机 host 程序："+executable)
	}
	if normalizedPath(executable) != normalizedPath(expectedHost) {
		issues = append(issues, fmt.Sprintf("本机桥接清单 host 程序不是当前布局预期文件：%s（应为 %s）", executable, expectedHost))
	}
	return issues
}

func localComponentIssues(layout Layout) []string {
	issues := extensionManifestIssues(layout.ExtensionDir())
	issues = append(issues, hostManifestIssues(layout.HostManifestPath(), layout.HostExecutablePath())...)
	if !layout.Frozen {
		_, launchIssues := parseSourceLaunchConfig(layout.SourceLaunchPath())
		issues = append(issues, launchIssues...)
	}
	return issues
}

// sourceBridgeRepairable reports whether the local issues of a source layout
// are limited to generated bridge artifacts (host manifest, source launch
// config or native host binary). Extension problems or packaged layouts are
// never repairable this way.
func sourceBridgeRepairable(layout Layout) bool {
	if layout.Frozen {
		return false
	}
	if len(extensionManifestIssues(layout.ExtensionDir())) > 0 {
		return false
	}
	return len(localComponentIssues(layout)) > 0
}

// ProbeHostCapabilities runs <host> --bridge-capabilities (read-only: no
// origin, no IPC, no GUI) with a 3 second timeout and checks the returned
// action list covers every host action.
func ProbeHostCapabilities(hostPath string) []string {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	command := exec.CommandContext(ctx, hostPath, bridgeCapabilitiesFlag)
	command.Stdin = bytes.NewReader(nil)
	hideWindow(command)
	output, runErr := command.Output()
	if runErr != nil && ctx.Err() != nil {
		return []string{"无法验证桥接程序兼容性，需更新桥接：" + runErr.Error()}
	}
	var exitErr *exec.ExitError
	if runErr != nil && !errors.As(runErr, &exitErr) {
		return []string{"无法验证桥接程序兼容性，需更新桥接：" + runErr.Error()}
	}
	message, decodeErr := DecodeMessage(output)
	if decodeErr != nil {
		return []string{"无法验证桥接程序兼容性，需更新桥接：" + decodeErr.Error()}
	}
	generic := []string{"桥接程序过旧或不兼容，缺少当前浏览器动作支持"}
	actions, ok := message["actions"].([]any)
	if !ok {
		return generic
	}
	seen := make(map[string]struct{}, len(actions))
	for _, item := range actions {
		text, isString := item.(string)
		if !isString {
			return generic
		}
		seen[text] = struct{}{}
	}
	for action := range HostActions {
		if _, ok := seen[action]; !ok {
			return generic
		}
	}
	if runErr != nil {
		return generic
	}
	return nil
}

// Diagnose inspects the local extension files, host manifest/executable and
// the Chrome Native Messaging registration (HKCU/HKLM default, 32 and 64-bit
// views). It never writes files, config or the registry. The real registry is
// only read when options.RegistryEntries is nil.
func Diagnose(options DiagnoseOptions) Diagnosis {
	layout := options.Layout
	extensionDir := layout.ExtensionDir()
	expectedManifest := layout.HostManifestPath()
	expectedHost := layout.HostExecutablePath()

	localIssues := localComponentIssues(layout)
	preparable := len(localIssues) > 0 && !layout.Frozen && len(extensionManifestIssues(layout.ExtensionDir())) == 0
	compatibility := make([]string, 0)
	if len(localIssues) == 0 {
		probe := options.ProbeHost
		if probe == nil {
			probe = ProbeHostCapabilities
		}
		compatibility = probe(expectedHost)
	}
	issues := make([]string, 0, len(localIssues)+len(compatibility)+4)
	issues = append(issues, localIssues...)
	issues = append(issues, compatibility...)
	if len(compatibility) > 0 && layout.Frozen {
		issues = append(issues, "请更新或重新安装 Sookit，以恢复匹配的桥接程序")
	}

	entries := options.RegistryEntries
	if entries == nil {
		readEntries, err := ReadRegistryEntries()
		if err != nil {
			entries = nil
			issues = append(issues, "无法读取 Chrome 本机桥接注册项："+err.Error())
		} else {
			entries = readEntries
		}
	}
	if entries == nil {
		entries = []RegistryEntry{}
	}

	for _, entry := range entries {
		if entry.Error != "" {
			issues = append(issues, entry.Error)
		} else if strings.TrimSpace(entry.ManifestPath) == "" {
			issues = append(issues, "Chrome 本机桥接注册项的清单路径无效")
		}
	}

	valid := make([]RegistryEntry, 0, len(entries))
	for _, entry := range entries {
		if entry.Error == "" && strings.TrimSpace(entry.ManifestPath) != "" {
			valid = append(valid, entry)
		}
	}
	currentKey := normalizedPath(expectedManifest)
	registeredCurrent := false
	for _, entry := range valid {
		if normalizedPath(entry.ManifestPath) == currentKey {
			registeredCurrent = true
			break
		}
	}

	hkcuEntries := make([]RegistryEntry, 0)
	hklmEntries := make([]RegistryEntry, 0)
	for _, entry := range valid {
		switch strings.ToUpper(entry.Hive) {
		case "HKCU":
			hkcuEntries = append(hkcuEntries, entry)
		case "HKLM":
			hklmEntries = append(hklmEntries, entry)
		}
	}
	preferred := hkcuEntries
	if len(preferred) == 0 {
		preferred = hklmEntries
	}
	preferredPaths := make(map[string]struct{}, len(preferred))
	for _, entry := range preferred {
		preferredPaths[normalizedPath(entry.ManifestPath)] = struct{}{}
	}

	switch {
	case len(entries) == 0:
		issues = append(issues, "未发现 HKCU/HKLM 的 Chrome 本机桥接注册项")
	case len(valid) == 0:
		hasErrorEntry := false
		for _, entry := range entries {
			if entry.Error != "" {
				hasErrorEntry = true
				break
			}
		}
		if !hasErrorEntry {
			issues = append(issues, "Chrome 本机桥接注册项没有有效的清单路径")
		}
	case len(preferredPaths) > 1:
		parts := make([]string, 0, len(preferred))
		for _, entry := range preferred {
			parts = append(parts, fmt.Sprintf("%s %s → %s", entry.Hive, entry.View, entry.ManifestPath))
		}
		issues = append(issues, "本机桥接注册视图指向不同清单："+strings.Join(parts, "、"))
	case len(preferredPaths) == 1:
		if _, isCurrent := preferredPaths[currentKey]; !isCurrent {
			chosen := preferred[0]
			issues = append(issues, fmt.Sprintf("当前 %s %s 注册项指向其他目录：%s（当前应为 %s）", chosen.Hive, chosen.View, chosen.ManifestPath, expectedManifest))
			if len(hkcuEntries) > 0 && len(hklmEntries) > 0 {
				issues = append(issues, "HKCU 注册项优先于 HKLM，可能遮蔽安装版桥接")
			}
		}
	}

	otherManifests := make(map[string]struct{})
	for _, entry := range preferred {
		if normalizedPath(entry.ManifestPath) != currentKey {
			otherManifests[entry.ManifestPath] = struct{}{}
		}
	}
	others := make([]string, 0, len(otherManifests))
	for path := range otherManifests {
		others = append(others, path)
	}
	sort.SliceStable(others, func(i, j int) bool { return normalizedPath(others[i]) < normalizedPath(others[j]) })
	for _, path := range others {
		issues = append(issues, hostManifestIssues(path, expectedHost)...)
	}

	return Diagnosis{
		OK:                len(issues) == 0,
		CanRepair:         len(issues) > 0 && (len(localIssues) == 0 || preparable) && !(layout.Frozen && len(compatibility) > 0),
		Issues:            issues,
		ExtensionDir:      extensionDir,
		ExpectedManifest:  expectedManifest,
		RegisteredCurrent: registeredCurrent,
	}
}
