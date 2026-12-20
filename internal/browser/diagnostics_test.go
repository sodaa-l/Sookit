package browser

import (
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// testExtensionKey is the pinned public key from the bundled extension
// manifest (browser-extension/manifest.json); its derived ID must equal
// ExtensionID.
const testExtensionKey = "MIIBIjANBgkqhkiG9w0BAQEFAAOCAQ8AMIIBCgKCAQEAhEZOKOMbvbsXbaxifK/h1eGX3pSvrItOU9b1Fj0XXh2Dhu/LwPk/6u9W1tpriYshJog6Q+pr90auLjqzD2V43esKdSuIUjJbMYM2WngvrHtBGW5djhGm0D9ySCH59eJ+20K3hbzL8kxktw6Qr9heLUSEkJ3mVOHl3WYWIxjuaCc72DdoO9vIy5xF9g97M1oVCK60WzOOfv+/OlRcM+pEQdV8sJEuJJLBYJMJXgCGEHBqa45YQwAyq2/pXTrgGP/MEHUWQqDnxytMi28YFF/5VOYz86IVIDtTTIsq4H4Fl5J/flP+j4n46to7LB+9p68Rxq6WxQQJsF6H3fdm14sSXwIDAQAB"

func writeFixtureFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func validExtensionManifest() map[string]any {
	return map[string]any{
		"manifest_version": 3,
		"name":             "Sookit — 视频嗅探与下载",
		"version":          "1.0.0",
		"key":              testExtensionKey,
		"permissions":      []any{"nativeMessaging", "storage"},
		"background":       map[string]any{"service_worker": "background.js"},
		"content_scripts": []any{
			map[string]any{
				"matches": []any{"https://www.youtube.com/*", "https://x.com/*"},
				"js":      []any{"content.js"},
				"css":     []any{"content.css"},
			},
		},
		"icons": map[string]any{"48": "icons/sookit-48.png", "128": "icons/sookit-128.png"},
		"web_accessible_resources": []any{
			map[string]any{
				"resources": []any{"icons/sookit-48.png", "icons/*"},
				"matches":   []any{"https://www.youtube.com/*"},
			},
		},
	}
}

func writeExtensionFixture(t *testing.T, directory string, manifest map[string]any) {
	t.Helper()
	for _, name := range []string{"background.js", "content.js", "content.css", "icons/sookit-48.png", "icons/sookit-128.png"} {
		if _, err := os.Stat(filepath.Join(directory, name)); err == nil {
			continue
		}
		writeFixtureFile(t, filepath.Join(directory, name), "x")
	}
	data, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	writeFixtureFile(t, filepath.Join(directory, "manifest.json"), string(data))
}

func newSourceFixture(t *testing.T) (Layout, string) {
	t.Helper()
	root := t.TempDir()
	layout := Layout{Frozen: false, ProjectRoot: root}
	writeExtensionFixture(t, layout.ExtensionDir(), validExtensionManifest())
	writeFixtureFile(t, layout.HostExecutablePath(), "fake host")
	if err := WriteHostManifest(layout.HostManifestPath(), layout.NewHostManifest()); err != nil {
		t.Fatal(err)
	}
	if err := WriteSourceLaunchConfig(layout.SourceLaunchPath(), SourceLaunchConfig{Command: []string{layout.HostExecutablePath()}, Cwd: root}); err != nil {
		t.Fatal(err)
	}
	return layout, root
}

func newPackagedFixture(t *testing.T) Layout {
	t.Helper()
	root := t.TempDir()
	executable := filepath.Join(root, "Sookit.exe")
	writeFixtureFile(t, executable, "fake Sookit")
	layout := Layout{Frozen: true, Executable: executable}
	writeExtensionFixture(t, layout.ExtensionDir(), validExtensionManifest())
	writeFixtureFile(t, layout.HostExecutablePath(), "fake host")
	manifest := layout.NewHostManifest()
	// The packaged template uses a path relative to the manifest directory.
	manifest.Path = HostExecutableName
	if err := WriteHostManifest(layout.HostManifestPath(), manifest); err != nil {
		t.Fatal(err)
	}
	return layout
}

func hasIssue(issues []string, fragment string) bool {
	for _, issue := range issues {
		if strings.Contains(issue, fragment) {
			return true
		}
	}
	return false
}

func TestLayoutPathsAndManifest(t *testing.T) {
	root := t.TempDir()
	source := Layout{Frozen: false, ProjectRoot: root}
	if got, want := source.ExtensionDir(), filepath.Join(root, "browser-extension"); got != want {
		t.Errorf("source ExtensionDir = %q, want %q", got, want)
	}
	manifestDir := filepath.Join(root, "build", "browser-bridge")
	if got, want := source.HostManifestPath(), filepath.Join(manifestDir, "com.sookit.browser.json"); got != want {
		t.Errorf("source HostManifestPath = %q, want %q", got, want)
	}
	host := filepath.Join(manifestDir, "sookit-native-host", "sookit-native-host.exe")
	if got := source.HostExecutablePath(); got != host {
		t.Errorf("source HostExecutablePath = %q, want %q", got, host)
	}
	if got, want := source.SourceLaunchPath(), filepath.Join(manifestDir, "sookit-native-host", "source-launch.json"); got != want {
		t.Errorf("source SourceLaunchPath = %q, want %q", got, want)
	}
	sourceManifest := source.NewHostManifest()
	if sourceManifest.Name != HostName || sourceManifest.Type != "stdio" || sourceManifest.Path != host ||
		len(sourceManifest.AllowedOrigins) != 1 || sourceManifest.AllowedOrigins[0] != ExtensionOrigin ||
		sourceManifest.Description != SourceManifestDescription {
		t.Errorf("source manifest = %#v", sourceManifest)
	}

	exe := filepath.Join(root, "Sookit.exe")
	packaged := Layout{Frozen: true, Executable: exe}
	if got, want := packaged.ExtensionDir(), filepath.Join(root, "browser-extension"); got != want {
		t.Errorf("packaged ExtensionDir = %q, want %q", got, want)
	}
	if got, want := packaged.HostManifestPath(), filepath.Join(root, "com.sookit.browser.json"); got != want {
		t.Errorf("packaged HostManifestPath = %q, want %q", got, want)
	}
	if got, want := packaged.HostExecutablePath(), filepath.Join(root, "sookit-native-host.exe"); got != want {
		t.Errorf("packaged HostExecutablePath = %q, want %q", got, want)
	}
	packagedManifest := packaged.NewHostManifest()
	if packagedManifest.Path != packaged.HostExecutablePath() || packagedManifest.Name != HostName ||
		packagedManifest.Type != "stdio" || len(packagedManifest.AllowedOrigins) != 1 ||
		packagedManifest.AllowedOrigins[0] != ExtensionOrigin || packagedManifest.Description != PackagedManifestDescription {
		t.Errorf("packaged manifest = %#v", packagedManifest)
	}
}

func TestExtensionIDDerivesFromPinnedKey(t *testing.T) {
	if got := extensionIDFromPublicKey(testExtensionKey); got != ExtensionID {
		t.Fatalf("derived extension ID = %q, want %q", got, ExtensionID)
	}
	for _, bad := range []string{"", "!!!!", "aGVsbG8=", testExtensionKey + "\n"} {
		if got := extensionIDFromPublicKey(bad); got == ExtensionID {
			t.Errorf("invalid key %q produced the pinned ID", bad)
		}
	}
}

func TestExtensionManifestIssues(t *testing.T) {
	// Healthy fixture has no issues.
	good := filepath.Join(t.TempDir(), "browser-extension")
	writeExtensionFixture(t, good, validExtensionManifest())
	if issues := extensionManifestIssues(good); len(issues) != 0 {
		t.Fatalf("healthy extension issues = %v", issues)
	}
	// Missing directory.
	if issues := extensionManifestIssues(filepath.Join(t.TempDir(), "missing")); !hasIssue(issues, "未找到扩展目录") {
		t.Errorf("missing dir issues = %v", issues)
	}

	type testCase struct {
		name     string
		mutate   func(*testing.T, string, map[string]any)
		fragment string
	}
	cases := []testCase{
		{"missing manifest file", func(t *testing.T, dir string, m map[string]any) {
			if err := os.Remove(filepath.Join(dir, "manifest.json")); err != nil {
				t.Fatal(err)
			}
		}, "缺少扩展清单"},
		{"invalid json", func(t *testing.T, dir string, m map[string]any) {
			writeFixtureFile(t, filepath.Join(dir, "manifest.json"), "{not json")
		}, "扩展清单无法读取"},
		{"non-object json", func(t *testing.T, dir string, m map[string]any) {
			writeFixtureFile(t, filepath.Join(dir, "manifest.json"), "[]")
		}, "扩展清单格式无效"},
		{"manifest v2", func(t *testing.T, dir string, m map[string]any) {
			m["manifest_version"] = 2
			writeExtensionFixture(t, dir, m)
		}, "不是 Manifest V3"},
		{"wrong key", func(t *testing.T, dir string, m map[string]any) {
			m["key"] = "aGVsbG8="
			writeExtensionFixture(t, dir, m)
		}, "固定 ID 不匹配"},
		{"missing nativeMessaging permission", func(t *testing.T, dir string, m map[string]any) {
			m["permissions"] = []any{"storage"}
			writeExtensionFixture(t, dir, m)
		}, "缺少 nativeMessaging 权限"},
		{"missing service worker", func(t *testing.T, dir string, m map[string]any) {
			delete(m, "background")
			writeExtensionFixture(t, dir, m)
		}, "缺少 background.service_worker"},
		{"missing content scripts", func(t *testing.T, dir string, m map[string]any) {
			delete(m, "content_scripts")
			writeExtensionFixture(t, dir, m)
		}, "缺少有效的 content_scripts"},
		{"content script without matches", func(t *testing.T, dir string, m map[string]any) {
			scripts := m["content_scripts"].([]any)
			delete(scripts[0].(map[string]any), "matches")
			writeExtensionFixture(t, dir, m)
		}, "缺少有效的 content_scripts"},
		{"missing referenced file", func(t *testing.T, dir string, m map[string]any) {
			writeExtensionFixture(t, dir, m)
			if err := os.Remove(filepath.Join(dir, "icons", "sookit-128.png")); err != nil {
				t.Fatal(err)
			}
		}, "扩展缺少清单引用文件"},
		{"absolute reference outside directory", func(t *testing.T, dir string, m map[string]any) {
			outside := filepath.Join(t.TempDir(), "outside.js")
			writeFixtureFile(t, outside, "x")
			scripts := m["content_scripts"].([]any)
			scripts[0].(map[string]any)["js"] = []any{outside}
			writeExtensionFixture(t, dir, m)
		}, "扩展清单引用了目录外文件"},
		{"relative escaping reference", func(t *testing.T, dir string, m map[string]any) {
			parentFile := filepath.Join(filepath.Dir(dir), "escape-"+filepath.Base(dir)+".js")
			writeFixtureFile(t, parentFile, "x")
			t.Cleanup(func() { _ = os.Remove(parentFile) })
			scripts := m["content_scripts"].([]any)
			scripts[0].(map[string]any)["js"] = []any{"../" + filepath.Base(parentFile)}
			writeExtensionFixture(t, dir, m)
		}, "扩展清单引用了目录外文件"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			dir := filepath.Join(t.TempDir(), "browser-extension")
			writeExtensionFixture(t, dir, validExtensionManifest())
			c.mutate(t, dir, validExtensionManifest())
			issues := extensionManifestIssues(dir)
			if !hasIssue(issues, c.fragment) {
				t.Errorf("issues = %v; want fragment %q", issues, c.fragment)
			}
		})
	}
}

// makeDirectoryAlias creates a directory symlink (or an unprivileged Windows
// junction) so path-normalization tests exercise the same alias shape as
// GitHub-hosted Windows runners.
func makeDirectoryAlias(t *testing.T, target, alias string) {
	t.Helper()
	if err := os.Symlink(target, alias); err == nil {
		return
	}
	if runtime.GOOS == "windows" {
		if out, err := exec.Command("cmd.exe", "/c", "mklink", "/J", alias, target).CombinedOutput(); err == nil {
			return
		} else {
			t.Skipf("cannot create directory alias: %v (%s)", err, out)
		}
	}
	t.Skip("cannot create directory symlink on this platform")
}

func TestExtensionManifestMissingReferenceThroughSymlinkedRoot(t *testing.T) {
	realRoot := t.TempDir()
	realExtension := filepath.Join(realRoot, "browser-extension")
	writeExtensionFixture(t, realExtension, validExtensionManifest())
	if err := os.Remove(filepath.Join(realExtension, "icons", "sookit-128.png")); err != nil {
		t.Fatal(err)
	}
	aliasRoot := filepath.Join(t.TempDir(), "alias")
	makeDirectoryAlias(t, realRoot, aliasRoot)

	issues := extensionManifestIssues(filepath.Join(aliasRoot, "browser-extension"))
	if !hasIssue(issues, "扩展缺少清单引用文件") {
		t.Errorf("issues = %v; want missing referenced file", issues)
	}
	if hasIssue(issues, "扩展清单引用了目录外文件") {
		t.Errorf("missing file was misclassified as outside extension directory: %v", issues)
	}
}

func TestHostManifestIssues(t *testing.T) {
	layout, _ := newSourceFixture(t)
	manifestPath := layout.HostManifestPath()
	expected := layout.HostExecutablePath()
	if issues := hostManifestIssues(manifestPath, expected); len(issues) != 0 {
		t.Fatalf("healthy source host manifest issues = %v", issues)
	}
	if issues := hostManifestIssues("", expected); !hasIssue(issues, "本机桥接清单路径无效") {
		t.Errorf("empty path issues = %v", issues)
	}
	if issues := hostManifestIssues(filepath.Join(t.TempDir(), "missing.json"), expected); !hasIssue(issues, "注册清单不存在") {
		t.Errorf("missing manifest issues = %v", issues)
	}

	rewrite := func(mutate func(map[string]any)) {
		t.Helper()
		data, err := os.ReadFile(manifestPath)
		if err != nil {
			t.Fatal(err)
		}
		var object map[string]any
		if err := json.Unmarshal(data, &object); err != nil {
			t.Fatal(err)
		}
		mutate(object)
		encoded, _ := json.MarshalIndent(object, "", "  ")
		writeFixtureFile(t, manifestPath, string(encoded))
		// Restore the healthy manifest after the assertion helper returns.
	}
	restore := func() {
		if err := WriteHostManifest(manifestPath, layout.NewHostManifest()); err != nil {
			t.Fatal(err)
		}
	}
	cases := []struct {
		name     string
		mutate   func(map[string]any)
		fragment string
	}{
		{"wrong name", func(m map[string]any) { m["name"] = "com.evil" }, "本机桥接清单名称错误"},
		{"wrong type", func(m map[string]any) { m["type"] = "websocket" }, "不是 stdio"},
		{"wrong origin", func(m map[string]any) { m["allowed_origins"] = []any{"chrome-extension://wrong/"} }, "allowed_origins 与固定扩展 ID 不一致"},
		{"extra origin", func(m map[string]any) { m["allowed_origins"] = []any{ExtensionOrigin, "https://evil.test"} }, "allowed_origins 与固定扩展 ID 不一致"},
		{"missing path", func(m map[string]any) { delete(m, "path") }, "缺少 host 程序路径"},
		{"missing host executable", func(m map[string]any) { m["path"] = filepath.Join(t.TempDir(), "missing-host.exe") }, "未找到本机 host 程序"},
		{"other host executable", func(m map[string]any) {
			other := filepath.Join(filepath.Dir(expected), "other-host.exe")
			writeFixtureFile(t, other, "fake")
			m["path"] = other
		}, "不是当前布局预期文件"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			rewrite(c.mutate)
			issues := hostManifestIssues(manifestPath, expected)
			restore()
			if !hasIssue(issues, c.fragment) {
				t.Errorf("issues = %v; want fragment %q", issues, c.fragment)
			}
		})
	}
}

func TestDiagnoseHealthyLayouts(t *testing.T) {
	probe := func(hostPath string) []string {
		if !strings.HasSuffix(hostPath, HostExecutableName) {
			t.Errorf("probe host path = %q", hostPath)
		}
		return nil
	}
	for _, kind := range []string{"source", "packaged"} {
		t.Run(kind, func(t *testing.T) {
			var layout Layout
			var root string
			if kind == "source" {
				layout, root = newSourceFixture(t)
			} else {
				layout = newPackagedFixture(t)
				root = filepath.Dir(layout.Executable)
			}
			entries := []RegistryEntry{{Hive: "HKCU", View: "默认视图", ManifestPath: layout.HostManifestPath()}}
			diagnosis := Diagnose(DiagnoseOptions{Layout: layout, RegistryEntries: entries, ProbeHost: probe})
			if !diagnosis.OK || diagnosis.CanRepair || diagnosis.RegisteredCurrent == false || len(diagnosis.Issues) != 0 {
				t.Fatalf("healthy diagnosis = %#v", diagnosis)
			}
			if diagnosis.ExtensionDir != filepath.Join(root, "browser-extension") || diagnosis.ExpectedManifest != layout.HostManifestPath() {
				t.Fatalf("diagnosis paths = %#v", diagnosis)
			}
			// Registered path matching ignores case on Windows.
			if kind == "source" {
				upper := strings.ToUpper(layout.HostManifestPath())
				upperDiagnosis := Diagnose(DiagnoseOptions{Layout: layout, RegistryEntries: []RegistryEntry{{Hive: "HKCU", View: "默认视图", ManifestPath: upper}}, ProbeHost: probe})
				if !upperDiagnosis.OK || !upperDiagnosis.RegisteredCurrent {
					t.Fatalf("case-insensitive registration diagnosis = %#v", upperDiagnosis)
				}
			}
		})
	}
}

func TestDiagnoseSkipsProbeOnLocalIssues(t *testing.T) {
	layout, _ := newSourceFixture(t)
	// Break a referenced file and the source launch config.
	if err := os.Remove(filepath.Join(layout.ExtensionDir(), "content.js")); err != nil {
		t.Fatal(err)
	}
	writeFixtureFile(t, layout.SourceLaunchPath(), "{broken")
	probeCalled := false
	diagnosis := Diagnose(DiagnoseOptions{
		Layout:          layout,
		RegistryEntries: []RegistryEntry{{Hive: "HKCU", View: "默认视图", ManifestPath: layout.HostManifestPath()}},
		ProbeHost:       func(string) []string { probeCalled = true; return nil },
	})
	if probeCalled {
		t.Fatal("ProbeHost called although local components are broken")
	}
	if diagnosis.OK || diagnosis.CanRepair {
		t.Fatalf("broken diagnosis = %#v", diagnosis)
	}
	if !hasIssue(diagnosis.Issues, "扩展缺少清单引用文件") || !hasIssue(diagnosis.Issues, "源码启动配置无法读取") {
		t.Fatalf("issues = %v", diagnosis.Issues)
	}
	if !diagnosis.RegisteredCurrent {
		t.Fatal("registration pointer is still current although files are broken")
	}
}

func TestDiagnoseRegistryEntries(t *testing.T) {
	layout, _ := newSourceFixture(t)
	current := layout.HostManifestPath()
	noProbe := func(string) []string { return nil }

	// No registrations at all.
	diagnosis := Diagnose(DiagnoseOptions{Layout: layout, RegistryEntries: []RegistryEntry{}, ProbeHost: noProbe})
	if diagnosis.OK || diagnosis.RegisteredCurrent || !diagnosis.CanRepair || !hasIssue(diagnosis.Issues, "未发现 HKCU/HKLM 的 Chrome 本机桥接注册项") {
		t.Fatalf("no-registration diagnosis = %#v", diagnosis)
	}
	// Malformed entry error is surfaced verbatim.
	diagnosis = Diagnose(DiagnoseOptions{Layout: layout, RegistryEntries: []RegistryEntry{{Hive: "HKCU", View: "默认视图", Error: "HKCU 默认视图 注册项缺少清单路径"}}, ProbeHost: noProbe})
	if diagnosis.OK || !hasIssue(diagnosis.Issues, "注册项缺少清单路径") {
		t.Fatalf("malformed-entry diagnosis = %#v", diagnosis)
	}
	// An entry whose manifest path is blank is not a read error; the generic
	// "no valid manifest path" issue is added for it.
	diagnosis = Diagnose(DiagnoseOptions{Layout: layout, RegistryEntries: []RegistryEntry{{Hive: "HKCU", View: "默认视图", ManifestPath: "   "}}, ProbeHost: noProbe})
	if diagnosis.OK || !hasIssue(diagnosis.Issues, "Chrome 本机桥接注册项的清单路径无效") || !hasIssue(diagnosis.Issues, "没有有效的清单路径") {
		t.Fatalf("blank-path diagnosis = %#v", diagnosis)
	}
	// HKLM-only registration pointing at the current manifest is healthy.
	diagnosis = Diagnose(DiagnoseOptions{Layout: layout, RegistryEntries: []RegistryEntry{{Hive: "HKLM", View: "64 位视图", ManifestPath: current}}, ProbeHost: noProbe})
	if !diagnosis.OK || !diagnosis.RegisteredCurrent {
		t.Fatalf("HKLM-only diagnosis = %#v", diagnosis)
	}

	// Another directory's manifest: HKCU shadows an HKLM entry pointing at ours.
	otherDir := filepath.Join(t.TempDir(), "other-install")
	otherManifest := filepath.Join(otherDir, HostName+".json")
	writeFixtureFile(t, filepath.Join(otherDir, HostExecutableName), "other host")
	// This other-directory manifest is otherwise valid and points at the current
	// layout's expected host executable, so only the directory mismatch is reported.
	if err := WriteHostManifest(otherManifest, NewHostManifest(layout.HostExecutablePath(), PackagedManifestDescription)); err != nil {
		t.Fatal(err)
	}
	entries := []RegistryEntry{
		{Hive: "HKCU", View: "默认视图", ManifestPath: otherManifest},
		{Hive: "HKLM", View: "默认视图", ManifestPath: current},
	}
	diagnosis = Diagnose(DiagnoseOptions{Layout: layout, RegistryEntries: entries, ProbeHost: noProbe})
	if diagnosis.OK || !diagnosis.RegisteredCurrent || !diagnosis.CanRepair {
		t.Fatalf("shadowed diagnosis = %#v", diagnosis)
	}
	if !hasIssue(diagnosis.Issues, "当前 HKCU 默认视图 注册项指向其他目录") || !hasIssue(diagnosis.Issues, "HKCU 注册项优先于 HKLM，可能遮蔽安装版桥接") {
		t.Fatalf("shadowed issues = %v", diagnosis.Issues)
	}
	// The other manifest is valid and points at the expected host, so it adds no
	// host-manifest issue beyond the "wrong directory" ones.
	for _, issue := range diagnosis.Issues {
		if strings.Contains(issue, "清单") && !strings.Contains(issue, "指向其他目录") {
			t.Errorf("unexpected other-manifest issue: %q", issue)
		}
	}

	// Multiple preferred entries pointing at different manifests.
	entries = []RegistryEntry{
		{Hive: "HKCU", View: "默认视图", ManifestPath: otherManifest},
		{Hive: "HKCU", View: "32 位视图", ManifestPath: current},
	}
	diagnosis = Diagnose(DiagnoseOptions{Layout: layout, RegistryEntries: entries, ProbeHost: noProbe})
	if !hasIssue(diagnosis.Issues, "本机桥接注册视图指向不同清单：HKCU 默认视图 → "+otherManifest+"、HKCU 32 位视图 → "+current) {
		t.Fatalf("split-view issues = %v", diagnosis.Issues)
	}
	if !diagnosis.RegisteredCurrent || diagnosis.OK {
		t.Fatalf("split-view diagnosis = %#v", diagnosis)
	}

	// A stale other manifest is checked too and reports its own problem.
	entries = []RegistryEntry{{Hive: "HKCU", View: "默认视图", ManifestPath: filepath.Join(t.TempDir(), "gone", HostName+".json")}}
	diagnosis = Diagnose(DiagnoseOptions{Layout: layout, RegistryEntries: entries, ProbeHost: noProbe})
	if diagnosis.OK || diagnosis.RegisteredCurrent || !hasIssue(diagnosis.Issues, "当前 HKCU 默认视图 注册项指向其他目录") || !hasIssue(diagnosis.Issues, "注册清单不存在") {
		t.Fatalf("stale-other diagnosis = %#v", diagnosis)
	}
}

func TestDiagnoseCapabilityIssues(t *testing.T) {
	compat := []string{"桥接程序过旧或不兼容，缺少当前浏览器动作支持"}
	source, _ := newSourceFixture(t)
	diagnosis := Diagnose(DiagnoseOptions{
		Layout:          source,
		RegistryEntries: []RegistryEntry{{Hive: "HKCU", View: "默认视图", ManifestPath: source.HostManifestPath()}},
		ProbeHost:       func(string) []string { return compat },
	})
	if diagnosis.OK || !diagnosis.CanRepair || !hasIssue(diagnosis.Issues, compat[0]) {
		t.Fatalf("source compat diagnosis = %#v", diagnosis)
	}
	if hasIssue(diagnosis.Issues, "重新安装") {
		t.Fatalf("source diagnosis must not ask for reinstall: %v", diagnosis.Issues)
	}
	packaged := newPackagedFixture(t)
	diagnosis = Diagnose(DiagnoseOptions{
		Layout:          packaged,
		RegistryEntries: []RegistryEntry{{Hive: "HKCU", View: "默认视图", ManifestPath: packaged.HostManifestPath()}},
		ProbeHost:       func(string) []string { return compat },
	})
	if diagnosis.OK || diagnosis.CanRepair || !hasIssue(diagnosis.Issues, compat[0]) || !hasIssue(diagnosis.Issues, "请更新或重新安装 Sookit，以恢复匹配的桥接程序") {
		t.Fatalf("packaged compat diagnosis = %#v", diagnosis)
	}
}

func TestRepairRebuildsOutdatedSourceHostBeforeWriting(t *testing.T) {
	layout, root := newSourceFixture(t)
	probeCalls := 0
	stale := true
	probe := func(string) []string {
		probeCalls++
		if stale {
			return []string{"桥接程序过旧"}
		}
		return nil
	}
	rebuildCalls := 0
	writeCalls := 0
	var written string
	err := Repair(RepairOptions{
		Layout:    layout,
		ProbeHost: probe,
		RebuildSource: func(projectRoot string) error {
			rebuildCalls++
			if projectRoot != root {
				t.Errorf("rebuild root = %q, want %q", projectRoot, root)
			}
			if writeCalls != 0 {
				t.Error("registry written before rebuild finished")
			}
			stale = false
			return nil
		},
		WriteRegistry: func(manifestPath string) error {
			writeCalls++
			written = manifestPath
			return nil
		},
	})
	if err != nil {
		t.Fatalf("Repair: %v", err)
	}
	if rebuildCalls != 1 || probeCalls != 2 || writeCalls != 1 || written != layout.HostManifestPath() {
		t.Fatalf("calls: rebuild=%d probe=%d write=%d written=%q", rebuildCalls, probeCalls, writeCalls, written)
	}
}

func TestRepairFailuresNeverWriteRegistry(t *testing.T) {
	layout, root := newSourceFixture(t)
	_ = root
	compat := func(string) []string { return []string{"桥接程序过旧"} }
	noWrite := func(string) error {
		t.Error("WriteRegistry called on a failing repair")
		return nil
	}
	// Rebuild error propagates.
	boom := errors.New("构建失败")
	err := Repair(RepairOptions{Layout: layout, ProbeHost: compat, RebuildSource: func(string) error { return boom }, WriteRegistry: noWrite})
	if !errors.Is(err, boom) {
		t.Fatalf("rebuild error = %v", err)
	}
	// Rebuild "succeeds" but the host still reports outdated.
	err = Repair(RepairOptions{Layout: layout, ProbeHost: compat, RebuildSource: func(string) error { return nil }, WriteRegistry: noWrite})
	if err == nil || !strings.Contains(err.Error(), "重建后桥接校验失败") || !strings.Contains(err.Error(), "桥接程序过旧") {
		t.Fatalf("still-outdated error = %v", err)
	}
	// Packaged host outdated: no rebuild, no registry write, ask for reinstall.
	packaged := newPackagedFixture(t)
	err = Repair(RepairOptions{
		Layout:        packaged,
		ProbeHost:     compat,
		RebuildSource: func(string) error { t.Error("packaged repair rebuilt the host"); return nil },
		WriteRegistry: noWrite,
	})
	if err == nil || !strings.Contains(err.Error(), "重新安装") {
		t.Fatalf("packaged stale error = %v", err)
	}
	// Local component damage blocks repair and probing.
	if err := os.Remove(filepath.Join(layout.ExtensionDir(), "content.css")); err != nil {
		t.Fatal(err)
	}
	probeCalled := false
	err = Repair(RepairOptions{
		Layout:        layout,
		ProbeHost:     func(string) []string { probeCalled = true; return nil },
		WriteRegistry: noWrite,
	})
	if err == nil || !strings.Contains(err.Error(), "当前组件文件不完整，无法修复注册") || !strings.Contains(err.Error(), "content.css") {
		t.Fatalf("local damage error = %v", err)
	}
	if probeCalled {
		t.Fatal("probe ran for damaged local components")
	}
}

func TestRepairHealthyWritesExpectedManifestAndPropagatesWriteError(t *testing.T) {
	layout, _ := newSourceFixture(t)
	var written string
	if err := Repair(RepairOptions{
		Layout:        layout,
		ProbeHost:     func(string) []string { return nil },
		RebuildSource: func(string) error { t.Error("healthy host must not be rebuilt"); return nil },
		WriteRegistry: func(path string) error { written = path; return nil },
	}); err != nil {
		t.Fatal(err)
	}
	if written != layout.HostManifestPath() {
		t.Fatalf("written = %q, want %q", written, layout.HostManifestPath())
	}
	denied := errors.New("拒绝写入")
	err := Repair(RepairOptions{
		Layout:        layout,
		ProbeHost:     func(string) []string { return nil },
		WriteRegistry: func(string) error { return denied },
	})
	if !errors.Is(err, denied) || !strings.Contains(err.Error(), "无法写入 Chrome 本机桥接注册项") {
		t.Fatalf("write error = %v", err)
	}
}

func TestHostManifestWritersValidate(t *testing.T) {
	path := filepath.Join(t.TempDir(), "nested", HostName+".json")
	if err := WriteHostManifest(path, HostManifest{Name: "bad"}); err == nil {
		t.Fatal("WriteHostManifest accepted a wrong name")
	}
	want := NewHostManifest("C:/Sookit/sookit-native-host.exe", SourceManifestDescription)
	if err := WriteHostManifest(path, want); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var object map[string]any
	if err := json.Unmarshal(data, &object); err != nil {
		t.Fatal(err)
	}
	if object["name"] != HostName || object["type"] != "stdio" || object["path"] != want.Path {
		t.Fatalf("written manifest = %#v", object)
	}
	origins, _ := object["allowed_origins"].([]any)
	if len(origins) != 1 || origins[0] != ExtensionOrigin {
		t.Fatalf("written allowed_origins = %#v", object["allowed_origins"])
	}
	if err := WriteSourceLaunchConfig(filepath.Join(t.TempDir(), "source-launch.json"), SourceLaunchConfig{}); err == nil {
		t.Fatal("WriteSourceLaunchConfig accepted an empty command")
	}
}

func TestProbeMissingHostReportsIncompatible(t *testing.T) {
	issues := ProbeHostCapabilities(filepath.Join(t.TempDir(), "does-not-exist.exe"))
	if len(issues) == 0 || !strings.Contains(issues[0], "无法验证桥接程序兼容性") {
		t.Fatalf("missing host probe = %v", issues)
	}
}
