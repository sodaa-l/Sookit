package browser

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// RepairOptions configures Repair. Every side effect is injectable: the real
// registry is written only through WriteRegistry (default WriteHKCURegistration)
// and a stale source host is rebuilt only through RebuildSource.
type RepairOptions struct {
	Layout Layout
	// PrepareSource creates missing or invalid generated bridge artifacts in a
	// source checkout before validation. nil uses PrepareSourceBridge.
	PrepareSource func(layout Layout) error
	// ProbeHost overrides the host capability probe (tests).
	ProbeHost func(hostPath string) []string
	// RebuildSource rebuilds an outdated source-layout host executable. nil uses
	// DefaultRebuildSourceHost (go build ./internal/browser/nativehost).
	RebuildSource func(projectRoot string) error
	// WriteRegistry writes the HKCU default value. nil uses
	// WriteHKCURegistration (real registry). Tests must always inject this.
	WriteRegistry func(manifestPath string) error
}

// Repair explicitly repairs the Chrome host registration, mirroring and
// extending the old repair_browser_registration:
//
//  1. in a source layout whose extension is complete, missing or invalid
//     generated bridge artifacts are re-prepared first (PrepareSourceBridge);
//  2. local extension/host manifest/source-launch files must then be complete;
//  3. the host executable must answer the capability probe, otherwise a source
//     checkout rebuilds it (DefaultRebuildSourceHost) and re-validates, while a
//     packaged install asks for reinstall without touching files or registry;
//  4. only then is the HKCU default value written with the expected manifest path.
func Repair(options RepairOptions) error {
	layout := options.Layout
	if sourceBridgeRepairable(layout) {
		prepare := options.PrepareSource
		if prepare == nil {
			prepare = PrepareSourceBridge
		}
		if err := prepare(layout); err != nil {
			return fmt.Errorf("无法准备源码浏览器桥接：%w", err)
		}
	}
	localIssues := localComponentIssues(layout)
	if len(localIssues) > 0 {
		return errors.New("当前组件文件不完整，无法修复注册：" + strings.Join(localIssues, "；"))
	}

	probe := options.ProbeHost
	if probe == nil {
		probe = ProbeHostCapabilities
	}
	host := layout.HostExecutablePath()
	compatibility := probe(host)
	if len(compatibility) > 0 {
		if layout.Frozen {
			return errors.New("当前安装版的桥接程序过旧或不可用，请更新或重新安装 Sookit")
		}
		rebuild := options.RebuildSource
		if rebuild == nil {
			rebuild = DefaultRebuildSourceHost
		}
		if err := rebuild(layout.ProjectRootDir()); err != nil {
			return err
		}
		issues := localComponentIssues(layout)
		issues = append(issues, probe(host)...)
		if len(issues) > 0 {
			return errors.New("重建后桥接校验失败：" + strings.Join(issues, "；"))
		}
	}

	write := options.WriteRegistry
	if write == nil {
		write = WriteHKCURegistration
	}
	if err := write(layout.HostManifestPath()); err != nil {
		return fmt.Errorf("无法写入 Chrome 本机桥接注册项：%w", err)
	}
	return nil
}

// PrepareSourceBridgeOptions overrides the build side effects of
// PrepareSourceBridge in tests.
type PrepareSourceBridgeOptions struct {
	// LookGo resolves the Go executable used to build the host and written
	// into source-launch.json. nil uses exec.LookPath("go").
	LookGo func() (string, error)
	// BuildHost builds the native host into the layout's expected path.
	// nil uses buildSourceHost with the resolved Go executable.
	BuildHost func(projectRoot, goExecutable string) error
}

// PrepareSourceBridge builds the source-layout native host and writes the
// generated host manifest and source-launch.json. The launch command runs
// the current Go sources via `go run . --silent` in the project root, matching
// the old repository's source-mode cold start without keeping a desktop exe
// snapshot. It only writes under <project root>/build/browser-bridge and never
// touches the registry; Repair writes HKCU after the artifacts validate.
func PrepareSourceBridge(layout Layout) error {
	return prepareSourceBridge(layout, PrepareSourceBridgeOptions{})
}

func prepareSourceBridge(layout Layout, options PrepareSourceBridgeOptions) error {
	if layout.Frozen {
		return errors.New("仅源码布局可生成浏览器桥接产物")
	}
	root := layout.ProjectRootDir()
	lookGo := options.LookGo
	if lookGo == nil {
		lookGo = func() (string, error) {
			return exec.LookPath("go")
		}
	}
	goExecutable, err := lookGo()
	if err != nil || strings.TrimSpace(goExecutable) == "" {
		if err == nil {
			err = errors.New("未找到 go 可执行文件")
		}
		return fmt.Errorf("未找到 Go 工具链，无法准备源码浏览器桥接：%w", err)
	}
	if absolute, absErr := filepath.Abs(goExecutable); absErr == nil {
		goExecutable = absolute
	}
	build := options.BuildHost
	if build == nil {
		build = buildSourceHost
	}
	if err := build(root, goExecutable); err != nil {
		return err
	}
	if info, statErr := os.Stat(layout.HostExecutablePath()); statErr != nil || info.IsDir() {
		return errors.New("重建桥接后未找到宿主程序：" + layout.HostExecutablePath())
	}
	if err := WriteSourceLaunchConfig(layout.SourceLaunchPath(), SourceLaunchConfig{
		Command: []string{goExecutable, "run", ".", "--silent"},
		Cwd:     root,
	}); err != nil {
		return fmt.Errorf("无法写入源码启动配置：%w", err)
	}
	if err := WriteHostManifest(layout.HostManifestPath(), layout.NewHostManifest()); err != nil {
		return fmt.Errorf("无法写入浏览器桥接清单：%w", err)
	}
	return nil
}

// DefaultRebuildSourceHost rebuilds the source-layout native host from the Go
// checkout: in projectRoot run
//
//	go build -o <Layout{Frozen:false,ProjectRoot:projectRoot}.HostExecutablePath()> ./internal/browser/nativehost
//
// with CGO_ENABLED=0. Build output is included in the error so the settings
// page can show why the rebuild failed.
func DefaultRebuildSourceHost(projectRoot string) error {
	return buildSourceHost(projectRoot, "go")
}

func buildSourceHost(projectRoot, goExecutable string) error {
	root := absoluteClean(projectRoot)
	layout := Layout{Frozen: false, ProjectRoot: root}
	modInfo, err := os.Stat(filepath.Join(root, "go.mod"))
	if err != nil || modInfo.IsDir() {
		return errors.New("缺少 Go 模块文件 go.mod，无法重建开发桥接")
	}
	executable := layout.HostExecutablePath()
	if err := os.MkdirAll(filepath.Dir(executable), 0o755); err != nil {
		return fmt.Errorf("重建桥接失败：%v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Second)
	defer cancel()
	command := exec.CommandContext(ctx, goExecutable, "build", "-o", executable, "./internal/browser/nativehost")
	command.Dir = root
	command.Env = append(os.Environ(), "CGO_ENABLED=0")
	hideWindow(command)
	output, buildErr := command.CombinedOutput()
	if buildErr != nil {
		detail := strings.TrimSpace(string(output))
		if len(detail) > 2000 {
			detail = detail[len(detail)-2000:]
		}
		if detail != "" {
			return fmt.Errorf("重建桥接失败，请确认 Go 工具链可用：%s（%v）", detail, buildErr)
		}
		return fmt.Errorf("重建桥接失败，请确认 Go 工具链可用：%v", buildErr)
	}
	return nil
}
