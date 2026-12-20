package media

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"sookit/internal/proc"
)

// BurnOptions describes a subtitle burn-in job.
type BurnOptions struct {
	Video    string
	Subtitle string
	Output   string
	// Encoder: "" or "software" uses libx265 (preset slow, crf 18); any
	// other value uses h264_nvenc (preset p6, tune ll, cq 23), as the legacy
	// `encoder == 'software'` branch did.
	Encoder string
	// FFmpeg optionally overrides FindBins().FFmpeg.
	FFmpeg string
	Callbacks
}

// BurnSubtitles mirrors Functions.burn_subtitles exactly: the filter graph is
// `subtitles=<subtitle basename>` written to a temporary .ff file and passed
// through -filter_script:v, with the ffmpeg child's working directory set to
// the subtitle's directory. That keeps drive-letter colons (E:) out of the
// subtitles filter and is the Go equivalent of the Python os.chdir dance
// without mutating the parent's working directory.
func BurnSubtitles(opt BurnOptions) error {
	ffmpeg := opt.FFmpeg
	if ffmpeg == "" {
		ffmpeg = FindBins().FFmpeg
	}
	var vcodec []string
	if opt.Encoder == "" || opt.Encoder == "software" {
		vcodec = []string{"-c:v", "libx265", "-preset", "slow", "-crf", "18"}
	} else {
		vcodec = []string{"-c:v", "h264_nvenc", "-preset", "p6", "-tune", "ll", "-cq", "23"}
	}
	subDir := filepath.Dir(opt.Subtitle)
	subName := filepath.Base(opt.Subtitle)
	f, err := os.CreateTemp("", "*.ff")
	if err != nil {
		return fmt.Errorf("创建字幕滤镜脚本失败: %w", err)
	}
	filterPath := f.Name()
	if abs, err := filepath.Abs(filterPath); err == nil {
		filterPath = abs
	}
	defer os.Remove(filterPath)
	if _, err := f.WriteString("subtitles=" + subName); err != nil {
		f.Close()
		return fmt.Errorf("写入字幕滤镜脚本失败: %w", err)
	}
	if err := f.Close(); err != nil {
		return fmt.Errorf("写入字幕滤镜脚本失败: %w", err)
	}
	args := []string{"-i", opt.Video, "-filter_script:v", filterPath}
	args = append(args, vcodec...)
	args = append(args, "-c:a", "copy", opt.Output)
	return runFFmpegCommand(proc.Command{Path: ffmpeg, Args: args, Dir: subDir}, opt.Callbacks)
}

// ReplaceAudioOptions describes an audio replacement job.
type ReplaceAudioOptions struct {
	Video  string
	Audio  string
	Output string
	// Mode: "" or "direct" stream-copies the supplied audio; any other
	// value (legacy "transcode") first converts the audio to FLAC 48 kHz
	// s32 in a temporary file, then muxes that file with -c:a copy.
	Mode string
	// FFmpeg optionally overrides FindBins().FFmpeg.
	FFmpeg string
	Callbacks
}

// ReplaceAudio mirrors Functions.replace_audio.
func ReplaceAudio(opt ReplaceAudioOptions) error {
	ffmpeg := opt.FFmpeg
	if ffmpeg == "" {
		ffmpeg = FindBins().FFmpeg
	}
	audio := opt.Audio
	if opt.Mode != "" && opt.Mode != "direct" {
		tmp, err := os.CreateTemp("", "*.flac")
		if err != nil {
			return fmt.Errorf("创建临时音频文件失败: %w", err)
		}
		tempPath := tmp.Name()
		tmp.Close()
		defer os.Remove(tempPath)
		cmd1 := []string{
			"-i", opt.Audio,
			"-c:a", "flac",
			"-ar", "48000",
			"-sample_fmt", "s32",
			"-y", tempPath,
		}
		if err := runFFmpegCommand(proc.Command{Path: ffmpeg, Args: cmd1}, opt.Callbacks); err != nil {
			return err
		}
		audio = tempPath
	}
	args := []string{
		"-y",
		"-i", opt.Video,
		"-i", audio,
		"-c:v", "copy",
		"-c:a", "copy",
		"-map", "0:v:0",
		"-map", "1:a:0",
		"-shortest",
		opt.Output,
	}
	return runFFmpegCommand(proc.Command{Path: ffmpeg, Args: args}, opt.Callbacks)
}

// ExtractAudioOptions describes an audio extraction job.
type ExtractAudioOptions struct {
	Video  string
	Output string
	// FFmpeg optionally overrides FindBins().FFmpeg.
	FFmpeg string
	Callbacks
}

// ExtractAudio mirrors Functions.extract_audio: stream-copy the first audio
// stream (`-vn -acodec copy`) into Output.
func ExtractAudio(opt ExtractAudioOptions) error {
	ffmpeg := opt.FFmpeg
	if ffmpeg == "" {
		ffmpeg = FindBins().FFmpeg
	}
	args := []string{"-y", "-i", opt.Video, "-vn", "-acodec", "copy", opt.Output}
	return runFFmpegCommand(proc.Command{Path: ffmpeg, Args: args}, opt.Callbacks)
}

// FrameOptions describes a thumbnail frame capture.
type FrameOptions struct {
	Video string
	// FFmpeg and FFprobe optionally override FindBins().
	FFmpeg  string
	FFprobe string
}

// seekForFrame reproduces extract_video_frame's seek selection: 30% of the
// probed duration when it is positive, otherwise the fixed 5.0 seconds.
func seekForFrame(ffprobe, video string) float64 {
	if d, err := ProbeDuration(ffprobe, video); err == nil && d > 0 {
		return d * 0.3
	}
	return 5.0
}

// ExtractFrame mirrors extract_video_frame: probe the duration, seek to 30%
// (or 5.0s when duration is missing/non-positive), and emit one JPEG frame on
// stdout via image2pipe. Raw bytes are captured through proc.CaptureBytes.
func ExtractFrame(opt FrameOptions) ([]byte, error) {
	ffmpeg := opt.FFmpeg
	if ffmpeg == "" {
		ffmpeg = FindBins().FFmpeg
	}
	ffprobe := opt.FFprobe
	if ffprobe == "" {
		ffprobe = FindBins().FFprobe
	}
	seekPos := seekForFrame(ffprobe, opt.Video)
	args := []string{
		"-ss", pythonFloatString(seekPos),
		"-i", opt.Video,
		"-vframes", "1",
		"-q:v", "2",
		"-f", "image2pipe",
		"-v", "error",
		"-",
	}
	stdout, _, err := captureBytes("ffmpeg", ffmpeg, args, frameTimeout)
	if err != nil {
		return nil, err
	}
	if len(stdout) == 0 {
		return nil, errors.New("ffmpeg 执行失败: 未输出画面数据")
	}
	return stdout, nil
}

// ExtractVideoFrame is the legacy extract_video_frame(video_path) entry point:
// it resolves both binaries with FindBins and infers the seek position from
// the video's probed duration. It returns nil and an error on every failure.
func ExtractVideoFrame(videoPath string) ([]byte, error) {
	return ExtractFrame(FrameOptions{Video: videoPath})
}
