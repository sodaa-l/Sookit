//go:build windows

package update

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

// IsSelfUpdateHelper reports whether args asks this process to run the
// elevated update helper. The flag is handled in main before any single
// instance lock or normal application startup.
func IsSelfUpdateHelper(args []string) bool {
	for _, a := range args {
		if a == SelfUpdateHelperArg {
			return true
		}
	}
	return false
}

// StartSelfUpdateHelper launches this executable with the UAC runas verb. The
// helper only receives a fixed flag; both the feed URL and public key were
// compiled into Sookit.exe by go tool mygo build. The caller polls
// ReadSelfUpdateStatus for progress. A cancellation writes a marker file.
func StartSelfUpdateHelper() error {
	if err := ClearSelfUpdateStatus(); err != nil {
		return err
	}
	if err := writeSelfUpdateStatus(SelfUpdateStatus{Phase: SelfUpdatePhaseStarting}); err != nil {
		return err
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	if real, err := filepath.EvalSymlinks(exe); err == nil {
		exe = real
	}
	verb, err := windows.UTF16PtrFromString("runas")
	if err != nil {
		return err
	}
	file, err := windows.UTF16PtrFromString(exe)
	if err != nil {
		return err
	}
	params, err := windows.UTF16PtrFromString(SelfUpdateHelperArg)
	if err != nil {
		return err
	}
	if err := windows.ShellExecute(0, verb, file, params, nil, 1); err != nil {
		return fmt.Errorf("无法启动管理员更新器（已取消 UAC 或权限不足）: %w", err)
	}
	return nil
}

func selfUpdateFailed(err error) int {
	msg := "更新失败"
	if err != nil {
		msg = err.Error()
	}
	_ = writeSelfUpdateStatus(SelfUpdateStatus{Phase: SelfUpdatePhaseFailed, Message: msg})
	return 1
}

func selfUpdateCancelled() int {
	_ = writeSelfUpdateStatus(SelfUpdateStatus{Phase: SelfUpdatePhaseCancelled, Message: "已取消更新"})
	return 1
}

// RunSelfUpdateHelper runs in the elevated instance of Sookit.exe. It asks
// MyGo's updater core (which has the feed and public key linked into the exe)
// to check and install the signed update. The normal main process stays alive
// and relaunches itself with its original, unelevated token after success.
func RunSelfUpdateHelper(version string) int {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan struct{})
	defer close(done)
	go func() {
		t := time.NewTicker(200 * time.Millisecond)
		defer t.Stop()
		for {
			select {
			case <-done:
				return
			case <-t.C:
				if selfUpdateCancelRequested() {
					cancel()
					return
				}
			}
		}
	}()

	// Version is required because this mode does not start the normal MyGo
	// application runtime; mygo.App.Version feeds the update comparison.
	if strings.TrimSpace(version) != "" {
		mygo.App.SetVersion(version)
	}
	if !mygo.Updater.Enabled() {
		return selfUpdateFailed(errors.New("当前没有写入安装目录的权限（请接受 UAC），或此构建未启用签名更新"))
	}
	_ = writeSelfUpdateStatus(SelfUpdateStatus{Phase: SelfUpdatePhaseChecking})
	up, err := mygo.Updater.Check(ctx)
	if err != nil {
		if errors.Is(ctx.Err(), context.Canceled) || errors.Is(err, context.Canceled) {
			return selfUpdateCancelled()
		}
		return selfUpdateFailed(err)
	}
	if up == nil {
		return selfUpdateFailed(errors.New("已是最新版本，没有可安装的更新"))
	}
	_ = writeSelfUpdateStatus(SelfUpdateStatus{Phase: SelfUpdatePhaseDownloading, Version: up.Version})
	err = up.Install(ctx, func(downloaded, total int64) {
		pct := 0
		if total > 0 {
			pct = int(float64(downloaded) * 100 / float64(total))
			if pct > 100 {
				pct = 100
			}
		}
		phase := SelfUpdatePhaseDownloading
		if total > 0 && downloaded >= total {
			phase = SelfUpdatePhaseInstalling
		}
		_ = writeSelfUpdateStatus(SelfUpdateStatus{Phase: phase, Percent: pct, Version: up.Version})
	})
	if err != nil {
		if errors.Is(ctx.Err(), context.Canceled) || errors.Is(err, context.Canceled) {
			return selfUpdateCancelled()
		}
		return selfUpdateFailed(err)
	}
	refreshMachineUninstallVersion(up.Version)
	_ = writeSelfUpdateStatus(SelfUpdateStatus{Phase: SelfUpdatePhaseDone, Percent: 100, Version: up.Version})
	return 0
}

// refreshMachineUninstallVersion updates the HKLM entry written by our own
// per-machine NSIS installer. MyGo's own RefreshUninstallEntry only knows the
// HKCU entries its installer writes, so the helper updates this one too.
func refreshMachineUninstallVersion(version string) {
	if strings.TrimSpace(version) == "" {
		return
	}
	key, err := registry.OpenKey(registry.LOCAL_MACHINE, `Software\Microsoft\Windows\CurrentVersion\Uninstall\com.sookit.desktop`, registry.SET_VALUE)
	if err != nil {
		return
	}
	defer key.Close()
	_ = key.SetStringValue("DisplayVersion", version)
}
