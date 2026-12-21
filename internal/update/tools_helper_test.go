package update

import (
	"context"
	"errors"
	"net/http"
	"os"
	"strings"
	"testing"
)

func TestToolsUpdateStatusRoundTripAndCancel(t *testing.T) {
	t.Setenv("VIDEOTOOLBOX_DATA_DIR", t.TempDir())
	if err := ClearToolsUpdateStatus(); err != nil {
		t.Fatal(err)
	}
	if _, err := ReadToolsUpdateStatus(); err == nil {
		t.Fatal("expected missing status before helper starts")
	}
	if err := writeToolsUpdateStatus(ToolsUpdateStatus{
		Phase: ToolsPhaseDownloading, Component: "deno", Percent: 37,
		YtdlpStatus: ToolResultUpdated, YtdlpError: "",
	}); err != nil {
		t.Fatal(err)
	}
	st, err := ReadToolsUpdateStatus()
	if err != nil {
		t.Fatal(err)
	}
	if st.Phase != ToolsPhaseDownloading || st.Component != "deno" || st.Percent != 37 || st.YtdlpStatus != ToolResultUpdated || st.UpdatedAt == "" {
		t.Fatalf("status = %+v", st)
	}
	if err := writeToolsUpdateStatus(ToolsUpdateStatus{Phase: ToolsPhaseDone, Percent: 100, YtdlpStatus: ToolResultUpdated, DenoStatus: ToolResultUpToDate}); err != nil {
		t.Fatal(err)
	}
	st, err = ReadToolsUpdateStatus()
	if err != nil || st.Phase != ToolsPhaseDone || st.DenoStatus != ToolResultUpToDate {
		t.Fatalf("replaced status = %+v, err=%v", st, err)
	}
	if toolsUpdateCancelRequested() {
		t.Fatal("cancel marker present before request")
	}
	if err := RequestToolsUpdateCancel(); err != nil {
		t.Fatal(err)
	}
	if !toolsUpdateCancelRequested() {
		t.Fatal("cancel marker missing after request")
	}
	if _, err := os.Stat(ToolsUpdateCancelPath()); err != nil {
		t.Fatal(err)
	}
	if err := ClearToolsUpdateStatus(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(ToolsUpdateStatusPath()); !os.IsNotExist(err) {
		t.Fatalf("status file still exists after clear: %v", err)
	}
	if _, err := os.Stat(ToolsUpdateCancelPath()); !os.IsNotExist(err) {
		t.Fatalf("cancel file still exists after clear: %v", err)
	}
}

type errTool struct{ msg string }

func (e errTool) Error() string { return e.msg }

func TestRunToolsUpdateSequenceProgressResultsAndCancel(t *testing.T) {
	t.Run("success with progress", func(t *testing.T) {
		var reports []ToolsUpdateStatus
		final := runToolsUpdateSequence(context.Background(), nil, ToolsOptions{Dir: t.TempDir()}, toolsUpdateDownloaders{
			Ytdlp: func(ctx context.Context, _ *http.Client, opts ToolsOptions) (Status, error) {
				opts.Progress(Progress{Label: "下载 yt-dlp.exe", Done: 1, Total: 2})
				return StatusUpdated, nil
			},
			Deno: func(ctx context.Context, _ *http.Client, opts ToolsOptions) (Status, error) {
				opts.Progress(Progress{Message: "正在解压 Deno…"})
				opts.Progress(Progress{Label: "下载 Deno", Done: 3, Total: 4})
				return StatusUpToDate, nil
			},
		}, func(st ToolsUpdateStatus) { reports = append(reports, st) })
		if final.Phase != ToolsPhaseDone || final.Percent != 100 || final.YtdlpStatus != ToolResultUpdated || final.DenoStatus != ToolResultUpToDate || final.Component != "" {
			t.Fatalf("final = %+v", final)
		}
		var sawYt50, sawExtract, sawDeno75 bool
		for _, r := range reports {
			if r.Phase == ToolsPhaseDownloading && r.Component == "yt-dlp" && r.Percent == 50 {
				sawYt50 = true
			}
			if r.Phase == ToolsPhaseExtracting && r.Component == "deno" && r.Message == "正在解压 Deno…" {
				sawExtract = true
			}
			if r.Phase == ToolsPhaseDownloading && r.Component == "deno" && r.Percent == 75 {
				sawDeno75 = true
			}
		}
		if !sawYt50 || !sawExtract || !sawDeno75 {
			t.Fatalf("missing progress reports: %+v", reports)
		}
	})

	t.Run("partial failure keeps both results", func(t *testing.T) {
		denoCalled := false
		final := runToolsUpdateSequence(context.Background(), nil, ToolsOptions{}, toolsUpdateDownloaders{
			Ytdlp: func(context.Context, *http.Client, ToolsOptions) (Status, error) {
				return StatusUpdated, nil
			},
			Deno: func(context.Context, *http.Client, ToolsOptions) (Status, error) {
				denoCalled = true
				return "", errTool{"解压失败"}
			},
		}, nil)
		if !denoCalled || final.Phase != ToolsPhaseFailed || final.YtdlpStatus != ToolResultUpdated || final.DenoStatus != ToolResultFailed {
			t.Fatalf("final = %+v denoCalled=%v", final, denoCalled)
		}
		if final.DenoError != "解压失败" || !strings.Contains(final.Message, "Deno") || !strings.Contains(final.Message, "解压失败") {
			t.Fatalf("partial failure messages = %+v", final)
		}
	})

	t.Run("yt-dlp failure still attempts Deno", func(t *testing.T) {
		denoCalled := false
		final := runToolsUpdateSequence(context.Background(), nil, ToolsOptions{}, toolsUpdateDownloaders{
			Ytdlp: func(context.Context, *http.Client, ToolsOptions) (Status, error) {
				return "", errors.New("网络不可达")
			},
			Deno: func(context.Context, *http.Client, ToolsOptions) (Status, error) {
				denoCalled = true
				return StatusUpdated, nil
			},
		}, nil)
		if !denoCalled || final.Phase != ToolsPhaseFailed || final.YtdlpStatus != ToolResultFailed || final.DenoStatus != ToolResultUpdated || final.YtdlpError != "网络不可达" {
			t.Fatalf("final = %+v denoCalled=%v", final, denoCalled)
		}
	})

	t.Run("cancel during yt-dlp skips Deno", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		denoCalled := false
		final := runToolsUpdateSequence(ctx, nil, ToolsOptions{}, toolsUpdateDownloaders{
			Ytdlp: func(ctx context.Context, _ *http.Client, opts ToolsOptions) (Status, error) {
				opts.Progress(Progress{Label: "下载 yt-dlp.exe", Done: 10, Total: 100})
				cancel()
				return "", context.Canceled
			},
			Deno: func(context.Context, *http.Client, ToolsOptions) (Status, error) {
				denoCalled = true
				return StatusUpdated, nil
			},
		}, nil)
		if denoCalled {
			t.Fatal("Deno download started after cancellation")
		}
		if final.Phase != ToolsPhaseCancelled || final.YtdlpStatus != ToolResultCancelled || final.DenoStatus != ToolResultCancelled || final.Percent != 0 {
			t.Fatalf("final = %+v", final)
		}
	})

	t.Run("cancel between components keeps updated yt-dlp", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		denoCalled := false
		final := runToolsUpdateSequence(ctx, nil, ToolsOptions{}, toolsUpdateDownloaders{
			Ytdlp: func(context.Context, *http.Client, ToolsOptions) (Status, error) {
				cancel()
				return StatusUpdated, nil
			},
			Deno: func(context.Context, *http.Client, ToolsOptions) (Status, error) {
				denoCalled = true
				return StatusUpdated, nil
			},
		}, nil)
		if denoCalled {
			t.Fatal("Deno download started after cancellation")
		}
		if final.Phase != ToolsPhaseCancelled || final.YtdlpStatus != ToolResultUpdated || final.DenoStatus != ToolResultCancelled {
			t.Fatalf("final = %+v", final)
		}
	})
}
