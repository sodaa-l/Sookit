package subtitle

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"unicode"
)

// Options configures DownloadSubtitles or DownloadComments.
//
// Workspace is the task-owned temporary directory. An empty Workspace falls
// back to OutputDir, mirroring the old queue contract. When non-empty it must
// already exist and is never recreated. Tracks/Formats come from BuildTracks and
// the panel selection. Log is a cancellation checkpoint: returning a non-nil
// error aborts the download and that exact error is returned. Context is also
// checked at every checkpoint and cancels running child processes. Runner is
// injectable for tests; nil uses the internal/proc runner.
type Options struct {
	URL              string
	OutputDir        string
	Workspace        string
	Tracks           []Track
	Formats          []string
	Remote           bool
	Context          context.Context
	Log              func(string) error
	OnProcessStarted func(pid int)
	OnProgress       func(float64)
	Runner           Runner
}

type downloadState struct {
	ctx              context.Context
	runner           Runner
	log              func(string) error
	onProcessStarted func(pid int)
}

func (s *downloadState) checkpoint(message string) error {
	if s.ctx != nil {
		if err := s.ctx.Err(); err != nil {
			return err
		}
	}
	if s.log != nil {
		return s.log(message)
	}
	return nil
}

// DownloadSubtitles fetches each selected track once and exports SRT/TXT/VTT
// locally. Only the returned output paths are published; temporary files are
// removed on success and failure.
func DownloadSubtitles(opts Options) ([]string, error) {
	if len(opts.Formats) == 0 {
		return nil, errors.New("请选择字幕导出格式")
	}
	formats := make([]string, 0, len(opts.Formats))
	seen := map[string]bool{}
	for _, format := range opts.Formats {
		if format != "srt" && format != "txt" && format != "vtt" {
			return nil, errors.New("字幕导出仅支持 srt/txt/vtt")
		}
		if !seen[format] {
			seen[format] = true
			formats = append(formats, format)
		}
	}
	opts.Formats = formats
	return download(opts, false)
}

// DownloadComments downloads one raw live-chat/danmaku JSON/XML track without
// any text conversion. opts.Tracks must contain exactly one comment track.
func DownloadComments(opts Options) ([]string, error) {
	if len(opts.Tracks) != 1 {
		return nil, errors.New("实时评论下载需要且仅需要一条轨道")
	}
	return download(opts, true)
}

func download(opts Options, comment bool) ([]string, error) {
	st := &downloadState{
		ctx:              opts.Context,
		runner:           opts.Runner,
		log:              opts.Log,
		onProcessStarted: opts.OnProcessStarted,
	}
	if st.ctx == nil {
		st.ctx = context.Background()
	}
	if st.runner == nil {
		st.runner = procRunner{}
	}
	if strings.TrimSpace(opts.URL) == "" || len(opts.Tracks) == 0 {
		return nil, errors.New("下载需要嗅探链接及至少一条轨道")
	}
	prepareMessage := "正在准备字幕下载"
	if comment {
		prepareMessage = "正在准备评论下载"
	}
	if err := st.checkpoint(prepareMessage); err != nil {
		return nil, err
	}
	output, err := filepath.Abs(opts.OutputDir)
	if err != nil {
		return nil, err
	}
	var root string
	if opts.Workspace == "" {
		if err := os.MkdirAll(output, 0o755); err != nil {
			return nil, err
		}
		root = output
	} else {
		workspace, err := filepath.Abs(opts.Workspace)
		if err != nil {
			return nil, err
		}
		resolved, err := filepath.EvalSymlinks(workspace)
		if err != nil {
			return nil, err
		}
		info, err := os.Stat(resolved)
		if err != nil {
			return nil, err
		}
		if !info.IsDir() {
			return nil, errors.New("workspace 必须为任务独占目录")
		}
		root = resolved
	}
	staging, err := os.MkdirTemp(root, "._subtitle_")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(staging)
	exports := filepath.Join(staging, "exports")
	if err := os.MkdirAll(exports, 0o755); err != nil {
		return nil, err
	}
	files := []string{}
	seenIdentities := map[[3]string]bool{}
	for index, track := range opts.Tracks {
		identity := [3]string{track.Bucket, track.Source, track.Language}
		if seenIdentities[identity] {
			return nil, errors.New("不能重复选择同一字幕轨道")
		}
		seenIdentities[identity] = true
		noun := "字幕"
		if comment {
			noun = "评论"
		}
		display := track.Name
		if display == "" {
			display = track.Language
		}
		if err := st.checkpoint(fmt.Sprintf("正在下载%s轨道 (%d/%d): %s", noun, index+1, len(opts.Tracks), display)); err != nil {
			return nil, err
		}
		sourceRoot := filepath.Join(staging, fmt.Sprintf("track_%d", index))
		if err := os.MkdirAll(sourceRoot, 0o755); err != nil {
			return nil, err
		}
		source, ext, err := fetchTrack(st, opts.URL, track, sourceRoot, opts.Remote, comment)
		if err != nil {
			return nil, err
		}
		targetBase := filepath.Join(exports, basename(track))
		if comment {
			if err := st.checkpoint("正在导出原始评论: " + ext); err != nil {
				return nil, err
			}
			target := targetBase + "." + ext
			if err := copyFile(source, target); err != nil {
				return nil, err
			}
			files = append(files, target)
		} else {
			exported, err := exportTrack(st, source, ext, opts.Formats, targetBase)
			if err != nil {
				return nil, err
			}
			files = append(files, exported...)
		}
		if opts.OnProgress != nil {
			opts.OnProgress(float64(index+1) * 100 / float64(len(opts.Tracks)))
		}
	}
	saveMessage := "正在保存字幕产物"
	if comment {
		saveMessage = "正在保存评论产物"
	}
	if err := st.checkpoint(saveMessage); err != nil {
		return nil, err
	}
	destinations := make([]string, 0, len(files))
	for _, source := range files {
		name := filepath.Base(source)
		ext := filepath.Ext(name)
		stem := strings.TrimSuffix(name, ext)
		destination := filepath.Join(root, name)
		for counter := 1; ; counter++ {
			if _, err := os.Stat(destination); err != nil {
				break
			}
			destination = filepath.Join(root, fmt.Sprintf("%s_%d%s", stem, counter, ext))
		}
		if err := os.Rename(source, destination); err != nil {
			return nil, err
		}
		destinations = append(destinations, destination)
	}
	return destinations, nil
}

func fetchTrack(st *downloadState, rawURL string, track Track, root string, remote, comment bool) (string, string, error) {
	language := track.Language
	bucket := track.Bucket
	if bucket == "" {
		if track.Source == SourceAutomatic {
			bucket = BucketAutomaticCaptions
		} else {
			bucket = BucketSubtitles
		}
	}
	available := track.Formats
	valid := language != "" && !strings.Contains(language, ",") &&
		(bucket == BucketSubtitles || bucket == BucketAutomaticCaptions) && len(available) > 0
	if valid {
		for _, ext := range available {
			if !extRe.MatchString(ext) {
				valid = false
				break
			}
		}
	}
	if !valid {
		return "", "", errors.New("无效的字幕轨道")
	}
	if comment != (track.Source == SourceComment) {
		return "", "", errors.New("字幕与评论轨道不能混用")
	}
	if track.Source != SourcePlatform && track.Source != SourceAutomatic && track.Source != SourceComment {
		return "", "", errors.New("无效的字幕来源")
	}
	if track.Source == SourcePlatform && bucket != BucketSubtitles {
		return "", "", errors.New("平台字幕来源与原始桶不匹配")
	}
	preferences := []string{"vtt", "srt", "ass", "ssa", "ttml", "srv3", "srv2", "srv1", "json3"}
	if comment {
		preferences = []string{"json", "xml"}
	}
	chosen := []string{}
	for _, ext := range preferences {
		if containsString(available, ext) {
			chosen = append(chosen, ext)
		}
	}
	if len(chosen) == 0 {
		if comment {
			return "", "", errors.New("评论轨道没有可用的原始 JSON/XML 格式")
		}
		chosen = append(chosen, available...)
	}
	manifest := filepath.Join(root, "requested_subtitles.jsonl")
	switches := []string{"--write-subs", "--no-write-auto-subs"}
	if bucket == BucketAutomaticCaptions {
		switches = []string{"--write-auto-subs", "--no-write-subs"}
	}
	args := []string{"--ignore-config", "--no-playlist", "--skip-download", "--no-simulate", "--newline"}
	args = append(args, switches...)
	args = append(args, "--sub-langs", "^"+pythonRegexEscape(language)+"$", "--sub-format", strings.Join(chosen, "/"), "-o", filepath.Join(root, "source.%(ext)s"))
	if remote {
		args = append(args, "--remote-components", "ejs:github")
	}
	args = append(args, rawURL)
	cmd, err := buildYtDlpCmd(args)
	if err != nil {
		return "", "", err
	}
	if err := runYtDlp(st, cmd, manifest); err != nil {
		return "", "", err
	}
	path, ext, err := readManifest(manifest, language, available, root)
	if err != nil {
		return "", "", err
	}
	if comment && ext != "json" && ext != "xml" {
		return "", "", errors.New("评论必须保留原始 JSON/XML 格式")
	}
	return path, ext, nil
}

func containsString(items []string, target string) bool {
	for _, item := range items {
		if item == target {
			return true
		}
	}
	return false
}

func runYtDlp(st *downloadState, cmd []string, manifest string) error {
	if len(cmd) == 0 {
		return errors.New("yt-dlp 命令为空")
	}
	if err := st.ctx.Err(); err != nil {
		return err
	}
	final := make([]string, 0, len(cmd)+7)
	final = append(final, cmd[0], "-v", "--encoding", "utf-8")
	final = append(final, cmd[1:]...)
	final = append(final, "--print-to-file", "after_video:%(requested_subtitles)j", manifest)
	var mu sync.Mutex
	var cancelErr error
	var errorLines []string
	diag := []string{}
	onLine := func(line string) error {
		ls := strings.TrimSpace(line)
		if ls == "" {
			return nil
		}
		mu.Lock()
		diag = append(diag, ls)
		if len(diag) > 300 {
			diag = diag[len(diag)-300:]
		}
		mu.Unlock()
		if st.log != nil && !isYtDlpNoise(ls) {
			if err := st.log(ls); err != nil {
				mu.Lock()
				if cancelErr == nil {
					cancelErr = err
				}
				mu.Unlock()
				return err
			}
		}
		lower := strings.ToLower(ls)
		if strings.HasPrefix(lower, "error") || strings.Contains(lower, ": error") || strings.HasPrefix(lower, "warning") {
			clean := strings.ReplaceAll(ls, "\r", "")
			if clean != "" {
				mu.Lock()
				found := false
				for _, existing := range errorLines {
					if existing == clean {
						found = true
						break
					}
				}
				if !found {
					errorLines = append(errorLines, clean)
					if len(errorLines) > 20 {
						errorLines = errorLines[len(errorLines)-20:]
					}
				}
				mu.Unlock()
			}
		}
		return nil
	}
	var onStart func(int)
	if st.onProcessStarted != nil {
		onStart = st.onProcessStarted
	}
	code, _, runErr := st.runner.Run(st.ctx, final, onLine, onStart)
	mu.Lock()
	ce := cancelErr
	errs := append([]string(nil), errorLines...)
	diagCopy := append([]string(nil), diag...)
	mu.Unlock()
	if ce != nil {
		return ce
	}
	if err := st.ctx.Err(); err != nil {
		return err
	}
	if code == 0 && runErr == nil {
		return nil
	}
	dumpDiagnostics(st.log, diagCopy)
	if containsSignIn(errs) {
		return errors.New("YouTube 要求登录确认（未登录/被反爬拦截）：建议导入 Cookies 后重试")
	}
	if runErr != nil {
		return fmt.Errorf("yt-dlp 执行失败: %w", runErr)
	}
	return fmt.Errorf("yt-dlp 执行失败: %s", buildYtDlpError(code, errs))
}

func runFFmpeg(st *downloadState, cmd []string) error {
	if len(cmd) == 0 {
		return errors.New("ffmpeg 命令为空")
	}
	if err := st.ctx.Err(); err != nil {
		return err
	}
	var mu sync.Mutex
	var cancelErr error
	onLine := func(line string) error {
		if st.log == nil {
			return nil
		}
		if err := st.log(strings.TrimSpace(line)); err != nil {
			mu.Lock()
			if cancelErr == nil {
				cancelErr = err
			}
			mu.Unlock()
			return err
		}
		return nil
	}
	var onStart func(int)
	if st.onProcessStarted != nil {
		onStart = st.onProcessStarted
	}
	code, tail, runErr := st.runner.Run(st.ctx, cmd, onLine, onStart)
	mu.Lock()
	ce := cancelErr
	mu.Unlock()
	if ce != nil {
		return ce
	}
	if err := st.ctx.Err(); err != nil {
		return err
	}
	if runErr != nil {
		return fmt.Errorf("ffmpeg 执行失败: %w", runErr)
	}
	if code != 0 {
		return fmt.Errorf("ffmpeg 执行失败: 退出码 %d: %s", code, strings.TrimSpace(tail))
	}
	return nil
}

func readManifest(manifest, language string, available []string, root string) (string, string, error) {
	info, err := os.Stat(manifest)
	if err != nil || !info.Mode().IsRegular() {
		return "", "", errors.New("yt-dlp 未返回字幕清单，所选字幕可能已不可用")
	}
	data, err := os.ReadFile(manifest)
	if err != nil {
		return "", "", fmt.Errorf("字幕清单无效: %v", err)
	}
	text := strings.ReplaceAll(string(data), "\r\n", "\n")
	text = strings.ReplaceAll(text, "\r", "\n")
	lines := []string{}
	for _, line := range strings.Split(text, "\n") {
		if strings.TrimSpace(line) != "" {
			lines = append(lines, line)
		}
	}
	if len(lines) != 1 {
		return "", "", errors.New("字幕清单无效: 需要单个视频的字幕清单")
	}
	var rawMap map[string]json.RawMessage
	if err := json.Unmarshal([]byte(lines[0]), &rawMap); err != nil {
		return "", "", fmt.Errorf("字幕清单无效: %v", err)
	}
	if rawMap == nil {
		return "", "", errors.New("字幕清单无效: 字幕语言不完整或不匹配")
	}
	rawEntry, ok := rawMap[language]
	if len(rawMap) != 1 || !ok {
		return "", "", errors.New("字幕清单无效: 字幕语言不完整或不匹配")
	}
	var entry map[string]json.RawMessage
	if err := json.Unmarshal(rawEntry, &entry); err != nil || entry == nil {
		return "", "", errors.New("字幕清单无效: 字幕清单条目不是对象")
	}
	rawExt, ok := entry["ext"]
	if !ok {
		return "", "", errors.New("字幕清单无效: 字幕清单条目缺少 ext")
	}
	var ext string
	if err := json.Unmarshal(rawExt, &ext); err != nil {
		return "", "", errors.New("字幕清单无效: 字幕清单条目缺少 ext")
	}
	ext = strings.ToLower(ext)
	if !extRe.MatchString(ext) || !containsString(available, ext) {
		return "", "", errors.New("字幕清单无效: 字幕实际格式与嗅探结果不匹配")
	}
	rawPath, ok := entry["filepath"]
	if !ok {
		return "", "", errors.New("字幕清单缺少文件路径")
	}
	var rawFilepath string
	if err := json.Unmarshal(rawPath, &rawFilepath); err != nil {
		return "", "", errors.New("字幕清单缺少文件路径")
	}
	path, err := containedFile(rawFilepath, root)
	if err != nil {
		return "", "", err
	}
	if strings.ToLower(filepath.Ext(path)) != "."+ext {
		return "", "", errors.New("字幕清单无效: 字幕路径扩展名与实际格式不匹配")
	}
	return path, ext, nil
}

const containmentError = "字幕源文件必须位于独占 workspace 内且存在非空"

func containedFile(raw, root string) (string, error) {
	if raw == "" {
		return "", errors.New("字幕清单缺少文件路径")
	}
	rootAbs, err := filepath.Abs(root)
	if err != nil {
		return "", err
	}
	resolvedRoot, err := filepath.EvalSymlinks(rootAbs)
	if err != nil {
		return "", err
	}
	abs, err := filepath.Abs(raw)
	if err != nil {
		return "", errors.New(containmentError)
	}
	resolved, err := filepath.EvalSymlinks(abs)
	if err != nil || !pathWithin(resolvedRoot, resolved) {
		return "", errors.New(containmentError)
	}
	info, err := os.Stat(resolved)
	if err != nil || !info.Mode().IsRegular() || info.Size() == 0 {
		return "", errors.New(containmentError)
	}
	return resolved, nil
}

func pathWithin(root, candidate string) bool {
	rel, err := filepath.Rel(root, candidate)
	if err != nil {
		return false
	}
	if rel == "." {
		return true
	}
	return rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) && !filepath.IsAbs(rel)
}

func copyFile(source, target string) error {
	in, err := os.Open(source)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.Create(target)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}

func exportTrack(st *downloadState, source, ext string, formats []string, targetBase string) ([]string, error) {
	if ext != "srt" && ext != "vtt" {
		if err := st.checkpoint("正在本地转换字幕源格式: " + ext); err != nil {
			return nil, err
		}
		normalized := filepath.Join(filepath.Dir(source), "normalized.vtt")
		ffmpeg := findFFmpeg()
		cmd := []string{ffmpeg, "-nostdin", "-y", "-i", source, normalized}
		if err := runFFmpeg(st, cmd); err != nil {
			return nil, err
		}
		checked, err := containedFile(normalized, filepath.Dir(source))
		if err != nil {
			return nil, err
		}
		source = checked
	}
	if err := st.checkpoint("正在解析字幕文本"); err != nil {
		return nil, err
	}
	cues, err := readCues(source)
	if err != nil {
		return nil, err
	}
	outputs := make([]string, 0, len(formats))
	for _, format := range formats {
		if err := st.checkpoint("正在导出字幕: " + format); err != nil {
			return nil, err
		}
		target := targetBase + "." + format
		var text string
		if format == "txt" {
			parts := make([]string, len(cues))
			for i, c := range cues {
				parts[i] = c.payload
			}
			text = strings.Join(parts, "\n\n") + "\n"
		} else {
			separator := byte('.')
			if format == "srt" {
				separator = ','
			}
			blocks := make([]string, 0, len(cues))
			for i, c := range cues {
				timing := formatTimestamp(c.start, separator) + " --> " + formatTimestamp(c.end, separator)
				block := timing + "\n" + escapePayload(c.payload)
				if format == "srt" {
					block = strconv.Itoa(i+1) + "\n" + block
				}
				blocks = append(blocks, block)
			}
			text = strings.Join(blocks, "\n\n") + "\n"
			if format == "vtt" {
				text = "WEBVTT\n\n" + text
			}
		}
		if err := os.WriteFile(target, []byte(text), 0o644); err != nil {
			return nil, err
		}
		outputs = append(outputs, target)
	}
	return outputs, nil
}

func bucketOrDefault(track Track) string {
	if track.Bucket != "" {
		return track.Bucket
	}
	if track.Source == SourceAutomatic {
		return BucketAutomaticCaptions
	}
	return BucketSubtitles
}

func sanitizeStem(s string) string {
	var b strings.Builder
	previousUnsafe := false
	for _, r := range s {
		if r == '-' || r == '_' || unicode.IsLetter(r) || unicode.IsNumber(r) {
			b.WriteRune(r)
			previousUnsafe = false
		} else if !previousUnsafe {
			b.WriteByte('_')
			previousUnsafe = true
		}
	}
	return b.String()
}

func basename(track Track) string {
	key := track.Key
	if key == "" {
		key = bucketOrDefault(track) + ":" + track.Language
	}
	sum := sha256.Sum256([]byte(key))
	digest := hex.EncodeToString(sum[:])[:10]
	title := track.Title
	if title == "" {
		title = "subtitles"
	}
	label := strings.Trim(truncateRunes(sanitizeStem(title), 65), "_")
	if label == "" {
		label = "subtitles"
	}
	language := truncateRunes(sanitizeStem(track.Language), 35)
	return fmt.Sprintf("%s_%s_%s_%s", label, track.Source, language, digest)
}
