package gifconv

import (
	"context"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"
)

const (
	frameReadTimeout = 2 * time.Minute
	gifFramesTimeout = 30 * time.Second
)

func pythonRound6(v float64) float64 {
	return math.RoundToEven(v*1e6) / 1e6
}

// readFrames pipes rgb24 rawvideo out of ffmpeg at 480px analysis width,
// mirroring _read_frames' filter and frame cap. Binary stdout uses
// proc.CaptureBytesContext, which kills the ffmpeg tree on cancellation.
func readFrames(ctx context.Context, o *Options, tools Tools, src string, fps float64, width, srcW, srcH, maxFrames int) ([][]byte, int, int, error) {
	h := even(float64(width*srcH) / float64(srcW))
	vf := fmt.Sprintf("fps=%s,scale=%d:%d:flags=lanczos", pyFloat(fps), width, h)
	args := []string{"-hide_banner", "-loglevel", "error", "-i", src, "-vf", vf}
	if maxFrames > 0 {
		args = append(args, "-frames:v", strconv.Itoa(maxFrames))
	}
	args = append(args, "-f", "rawvideo", "-pix_fmt", "rgb24", "-")
	argv := append([]string{tools.FFmpeg}, args...)
	stdout, stderr, _, timedOut, err := captureBytesTimeout(ctx, argv, frameReadTimeout)
	if err != nil {
		return nil, width, h, err
	}
	if timedOut {
		return nil, width, h, fmt.Errorf("rawvideo 读取超时（%s）", frameReadTimeout)
	}
	frameSize := width * h * 3
	if frameSize <= 0 {
		return nil, width, h, fmt.Errorf("rawvideo 读取为空: 无效的分析尺寸 %d×%d", width, h)
	}
	n := len(stdout) / frameSize
	if n == 0 {
		tail := stderr
		if len(tail) > 200 {
			tail = tail[len(tail)-200:]
		}
		return nil, width, h, fmt.Errorf("rawvideo 读取为空: %s", strings.ToValidUTF8(tail, ""))
	}
	frames := make([][]byte, n)
	for i := 0; i < n; i++ {
		frames[i] = stdout[i*frameSize : (i+1)*frameSize]
	}
	return frames, width, h, nil
}

// gifFrameCount runs ffprobe -count_frames and returns nb_read_frames, or 0 on
// any failure (the caller then estimates frames from duration*fps).
func gifFrameCount(ctx context.Context, o *Options, tools Tools, path string) int {
	tctx, cancel := context.WithTimeout(normalizeCtx(ctx), gifFramesTimeout)
	defer cancel()
	argv := []string{tools.FFprobe, "-v", "error", "-select_streams", "v:0", "-count_frames",
		"-show_entries", "stream=nb_read_frames", "-of", "csv=p=0", path}
	out, _, canceled, err := captureText(tctx, argv, nil, o.OnProcess)
	if err != nil || canceled {
		return 0
	}
	out = strings.TrimSpace(out)
	if out == "" {
		return 0
	}
	first := strings.SplitN(out, "\n", 2)[0]
	n, err := strconv.Atoi(strings.TrimSpace(strings.TrimSuffix(first, "\r")))
	if err != nil {
		return 0
	}
	return n
}
