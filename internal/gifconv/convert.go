package gifconv

import (
	"context"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
)

// ConvertToGIF converts video into output (GIF) and returns metadata about the
// chosen result. The zero Options value behaves like the legacy default
// (quality HIGH, fps cap 30, 1.3 MAE threshold, 24-colour floor).
//
// Custom takes precedence over Quality: custom params are validated and the
// encode is a single custom pass. BEST encodes once at source size and 256
// colours; LOW/STANDARD/HIGH run analysis frames, MAE colour choice, a 320px
// trial for BPP, up to five width rounds within the soft budget, then colour
// upgrades when the width reached the source and budget remains. If no width
// fits, the smallest over-budget candidate is still delivered (Result.Fallback).
func ConvertToGIF(video, output string, opts Options) (Result, error) {
	o := opts
	o.Quality = canonicalQuality(o.Quality)
	if o.FPSCap == 0 {
		o.FPSCap = DefaultFPSCap
	}
	if o.QuantThreshold == 0 {
		o.QuantThreshold = DefaultQuantThreshold
	}
	if o.MinColors == 0 {
		o.MinColors = DefaultMinColors
	}
	if o.Context == nil {
		o.Context = context.Background()
	}
	ctx := o.Context
	var zero Result

	if video == "" || !isFile(video) {
		return zero, fmt.Errorf("输入文件不存在: %s", video)
	}
	if output == "" {
		return zero, errors.New("未指定输出路径")
	}

	isCustom := o.Custom != nil
	isBest := o.Quality == QualityBest && !isCustom
	quality := o.Quality
	fpsCap := o.FPSCap
	dither := DitherNone
	var custom CustomParams
	if isCustom {
		custom = *o.Custom
		if err := custom.Validate(); err != nil {
			return zero, err
		}
		quality = QualityCustom
		fpsCap = custom.FpsCap
		dither = custom.DitherOrDefault()
	} else {
		if quality != QualityLow && quality != QualityStandard && quality != QualityHigh && quality != QualityBest {
			return zero, fmt.Errorf("未知的编码质量档位: '%s'（应为 %s / %s / %s / %s）",
				quality, QualityLow, QualityStandard, QualityHigh, QualityBest)
		}
		if math.IsNaN(o.FPSCap) || math.IsInf(o.FPSCap, 0) || o.FPSCap <= 0 {
			return zero, fmt.Errorf("帧率上限必须为正数，当前: %s", pyFloat(o.FPSCap))
		}
		if o.Dither != "" {
			if !validDither(o.Dither) {
				return zero, fmt.Errorf("未知 dither 算法: '%s'（应为 %s）", o.Dither, strings.Join(DitherChoices[:], " / "))
			}
			dither = o.Dither
		}
	}

	var budget int64
	var maxMB float64
	if !isBest && !isCustom {
		if o.MaxMB != nil {
			maxMB = *o.MaxMB
			if math.IsNaN(maxMB) || math.IsInf(maxMB, 0) || maxMB <= 0 {
				return zero, errors.New("体积上界必须大于 0")
			}
		} else {
			maxMB, _ = QualityBudgetMB(quality)
		}
		budget = int64(maxMB * 1024 * 1024)
		if budget <= 0 {
			return zero, errors.New("体积上界必须大于 0")
		}
	}

	absOut, err := filepath.Abs(output)
	if err != nil {
		return zero, fmt.Errorf("无法解析输出路径 %s: %v", output, err)
	}
	outDir := filepath.Dir(absOut)
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		return zero, fmt.Errorf("无法创建输出目录 %s: %v", outDir, err)
	}
	tmpDir, err := os.MkdirTemp("", "sookit_gif_")
	if err != nil {
		return zero, fmt.Errorf("无法创建临时目录: %v", err)
	}
	defer os.RemoveAll(tmpDir)

	prog := &progress{cb: o.OnProgress}
	tools := LocateTools(&o)
	if cerr := ctx.Err(); cerr != nil {
		return zero, cerr
	}

	// ---- ① probe source ----
	info, err := probeVideo(ctx, &o, tools, video)
	if err != nil {
		return zero, err
	}
	o.logf("[GIF] 源: %s %d×%d · %.2ffps · %d 帧 · %.2fs · %.2f MB",
		info.Codec, info.W, info.H, info.FPS, info.Frames, info.Dur, mbOf(info.Size))
	prog.set(8)

	// fps is locked identically for every mode (custom uses its own cap).
	fpsOut := lockFPS(info.FPS, fpsCap)
	rule := "≤上限，保持源帧率"
	if info.FPS > fpsCap {
		rule = fmt.Sprintf("超过上限，锁在 %sfps", fmtFPS(fpsCap))
	}
	o.logf("[GIF] ① 帧率锁定: 源 %.2ffps → %sfps（%s）", info.FPS, fmtFPS(fpsOut), rule)
	o.logf("[GIF] 质量档位: %s", quality)

	if isBest {
		colorsFinal := FinalColors
		bw, bh := info.W, info.H
		o.logf("[GIF] 最佳质量: 源分辨率 %d×%d · 256 色 · 不限制体积", bw, bh)
		prog.set(30)
		bestOut := filepath.Join(tmpDir, fmt.Sprintf("best_%dx%d.gif", bw, bh))
		bestPal := filepath.Join(tmpDir, "pal_best.png")
		sz, err := encodeGIF(ctx, &o, tools, video, bestOut, bw, bh, fpsOut, colorsFinal, bestPal, dither)
		if err != nil {
			return zero, err
		}
		o.logf("[GIF] 编码完成: %d×%d · %d 色 · %.2f MB", bw, bh, colorsFinal, mbOf(sz))
		prog.set(95)
		return finalize(ctx, &o, candidate{w: bw, h: bh, sz: sz, path: bestOut}, output, absOut,
			fpsOut, colorsFinal, quality, dither, 0, true, false, prog)
	}

	if isCustom {
		cw := min(custom.Width, info.W)
		if cw < custom.Width {
			o.logf("[GIF] 自定义宽度 %d 超过源宽度，收敛到源宽度 %d", custom.Width, cw)
		}
		ch := even(float64(cw*info.H) / float64(info.W))
		o.logf("[GIF] 自定义: %d×%d · %d 色 · dither=%s · 不限制体积", cw, ch, custom.Colors, dither)
		prog.set(30)
		custOut := filepath.Join(tmpDir, fmt.Sprintf("custom_%dx%d.gif", cw, ch))
		custPal := filepath.Join(tmpDir, "pal_custom.png")
		sz, err := encodeGIF(ctx, &o, tools, video, custOut, cw, ch, fpsOut, custom.Colors, custPal, dither)
		if err != nil {
			return zero, err
		}
		o.logf("[GIF] 编码完成: %d×%d · %d 色 · %.2f MB", cw, ch, custom.Colors, mbOf(sz))
		prog.set(95)
		return finalize(ctx, &o, candidate{w: cw, h: ch, sz: sz, path: custOut}, output, absOut,
			fpsOut, custom.Colors, quality, dither, 0, true, false, prog)
	}

	// ---- analysis frames (LOW/STANDARD/HIGH only) ----
	analysisFPS := math.Min(info.FPS, 60.0)
	capFrames := int(analysisFPS*math.Min(info.Dur, AnalysisSeconds)) + 2
	frames, aw, ah, err := readFrames(ctx, &o, tools, video, pythonRound6(analysisFPS), AnalysisWidth, info.W, info.H, capFrames)
	if err != nil {
		return zero, err
	}
	o.logf("[GIF] 分析帧: %d 张 @%d×%d", len(frames), aw, ah)
	if cerr := ctx.Err(); cerr != nil {
		return zero, cerr
	}

	// ---- ② colour decision ----
	colors, ctable := decideColors(frames, o.QuantThreshold, o.MinColors)
	o.logf("[GIF] ② 色数决策（量化 MAE ≤ %s，下限 %d 色）:", pyFloat(o.QuantThreshold), o.MinColors)
	for _, row := range ctable {
		status := "超标"
		if row.MAE <= o.QuantThreshold {
			status = "达标"
		}
		o.logf("[GIF]      %3d色  MAE %6.2f  %s", row.Colors, row.MAE, status)
	}
	o.logf("[GIF] ② 起点 %d 色", colors)
	prog.set(18)
	if cerr := ctx.Err(); cerr != nil {
		return zero, cerr
	}

	// ---- ③ trial encode for BPP ----
	tw := min(TrialWidth, info.W)
	th := even(float64(tw*info.H) / float64(info.W))
	trialOut := filepath.Join(tmpDir, "trial.gif")
	palTrial := filepath.Join(tmpDir, "pal_trial.png")
	tsz, err := encodeGIF(ctx, &o, tools, video, trialOut, tw, th, fpsOut, colors, palTrial, dither)
	if err != nil {
		return zero, err
	}
	tnf := gifFrameCount(ctx, &o, tools, trialOut)
	if cerr := ctx.Err(); cerr != nil {
		return zero, cerr
	}
	if tnf == 0 {
		tnf = max(1, int(math.RoundToEven(info.Dur*fpsOut)))
	}
	bpp := float64(tsz) / (float64(tw) * float64(th) * float64(tnf))
	if bpp <= 0 || math.IsNaN(bpp) || math.IsInf(bpp, 0) {
		return zero, errors.New("试编码 BPP 无效")
	}
	o.logf("[GIF] ③ 试编码: %d×%d · %d帧 · %.2fMB → BPP %.4f B/像素", tw, th, tnf, mbOf(tsz), bpp)
	prog.set(30)

	// ---- ④ width search: widest candidate within the soft budget ----
	estFrames := max(1, int(math.RoundToEven(info.Dur*fpsOut)))
	aspect := float64(info.H) / float64(info.W)
	wHi := info.W
	raw := math.Sqrt(float64(budget) / (bpp * float64(estFrames) * aspect))
	val := math.Min(float64(wHi), raw)
	if val < float64(MinWidth) {
		val = float64(MinWidth)
	}
	w := int(val) / 2 * 2
	o.logf("[GIF] ④ 宽度搜索（预算 %.2fMB 为上界，目标取最大可用宽度）:", mbOf(budget))
	var best, fallback *candidate
	for it := 0; it < MaxWidthRounds; it++ {
		if cerr := ctx.Err(); cerr != nil {
			return zero, cerr
		}
		h := even(float64(w) * aspect)
		out := filepath.Join(tmpDir, fmt.Sprintf("w%d.gif", w))
		pal := filepath.Join(tmpDir, fmt.Sprintf("pal_w%d.png", w))
		sz, err := encodeGIF(ctx, &o, tools, video, out, w, h, fpsOut, colors, pal, dither)
		if err != nil {
			return zero, err
		}
		util := float64(sz) / float64(budget) * 100
		ok := sz <= budget
		status := "超预算"
		if ok {
			status = "可用"
		}
		o.logf("[GIF]      第%d次 %d×%d → %.2fMB  预算占用 %5.1f%%  %s", it+1, w, h, mbOf(sz), util, status)
		prog.span(30, 85, float64(it+1)/float64(MaxWidthRounds))
		cand := candidate{w: w, h: h, sz: sz, path: out}
		if ok && (best == nil || w > best.w) {
			c := cand
			best = &c
		}
		if !ok && (fallback == nil || sz < fallback.sz) {
			c := cand
			fallback = &c
		}
		var nw int
		if !ok {
			inner := math.Max(float64(MinWidth), float64(w)*math.Sqrt(float64(budget)/float64(sz)))
			nw = int(inner) / 2 * 2
			if nw >= w {
				nw = w - 2
			}
		} else {
			if w >= wHi || float64(sz) >= float64(budget)*BudgetStop {
				break
			}
			inner := math.Min(float64(wHi), float64(w)*math.Sqrt(float64(budget)/float64(sz)))
			nw = int(inner) / 2 * 2
		}
		if nw < MinWidth {
			nw = MinWidth
		}
		if nw == w {
			break
		}
		w = nw
	}
	prog.set(85)
	if best == nil && fallback == nil {
		return zero, errors.New("转码未产出任何结果")
	}

	// ---- ⑤ spend leftover budget on colours when width reached the source ----
	colorsFinal := colors
	if best != nil && best.w >= wHi && float64(best.sz) < float64(budget)*0.90 {
		upgrades := make([]int, 0, len(ColorCandidates))
		for _, c := range ColorCandidates {
			if c > colors {
				upgrades = append(upgrades, c)
			}
		}
		if len(upgrades) > MaxColorUpgrades {
			upgrades = upgrades[:MaxColorUpgrades]
		}
		for i, c := range upgrades {
			if cerr := ctx.Err(); cerr != nil {
				return zero, cerr
			}
			out := filepath.Join(tmpDir, fmt.Sprintf("c%d.gif", c))
			pal := filepath.Join(tmpDir, fmt.Sprintf("pal_c%d.png", c))
			sz, err := encodeGIF(ctx, &o, tools, video, out, best.w, best.h, fpsOut, c, pal, dither)
			if err != nil {
				return zero, err
			}
			ok := sz <= budget
			status := "超预算"
			if ok {
				status = "采用"
			}
			o.logf("[GIF]       色数升级 %d→%d: %.2fMB  预算占用 %5.1f%%  %s",
				colorsFinal, c, mbOf(sz), float64(sz)/float64(budget)*100, status)
			denom := len(upgrades)
			if denom < 1 {
				denom = 1
			}
			prog.span(85, 95, float64(i+1)/float64(denom))
			if !ok {
				break
			}
			colorsFinal = c
			cnew := candidate{w: best.w, h: best.h, sz: sz, path: out}
			best = &cnew
		}
	}
	prog.set(95)

	// ---- ⑥ finalise (best within budget, otherwise smallest fallback) ----
	chosen := best
	if chosen == nil {
		chosen = fallback
	}
	if chosen == nil {
		return zero, errors.New("转码未产出任何结果")
	}
	usedFallback := best == nil
	if usedFallback {
		o.logf("[GIF] ！无法压到上界 %s MB 以内，按最小宽度交付 %.2f MB（超出上界 %.0f%%）",
			pyFloat(maxMB), mbOf(chosen.sz), float64(chosen.sz)/float64(budget)*100-100)
	}
	return finalize(ctx, &o, *chosen, output, absOut, fpsOut, colorsFinal, quality, dither,
		budget, chosen.sz <= budget, usedFallback, prog)
}
