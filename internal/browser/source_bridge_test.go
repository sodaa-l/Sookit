package browser

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestPrepareSourceBridgeWritesArtifactsAndLaunchConfig(t *testing.T) {
	root := t.TempDir()
	layout := Layout{Frozen: false, ProjectRoot: root}
	writeExtensionFixture(t, layout.ExtensionDir(), validExtensionManifest())
	fakeGo := filepath.Join(root, "tools", "go.exe")
	writeFixtureFile(t, fakeGo, "go")
	var builtRoot, builtGo string
	err := prepareSourceBridge(layout, PrepareSourceBridgeOptions{
		LookGo: func() (string, error) { return fakeGo, nil },
		BuildHost: func(projectRoot, goExecutable string) error {
			builtRoot, builtGo = projectRoot, goExecutable
			writeFixtureFile(t, layout.HostExecutablePath(), "fake host")
			return nil
		},
	})
	if err != nil {
		t.Fatalf("prepareSourceBridge: %v", err)
	}
	if builtRoot != root {
		t.Errorf("build root = %q, want %q", builtRoot, root)
	}
	wantGo, _ := filepath.Abs(fakeGo)
	if builtGo != wantGo {
		t.Errorf("build go = %q, want %q", builtGo, wantGo)
	}

	manifestData, err := os.ReadFile(layout.HostManifestPath())
	if err != nil {
		t.Fatal(err)
	}
	var manifest HostManifest
	if err := json.Unmarshal(manifestData, &manifest); err != nil {
		t.Fatal(err)
	}
	if manifest.Name != HostName || manifest.Type != "stdio" || manifest.Path != layout.HostExecutablePath() ||
		manifest.Description != SourceManifestDescription || len(manifest.AllowedOrigins) != 1 || manifest.AllowedOrigins[0] != ExtensionOrigin {
		t.Fatalf("written manifest = %#v", manifest)
	}

	launchData, err := os.ReadFile(layout.SourceLaunchPath())
	if err != nil {
		t.Fatal(err)
	}
	var launch SourceLaunchConfig
	if err := json.Unmarshal(launchData, &launch); err != nil {
		t.Fatal(err)
	}
	if want := []string{wantGo, "run", ".", "--silent"}; !reflect.DeepEqual(launch.Command, want) {
		t.Errorf("launch command = %#v, want %#v", launch.Command, want)
	}
	if launch.Cwd != root {
		t.Errorf("launch cwd = %q, want %q", launch.Cwd, root)
	}

	probeCalls := 0
	diagnosis := Diagnose(DiagnoseOptions{
		Layout:          layout,
		RegistryEntries: []RegistryEntry{{Hive: "HKCU", View: "默认视图", ManifestPath: layout.HostManifestPath()}},
		ProbeHost:       func(string) []string { probeCalls++; return nil },
	})
	if !diagnosis.OK || diagnosis.CanRepair || probeCalls != 1 {
		t.Fatalf("prepared diagnosis = %#v (probe calls %d)", diagnosis, probeCalls)
	}

	if _, err := os.Stat(layout.HostManifestPath()); err != nil {
		t.Fatal(err)
	}

	// The launch command resolves to an existing absolute go executable and cwd.
	if _, issues := parseSourceLaunchConfig(layout.SourceLaunchPath()); len(issues) != 0 {
		t.Fatalf("launch config issues = %v", issues)
	}
}

func TestPrepareSourceBridgeFailuresDoNotWriteMetadata(t *testing.T) {
	t.Run("packaged layout", func(t *testing.T) {
		root := t.TempDir()
		layout := Layout{Frozen: true, Executable: filepath.Join(root, "Sookit.exe")}
		err := prepareSourceBridge(layout, PrepareSourceBridgeOptions{
			LookGo:    func() (string, error) { t.Error("packaged layout looked up go"); return "go", nil },
			BuildHost: func(string, string) error { t.Error("packaged layout built host"); return nil },
		})
		if err == nil || !strings.Contains(err.Error(), "仅源码布局") {
			t.Fatalf("packaged prepare error = %v", err)
		}
	})
	t.Run("go missing", func(t *testing.T) {
		layout := Layout{ProjectRoot: t.TempDir()}
		err := prepareSourceBridge(layout, PrepareSourceBridgeOptions{
			LookGo:    func() (string, error) { return "", errors.New("go not found") },
			BuildHost: func(string, string) error { t.Error("built host without go"); return nil },
		})
		if err == nil || !strings.Contains(err.Error(), "未找到 Go 工具链") || !strings.Contains(err.Error(), "go not found") {
			t.Fatalf("missing go error = %v", err)
		}
		assertNoSourceBridgeMetadata(t, layout)
	})
	t.Run("build error", func(t *testing.T) {
		layout := Layout{ProjectRoot: t.TempDir()}
		boom := errors.New("构建失败")
		err := prepareSourceBridge(layout, PrepareSourceBridgeOptions{
			LookGo:    func() (string, error) { return filepath.Join(layout.ProjectRootDir(), "go.exe"), nil },
			BuildHost: func(string, string) error { return boom },
		})
		if !errors.Is(err, boom) {
			t.Fatalf("build error = %v", err)
		}
		assertNoSourceBridgeMetadata(t, layout)
	})
	t.Run("host output missing", func(t *testing.T) {
		layout := Layout{ProjectRoot: t.TempDir()}
		err := prepareSourceBridge(layout, PrepareSourceBridgeOptions{
			LookGo:    func() (string, error) { return filepath.Join(layout.ProjectRootDir(), "go.exe"), nil },
			BuildHost: func(string, string) error { return nil },
		})
		if err == nil || !strings.Contains(err.Error(), "重建桥接后未找到宿主程序") {
			t.Fatalf("missing host output error = %v", err)
		}
		assertNoSourceBridgeMetadata(t, layout)
	})
}

func assertNoSourceBridgeMetadata(t *testing.T, layout Layout) {
	t.Helper()
	for _, path := range []string{layout.HostManifestPath(), layout.SourceLaunchPath()} {
		if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("metadata %s exists after failed prepare (stat err %v)", path, err)
		}
	}
}

func TestBuildSourceHostUsesProjectRootArgument(t *testing.T) {
	root := t.TempDir()
	writeFixtureFile(t, filepath.Join(root, "go.mod"), "module fake\n")
	fakeGo := filepath.Join(root, "no-such-go.exe")
	err := buildSourceHost(root, fakeGo)
	if err == nil {
		t.Fatal("buildSourceHost succeeded with a missing go executable")
	}
	if strings.Contains(err.Error(), "缺少 Go 模块文件") {
		t.Fatalf("buildSourceHost checked go.mod under the wrong argument: %v", err)
	}
}

func TestDiagnoseSourceGeneratedArtifactsRepairable(t *testing.T) {
	root := t.TempDir()
	layout := Layout{ProjectRoot: root}
	writeExtensionFixture(t, layout.ExtensionDir(), validExtensionManifest())
	probeCalled := false
	diagnosis := Diagnose(DiagnoseOptions{
		Layout: layout,
		RegistryEntries: []RegistryEntry{
			{Hive: "HKCU", View: "默认视图", ManifestPath: layout.HostManifestPath()},
		},
		ProbeHost: func(string) []string { probeCalled = true; return nil },
	})
	if diagnosis.OK || !diagnosis.CanRepair {
		t.Fatalf("missing source bridge diagnosis = %#v", diagnosis)
	}
	if probeCalled {
		t.Fatal("probe must be skipped while generated bridge artifacts are missing")
	}
	if !hasIssue(diagnosis.Issues, "注册清单不存在") || !hasIssue(diagnosis.Issues, "缺少源码启动配置") {
		t.Fatalf("missing source bridge issues = %v", diagnosis.Issues)
	}

	// Corrupt generated artifacts are regenerated by the same repair path.
	writeFixtureFile(t, layout.HostExecutablePath(), "fake host")
	writeFixtureFile(t, layout.HostManifestPath(), "{broken")
	writeFixtureFile(t, layout.SourceLaunchPath(), "{broken")
	diagnosis = Diagnose(DiagnoseOptions{
		Layout: layout,
		RegistryEntries: []RegistryEntry{
			{Hive: "HKCU", View: "默认视图", ManifestPath: layout.HostManifestPath()},
		},
		ProbeHost: func(string) []string { probeCalled = true; return nil },
	})
	if diagnosis.OK || !diagnosis.CanRepair {
		t.Fatalf("corrupt generated source bridge diagnosis = %#v", diagnosis)
	}

	// A damaged extension is never auto-prepared from source.
	brokenRoot := t.TempDir()
	broken := Layout{ProjectRoot: brokenRoot}
	writeExtensionFixture(t, broken.ExtensionDir(), validExtensionManifest())
	if err := os.Remove(filepath.Join(broken.ExtensionDir(), "content.js")); err != nil {
		t.Fatal(err)
	}
	diagnosis = Diagnose(DiagnoseOptions{
		Layout:          broken,
		RegistryEntries: []RegistryEntry{{Hive: "HKCU", View: "默认视图", ManifestPath: broken.HostManifestPath()}},
		ProbeHost:       func(string) []string { probeCalled = true; return nil },
	})
	if diagnosis.OK || diagnosis.CanRepair || !hasIssue(diagnosis.Issues, "扩展缺少清单引用文件") {
		t.Fatalf("damaged extension diagnosis = %#v", diagnosis)
	}

	// Packaged layouts keep the old rule: missing components require reinstall.
	packagedRoot := t.TempDir()
	packaged := Layout{Frozen: true, Executable: filepath.Join(packagedRoot, "Sookit.exe")}
	writeExtensionFixture(t, packaged.ExtensionDir(), validExtensionManifest())
	diagnosis = Diagnose(DiagnoseOptions{
		Layout:          packaged,
		RegistryEntries: []RegistryEntry{},
		ProbeHost:       func(string) []string { return nil },
	})
	if diagnosis.OK || diagnosis.CanRepair || !hasIssue(diagnosis.Issues, "注册清单不存在") {
		t.Fatalf("packaged missing artifacts diagnosis = %#v", diagnosis)
	}
}

func TestRepairPreparesMissingSourceBridgeBeforeRegistering(t *testing.T) {
	root := t.TempDir()
	layout := Layout{ProjectRoot: root}
	writeExtensionFixture(t, layout.ExtensionDir(), validExtensionManifest())
	fakeGo := filepath.Join(root, "tools", "go.exe")
	writeFixtureFile(t, fakeGo, "go")
	events := make([]string, 0, 4)
	var preparedLayout Layout
	var probedPath, writtenPath string
	err := Repair(RepairOptions{
		Layout: layout,
		PrepareSource: func(l Layout) error {
			events = append(events, "prepare")
			preparedLayout = l
			return prepareSourceBridge(l, PrepareSourceBridgeOptions{
				LookGo: func() (string, error) { return fakeGo, nil },
				BuildHost: func(string, string) error {
					events = append(events, "build")
					writeFixtureFile(t, l.HostExecutablePath(), "fake host")
					return nil
				},
			})
		},
		ProbeHost: func(hostPath string) []string {
			events = append(events, "probe")
			probedPath = hostPath
			return nil
		},
		WriteRegistry: func(path string) error {
			events = append(events, "write")
			writtenPath = path
			return nil
		},
	})
	if err != nil {
		t.Fatalf("Repair: %v", err)
	}
	if want := []string{"prepare", "build", "probe", "write"}; !reflect.DeepEqual(events, want) {
		t.Fatalf("events = %v, want %v", events, want)
	}
	if preparedLayout.ProjectRoot != root {
		t.Errorf("prepared layout root = %q, want %q", preparedLayout.ProjectRoot, root)
	}
	if probedPath != layout.HostExecutablePath() {
		t.Errorf("probed host = %q, want %q", probedPath, layout.HostExecutablePath())
	}
	if writtenPath != layout.HostManifestPath() {
		t.Errorf("written manifest = %q, want %q", writtenPath, layout.HostManifestPath())
	}
	if sourceBridgeRepairable(layout) {
		t.Fatal("prepared layout must no longer be repairable")
	}
}

func TestRepairStopsWhenSourceBridgePreparationFails(t *testing.T) {
	layout := Layout{ProjectRoot: t.TempDir()}
	writeExtensionFixture(t, layout.ExtensionDir(), validExtensionManifest())
	boom := errors.New("构建失败")
	probeCalled, writeCalled := false, false
	err := Repair(RepairOptions{
		Layout:        layout,
		PrepareSource: func(Layout) error { return boom },
		ProbeHost:     func(string) []string { probeCalled = true; return nil },
		WriteRegistry: func(string) error { writeCalled = true; return nil },
	})
	if !errors.Is(err, boom) || !strings.Contains(err.Error(), "无法准备源码浏览器桥接") {
		t.Fatalf("prepare failure error = %v", err)
	}
	if probeCalled || writeCalled {
		t.Fatalf("probe called=%v, registry written=%v after prepare failure", probeCalled, writeCalled)
	}
}

func TestRepairNeverPreparesDamagedExtensionOrPackagedLayout(t *testing.T) {
	brokenLayout := Layout{ProjectRoot: t.TempDir()}
	writeExtensionFixture(t, brokenLayout.ExtensionDir(), validExtensionManifest())
	if err := os.Remove(filepath.Join(brokenLayout.ExtensionDir(), "content.js")); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name   string
		layout Layout
	}{
		{"damaged extension", brokenLayout},
		{"packaged missing artifacts", func() Layout {
			root := t.TempDir()
			layout := Layout{Frozen: true, Executable: filepath.Join(root, "Sookit.exe")}
			writeExtensionFixture(t, layout.ExtensionDir(), validExtensionManifest())
			return layout
		}()},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := Repair(RepairOptions{
				Layout:        tc.layout,
				PrepareSource: func(Layout) error { t.Error("prepared a non-repairable layout"); return nil },
				ProbeHost:     func(string) []string { t.Error("probed a non-repairable layout"); return nil },
				WriteRegistry: func(string) error { t.Error("wrote registry for a non-repairable layout"); return nil },
			})
			if err == nil || !strings.Contains(err.Error(), "当前组件文件不完整，无法修复注册") {
				t.Fatalf("Repair error = %v", err)
			}
		})
	}
}
