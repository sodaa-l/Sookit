package gifconv

import (
	"context"
	"errors"
	"fmt"
	"math"
	"os"
	"strconv"
	"strings"
	"time"
)

const probeTimeout = 60 * time.Second

type probeInfo struct {
	W      int
	H      int
	FPS    float64
	Dur    float64
	Frames int
	Codec  string
	Size   int64
}

// probeVideo runs the legacy ffprobe invocation and parses width, height,
// r_frame_rate, duration, nb_frames, codec and size.
func probeVideo(ctx context.Context, o *Options, tools Tools, path string) (probeInfo, error) {
	ctx = normalizeCtx(ctx)
	tctx, cancel := context.WithTimeout(ctx, probeTimeout)
	defer cancel()
	argv := []string{tools.FFprobe, "-v", "error", "-select_streams", "v:0",
		"-show_entries", "stream=width,height,r_frame_rate,nb_frames,codec_name",
		"-show_entries", "format=duration,size", "-of", "default=nw=1", path}
	out, exit, canceled, err := captureText(tctx, argv, nil, o.OnProcess)
	if err != nil {
		if cerr := ctx.Err(); cerr != nil {
			return probeInfo{}, cerr
		}
		if canceled && tctx.Err() != nil {
			return probeInfo{}, fmt.Errorf("ffprobe 解析失败: %w", tctx.Err())
		}
		return probeInfo{}, fmt.Errorf("ffprobe 解析失败: %w", err)
	}
	if exit.Err != nil || exit.Code != 0 {
		detail := strings.TrimSpace(out)
		if detail == "" {
			detail = strings.TrimSpace(exit.Tail)
		}
		if detail == "" && exit.Err != nil {
			detail = exit.Err.Error()
		}
		return probeInfo{}, fmt.Errorf("ffprobe 解析失败: %s", truncateRunes(detail, 300))
	}
	return parseProbeOutput(out, path)
}

func parseProbeOutput(out, path string) (probeInfo, error) {
	d := make(map[string]string)
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimRight(line, "\r")
		if k, v, ok := strings.Cut(line, "="); ok {
			d[strings.TrimSpace(k)] = strings.TrimSpace(v)
		}
	}
	ws, hs := d["width"], d["height"]
	if ws == "" || hs == "" {
		return probeInfo{}, errors.New("ffprobe 未能解析出视频尺寸（可能不是有效视频）")
	}
	w, werr := strconv.Atoi(ws)
	h, herr := strconv.Atoi(hs)
	if werr != nil || herr != nil || w <= 0 || h <= 0 {
		return probeInfo{}, errors.New("ffprobe 未能解析出视频尺寸（可能不是有效视频）")
	}

	fps := parseFractionFPS(d["r_frame_rate"])

	dur := 0.0
	if s := d["duration"]; s != "" {
		if v, err := strconv.ParseFloat(s, 64); err == nil {
			dur = v
		}
	}
	if dur <= 0 || math.IsNaN(dur) || math.IsInf(dur, 0) {
		return probeInfo{}, errors.New("ffprobe 未能解析出视频时长")
	}

	frames := 0
	nf := d["nb_frames"]
	if nf != "" && nf != "N/A" {
		if v, err := strconv.Atoi(nf); err == nil {
			frames = v
		} else {
			frames = int(math.RoundToEven(fps * dur))
		}
	} else {
		frames = int(math.RoundToEven(fps * dur))
	}

	var size int64
	if s := d["size"]; s != "" {
		if v, err := strconv.ParseInt(s, 10, 64); err == nil {
			size = v
		}
	}
	if size <= 0 {
		if st, err := os.Stat(path); err == nil {
			size = st.Size()
		}
	}
	codec := "?"
	if v, ok := d["codec_name"]; ok {
		codec = v
	}
	return probeInfo{W: w, H: h, FPS: fps, Dur: dur, Frames: frames, Codec: codec, Size: size}, nil
}

// parseFractionFPS mirrors the legacy float(num)/float(den) logic with its
// fallbacks: bad/zero/empty rate becomes 30.0, a zero denominator falls back
// to the numerator, and non-positive results become 30.0.
func parseFractionFPS(rate string) float64 {
	rate = strings.TrimSpace(rate)
	if rate == "" {
		return 30.0
	}
	if numS, denS, ok := strings.Cut(rate, "/"); ok {
		if denS == "" {
			if v, err := strconv.ParseFloat(numS, 64); err == nil && v > 0 && !math.IsInf(v, 0) && !math.IsNaN(v) {
				return v
			}
			return 30.0
		}
		num, nerr := strconv.ParseFloat(numS, 64)
		den, derr := strconv.ParseFloat(denS, 64)
		if nerr != nil || derr != nil {
			return 30.0
		}
		fps := num
		if den != 0 {
			fps = num / den
		}
		if fps > 0 && !math.IsInf(fps, 0) && !math.IsNaN(fps) {
			return fps
		}
		return 30.0
	}
	if v, err := strconv.ParseFloat(rate, 64); err == nil && v > 0 && !math.IsInf(v, 0) && !math.IsNaN(v) {
		return v
	}
	return 30.0
}
