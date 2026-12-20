package gifconv

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

func (o *Options) logf(format string, args ...any) {
	if o != nil && o.Log != nil {
		o.Log(fmt.Sprintf(format, args...))
	}
}

func mbOf(size int64) float64 { return float64(size) / 1048576.0 }

type candidate struct {
	w, h int
	sz   int64
	path string
}

// encodeGIF runs the exact legacy two-pass ffmpeg encoding:
//
//  1. -vf "fps=F,scale=W:H:flags=lanczos,palettegen=max_colors=N:stats_mode=diff" palette.png
//  2. -lavfi "fps=F,scale=W:H:flags=lanczos[x];[x][1:v]paletteuse=dither=D:diff_mode=rectangle" -loop 0 out.gif
//
// Both passes stream through proc, forward output to Options.Log, register
// Options.OnProcess and are killed (tree) when Options.Context ends.
func encodeGIF(ctx context.Context, o *Options, tools Tools, src, out string, width, height int, fps float64, colors int, palPath, dither string) (int64, error) {
	ctx = normalizeCtx(ctx)
	if cerr := ctx.Err(); cerr != nil {
		return 0, cerr
	}
	fstr := fmtFPS(fps)
	base := fmt.Sprintf("fps=%s,scale=%d:%d:flags=lanczos", fstr, width, height)
	if dither == "" {
		dither = DitherNone
	}
	pass1 := []string{tools.FFmpeg, "-hide_banner", "-loglevel", "error", "-y", "-i", src,
		"-vf", fmt.Sprintf("%s,palettegen=max_colors=%d:stats_mode=diff", base, colors), palPath}
	if err := runEncodePass(ctx, o, pass1); err != nil {
		return 0, err
	}
	if cerr := ctx.Err(); cerr != nil {
		return 0, cerr
	}
	pass2 := []string{tools.FFmpeg, "-hide_banner", "-loglevel", "error", "-y", "-i", src,
		"-i", palPath, "-lavfi",
		fmt.Sprintf("%s[x];[x][1:v]paletteuse=dither=%s:diff_mode=rectangle", base, dither),
		"-loop", "0", out}
	if err := runEncodePass(ctx, o, pass2); err != nil {
		return 0, err
	}
	st, err := os.Stat(out)
	if err != nil {
		return 0, fmt.Errorf("读取 GIF 大小失败: %v", err)
	}
	return st.Size(), nil
}

func runEncodePass(ctx context.Context, o *Options, argv []string) error {
	exit, tail, canceled, err := runStreaming(ctx, argv, o.Log, o.OnProcess)
	if canceled || (err != nil && ctx.Err() != nil) {
		return fmt.Errorf("ffmpeg 执行失败: %w", ctx.Err())
	}
	if err != nil {
		return fmt.Errorf("ffmpeg 执行失败: %v", err)
	}
	if exit.Err != nil || exit.Code != 0 {
		detail := strings.TrimSpace(tail)
		if detail == "" && exit.Err != nil {
			detail = exit.Err.Error()
		}
		if detail != "" {
			return fmt.Errorf("ffmpeg 执行失败: 退出码 %d: %s", exit.Code, detail)
		}
		return fmt.Errorf("ffmpeg 执行失败: 退出码 %d", exit.Code)
	}
	return nil
}

// publishFile atomically replaces dst with src. A same-volume os.Rename is
// used first (MoveFileEx replace-existing on Windows); if that fails (e.g.
// cross-volume temp dir) the file is copied to a sibling temp and renamed
// over dst, matching the old replace-or-move finalisation.
func publishFile(src, dst string) error {
	if err := os.Rename(src, dst); err == nil {
		return nil
	}
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	tmp, err := os.CreateTemp(filepath.Dir(dst), ".sookit_gif_*.tmp")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	if _, err := io.Copy(tmp, in); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpName)
		return err
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpName)
		return err
	}
	if err := os.Rename(tmpName, dst); err != nil {
		_ = os.Remove(tmpName)
		return err
	}
	_ = os.Remove(src)
	return nil
}

func finalize(ctx context.Context, o *Options, chosen candidate, output, outAbs string, fpsOut float64, colorsFinal int, quality Quality, dither string, budget int64, withinBudget, fallback bool, prog *progress) (Result, error) {
	if cerr := ctx.Err(); cerr != nil {
		return Result{}, cerr
	}
	if err := publishFile(chosen.path, outAbs); err != nil {
		return Result{}, fmt.Errorf("定稿失败: %v", err)
	}
	o.logf("[GIF] 完成: %s  %.2f MB · %d×%d · %sfps · %d 色",
		filepath.Base(output), mbOf(chosen.sz), chosen.w, chosen.h, fmtFPS(fpsOut), colorsFinal)
	prog.set(100)
	return Result{
		Path:         output,
		Width:        chosen.w,
		Height:       chosen.h,
		FPS:          fpsOut,
		Colors:       colorsFinal,
		Size:         chosen.sz,
		Budget:       budget,
		WithinBudget: withinBudget,
		Fallback:     fallback,
		Quality:      quality,
		Dither:       dither,
	}, nil
}
