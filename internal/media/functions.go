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

// BurnSubtitles runs ffmpeg with an inline -vf subtitles filter and sets the
// child's working directory to the subtitle directory. Passing only the
// basename avoids drive-letter colons in the filter graph. FFmpeg 9 removed
// -filter_script:v (8.1 already deprecated it), so -vf is used for
// compatibility with both the bundled 8.1 build and current releases.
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
	args := []string{"-i", opt.Video, "-vf", "subtitles=" + subName}
	args = append(args, vcodec...)
	args = append(args, "-c:a", "copy", opt.Output)
	return runFFmpegCommand(proc.Command{Path: ffmpeg, Args: args, Dir: subDir, Tee: os.Stderr}, opt.Callbacks)
}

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
		if err := runFFmpegCommand(proc.Command{Path: ffmpeg, Args: cmd1, Tee: os.Stderr}, opt.Callbacks); err != nil {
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
	return runFFmpegCommand(proc.Command{Path: ffmpeg, Args: args, Tee: os.Stderr}, opt.Callbacks)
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
	return runFFmpegCommand(proc.Command{Path: ffmpeg, Args: args, Tee: os.Stderr}, opt.Callbacks)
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
