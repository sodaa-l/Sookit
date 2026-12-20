package gifconv

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
)

const (
	defaultAria2CConnections   = 16
	defaultConcurrentFragments = 8
)

var mediaSuffixRe = regexp.MustCompile(`/(?:video|photo)/\d+`)

// Lines that the legacy run_ytdlp treated as noise under -v (and kept only in
// its 300-line diagnostics buffer).
var ffmpegTagRe = regexp.MustCompile(`^\[[^\]\s]+ @ [0-9a-fA-F]+\]`)
var ytdlpNoisePrefixes = []string{"frame=", "size=", "video:", "audio:", "subtitle:", "other streams:", "global headers:", "muxing overhead:"}

func isYTDLPNoise(line string) bool {
	if strings.HasPrefix(line, "[debug]") || ffmpegTagRe.MatchString(line) {
		return true
	}
	for _, p := range ytdlpNoisePrefixes {
		if strings.HasPrefix(line, p) {
			return true
		}
	}
	return false
}

func dumpYTDLPDiagnostics(o *Options, diag []string) {
	if o == nil || o.Log == nil || len(diag) == 0 {
		return
	}
	o.Log("↓ yt-dlp 详细输出尾部（诊断）：")
	start := len(diag) - 40
	if start < 0 {
		start = 0
	}
	for _, ln := range diag[start:] {
		o.Log("  " + truncateRunes(ln, 280))
	}
}

func buildYTDLPError(code int, errLines []string) string {
	detail := ""
	for _, el := range errLines {
		if strings.HasPrefix(strings.ToLower(el), "error") {
			detail = " 错误: " + truncateRunes(el, 200)
			break
		}
	}
	return fmt.Sprintf("yt-dlp 退出码: %d，目标文件不存在或不完整%s", code, detail)
}

// RunYTDLP runs yt-dlp with args using the legacy build_ytdlp_cmd base plus
// run_ytdlp's -v, --encoding utf-8 and --print-to-file after_move:filepath
// instrumentation. Output lines are filtered like run_ytdlp (debug/ffmpeg
// noise is buffered for failure diagnostics only), Options.OnProcess is
// registered and Options.Context cancels by killing the process tree. It
// returns the existing files yt-dlp reported (falling back to the last
// Destination/Merger path when the print file is empty).
func RunYTDLP(opts Options, args ...string) ([]string, error) {
	o := opts
	o.Context = normalizeCtx(o.Context)
	argv, err := BuildYTDLPCmd(&o, args...)
	if err != nil {
		return nil, err
	}
	return runYTDLPDownload(o.Context, &o, argv)
}

func runYTDLPDownload(ctx context.Context, o *Options, argv []string) ([]string, error) {
	if len(argv) == 0 {
		return nil, errors.New("yt-dlp 执行失败: 空命令")
	}
	ctx = normalizeCtx(ctx)
	tmpf, err := os.CreateTemp("", "sookit_gif_ytdlp_*.path")
	if err != nil {
		return nil, fmt.Errorf("yt-dlp 执行失败: %v", err)
	}
	tmpPath := tmpf.Name()
	_ = tmpf.Close()
	defer os.Remove(tmpPath)

	finalArgv := make([]string, 0, len(argv)+5)
	finalArgv = append(finalArgv, argv[0], "-v", "--encoding", "utf-8")
	finalArgv = append(finalArgv, argv[1:]...)
	finalArgv = append(finalArgv, "--print-to-file", "after_move:filepath", tmpPath)

	var mu sync.Mutex
	diag := make([]string, 0, 64)
	errorLines := make([]string, 0, 8)
	lastDest := ""
	handler := func(ls string) {
		mu.Lock()
		diag = append(diag, ls)
		if len(diag) > 300 {
			diag = diag[len(diag)-300:]
		}
		mu.Unlock()
		if o.Log != nil && !isYTDLPNoise(ls) {
			o.Log(ls)
		}
		lower := strings.ToLower(ls)
		if strings.HasPrefix(lower, "error") || strings.Contains(lower, ": error") || strings.HasPrefix(lower, "warning") {
			clean := strings.ReplaceAll(ls, "\r", "")
			if clean != "" {
				mu.Lock()
				found := false
				for _, e := range errorLines {
					if e == clean {
						found = true
						break
					}
				}
				if !found {
					errorLines = append(errorLines, clean)
					if len(errorLines) > 20 {
						errorLines = errorLines[1:]
					}
				}
				mu.Unlock()
			}
		}
		for _, prefix := range []string{"[download] Destination: ", "[Merger] Merging formats into ", "[ExtractAudio] Destination: "} {
			if idx := strings.Index(ls, prefix); idx >= 0 {
				raw := strings.Trim(strings.TrimSpace(ls[idx+len(prefix):]), "\"")
				if raw != "" {
					mu.Lock()
					lastDest = raw
					mu.Unlock()
				}
			}
		}
	}

	exit, _, canceled, runErr := runStreaming(ctx, finalArgv, handler, o.OnProcess)

	outputPaths := make([]string, 0, 1)
	if data, rerr := os.ReadFile(tmpPath); rerr == nil {
		for _, raw := range strings.Split(string(data), "\n") {
			p := strings.TrimSpace(strings.TrimRight(raw, "\r"))
			if p != "" && isFile(p) {
				outputPaths = append(outputPaths, p)
			}
		}
	}
	mu.Lock()
	lastDestCopy := lastDest
	errCopy := append([]string(nil), errorLines...)
	diagCopy := append([]string(nil), diag...)
	mu.Unlock()
	if len(outputPaths) == 0 && lastDestCopy != "" && isFile(lastDestCopy) {
		outputPaths = []string{lastDestCopy}
	}

	if canceled || runErr != nil {
		if cerr := ctx.Err(); cerr != nil {
			return nil, fmt.Errorf("yt-dlp 执行失败: %w", cerr)
		}
		return nil, fmt.Errorf("yt-dlp 执行失败: %v", runErr)
	}
	if exit.Err != nil {
		return nil, fmt.Errorf("yt-dlp 执行失败: %v", exit.Err)
	}
	if exit.Code != 0 {
		allPresent := len(outputPaths) > 0
		for _, p := range outputPaths {
			st, serr := os.Stat(p)
			if serr != nil || st.Size() <= 0 {
				allPresent = false
				break
			}
		}
		if allPresent {
			if o.Log != nil {
				o.Log(fmt.Sprintf("⚠ yt-dlp 退出码: %d（但目标文件存在，视为成功）", exit.Code))
			}
		} else {
			dumpYTDLPDiagnostics(o, diagCopy)
			for _, el := range errCopy {
				if strings.Contains(strings.ToLower(el), "sign in to confirm") {
					return nil, errors.New("YouTube 要求登录确认（未登录/被反爬拦截）：建议导入 Cookies 后重试")
				}
			}
			return nil, fmt.Errorf("yt-dlp 执行失败: %s", buildYTDLPError(exit.Code, errCopy))
		}
	}
	return outputPaths, nil
}

// gifOutputPath builds the GIF path from the downloaded MP4 stem, stripping the
// legacy illegal filename characters and picking stem.gif, stem_2.gif, ...
func gifOutputPath(outDir, mp4 string) string {
	base := filepath.Base(mp4)
	stem := base
	if idx := strings.LastIndex(base, "."); idx > 0 {
		stem = base[:idx]
	}
	var b strings.Builder
	for _, r := range stem {
		switch r {
		case '\\', '/', ':', '*', '?', '"', '<', '>', '|':
			continue
		}
		b.WriteRune(r)
	}
	stem = strings.TrimSpace(b.String())
	if stem == "" {
		stem = "gif"
	}
	cand := filepath.Join(outDir, stem+".gif")
	n := 1
	for exists(cand) {
		n++
		cand = filepath.Join(outDir, fmt.Sprintf("%s_%d.gif", stem, n))
	}
	return cand
}

// DownloadAndConvert mirrors Functions.download_and_convert_gif: strip a
// /video/N or /photo/N suffix, classify entries, optionally filter by
// SelectedIndexes, download the selected gif/video entries with yt-dlp into a
// private temp dir, convert each to GIF in outputDir (unique names from _2),
// and return the Results in download order. On failure already-downloaded
// MP4s are moved to outputDir and the temp dir is removed before the original
// error is returned. Progress maps each conversion's 0..100 into 30..100,
// split evenly across files; the download phase reports nothing.
func DownloadAndConvert(url, outputDir string, opts Options) ([]Result, error) {
	o := opts
	o.Quality = canonicalQuality(o.Quality)
	o.Context = normalizeCtx(o.Context)
	ctx := o.Context
	tools := LocateTools(&o)
	if tools.YTDLP == "" {
		return nil, ErrYTDLPNotFound
	}
	url = strings.TrimSpace(url)
	if url == "" {
		return nil, errors.New("链接为空")
	}
	if outputDir == "" {
		return nil, errors.New("未指定输出目录")
	}
	cleanURL := mediaSuffixRe.ReplaceAllString(url, "")
	if cleanURL != url {
		o.logf("链接含媒体序号后缀，已剥离: %s", cleanURL)
	}
	if err := os.MkdirAll(outputDir, 0o755); err != nil {
		return nil, fmt.Errorf("无法创建输出目录 %s: %v", outputDir, err)
	}

	o.logf("[GIF] ① 正在识别动图/视频条目（yt-dlp）...")
	info, err := fetchInfo(ctx, &o, cleanURL)
	if err != nil {
		if cerr := ctx.Err(); cerr != nil {
			return nil, cerr
		}
		return nil, fmt.Errorf("识别动图条目失败: %v", err)
	}
	entries := truthfulEntries(info)
	if len(entries) == 0 {
		entries = []map[string]any{info}
	}
	kinds := make(map[int]string, len(entries))
	convertible := make([]int, 0, len(entries))
	for i, entry := range entries {
		kind := EntryKind(entry)
		kinds[i+1] = kind
		if kind != KindNone {
			convertible = append(convertible, i+1)
		}
	}
	if len(convertible) == 0 {
		return nil, errors.New("该链接没有动图或视频（推文只含图片），已跳过")
	}
	var downloadable []int
	if len(o.SelectedIndexes) > 0 {
		wanted := make(map[int]bool, len(o.SelectedIndexes))
		for _, idx := range o.SelectedIndexes {
			wanted[idx] = true
		}
		for _, idx := range convertible {
			if wanted[idx] {
				downloadable = append(downloadable, idx)
			}
		}
		if len(downloadable) == 0 {
			return nil, errors.New("选中的条目无法转换（可能链接已更换），请重新解析")
		}
		skipped := len(convertible) - len(downloadable)
		if skipped > 0 {
			o.logf("[GIF] 已按选择过滤：跳过 %d 个未选中的条目", skipped)
		}
	} else {
		downloadable = convertible
	}
	nGif, nVideo := 0, 0
	for _, idx := range downloadable {
		switch kinds[idx] {
		case KindGIF:
			nGif++
		case KindVideo:
			nVideo++
		}
	}
	var extraArgs []string
	if len(downloadable) < len(entries) {
		parts := make([]string, len(downloadable))
		for i, idx := range downloadable {
			parts[i] = strconv.Itoa(idx)
		}
		extraArgs = []string{"--playlist-items", strings.Join(parts, ",")}
		o.logf("[GIF] 共 %d 个条目，将下载 %d 个（动图 %d 个、视频 %d 个）", len(entries), len(downloadable), nGif, nVideo)
	} else {
		o.logf("[GIF] 共 %d 个条目，全部下载（动图 %d 个、视频 %d 个）", len(entries), nGif, nVideo)
	}
	if nVideo > 0 {
		o.logf("[GIF] 注意：其中 %d 个为普通视频，转 GIF 可能体积较大、耗时较长", nVideo)
	}

	tmpDir, err := os.MkdirTemp("", "sookit_gif_dl_")
	if err != nil {
		return nil, fmt.Errorf("无法创建临时目录: %v", err)
	}
	defer os.RemoveAll(tmpDir)

	var mp4s []string
	results, runErr := func() ([]Result, error) {
		o.logf("[GIF] ② 开始下载动图（yt-dlp）...")
		args := []string{"-f", "b[ext=mp4]/b", "-o", filepath.Join(tmpDir, "%(title)s.%(ext)s"), "--newline", "--no-overwrites", "--no-check-formats"}
		concurrent := o.ConcurrentFragments
		if concurrent == 0 {
			concurrent = defaultConcurrentFragments
		}
		if concurrent > 1 {
			args = append(args, "-N", strconv.Itoa(concurrent))
		}
		args = append(args, extraArgs...)
		args = append(args, cleanURL)
		useAria := true
		if o.UseAria2C != nil {
			useAria = *o.UseAria2C
		}
		if useAria {
			if tools.Aria2C != "" {
				conns := o.Aria2CConnections
				if conns == 0 {
					conns = defaultAria2CConnections
				}
				args = append(args, "--downloader", tools.Aria2C, "--downloader-args", fmt.Sprintf("aria2c:-x %d -s %d", conns, conns))
				o.logf("使用 aria2c 下载（项目内置），连接数: %d", conns)
			} else {
				o.logf("警告: aria2c.exe 不存在，使用默认下载器")
			}
		}
		if o.Log == nil {
			args = append(args, "-q")
		}
		if displayArgv, aerr := BuildYTDLPCmd(&o, args...); aerr == nil {
			o.logf("运行: %s", strings.Join(displayArgv, " "))
		}
		downloaded, derr := RunYTDLP(o, args...)
		if derr != nil {
			return nil, derr
		}
		for _, p := range downloaded {
			if p != "" && isFile(p) {
				mp4s = append(mp4s, p)
			}
		}
		if len(mp4s) == 0 {
			return nil, errors.New("下载完成但未找到文件")
		}
		o.logf("[GIF] ③ 下载完成，共 %d 个动图，开始转码", len(mp4s))

		nFiles := len(mp4s)
		gifs := make([]Result, 0, nFiles)
		for i, mp4 := range mp4s {
			if cerr := ctx.Err(); cerr != nil {
				return nil, cerr
			}
			lo := 30.0 + 70.0*float64(i)/float64(nFiles)
			hi := 30.0 + 70.0*float64(i+1)/float64(nFiles)
			gifPath := gifOutputPath(outputDir, mp4)
			if nFiles > 1 {
				o.logf("[GIF] 转码第 %d/%d 个: %s", i+1, nFiles, filepath.Base(mp4))
			}
			copts := o
			userProgress := o.OnProgress
			copts.OnProgress = func(p float64) {
				if userProgress != nil {
					p = clampPct(p)
					userProgress(lo + (hi-lo)*p/100.0)
				}
			}
			res, cerr := ConvertToGIF(mp4, gifPath, copts)
			if cerr != nil {
				return nil, cerr
			}
			gifs = append(gifs, res)
		}
		return gifs, nil
	}()
	if runErr != nil {
		kept := make([]string, 0, len(mp4s))
		for _, p := range mp4s {
			if p == "" || !isFile(p) {
				continue
			}
			dst := filepath.Join(outputDir, filepath.Base(p))
			if merr := publishFile(p, dst); merr != nil {
				continue
			}
			kept = append(kept, dst)
		}
		if len(kept) > 0 {
			names := make([]string, len(kept))
			for i, k := range kept {
				names[i] = filepath.Base(k)
			}
			o.logf("[GIF] 任务失败，源 MP4 已保留在输出目录: %s", strings.Join(names, ", "))
		}
		return nil, runErr
	}
	return results, nil
}

// DownloadAndConvertPaths mirrors the legacy return shape: a single string
// path when one GIF was produced, or a []string when several were produced.
// DownloadAndConvert is the typed alternative returning []Result.
func DownloadAndConvertPaths(url, outputDir string, opts Options) (any, error) {
	results, err := DownloadAndConvert(url, outputDir, opts)
	if err != nil {
		return nil, err
	}
	if len(results) == 1 {
		return results[0].Path, nil
	}
	paths := make([]string, len(results))
	for i, r := range results {
		paths[i] = r.Path
	}
	return paths, nil
}
