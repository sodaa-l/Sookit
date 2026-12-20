package gifconv

import (
	"os"
	"strings"
	"testing"
)

func TestQualityConstantsAndParse(t *testing.T) {
	cases := []struct {
		in   string
		want Quality
	}{
		{"低质量", QualityLow}, {"low", QualityLow},
		{"标准", QualityStandard}, {"standard", QualityStandard},
		{"高质量", QualityHigh}, {"high", QualityHigh},
		{"最佳质量", QualityBest}, {"best", QualityBest},
		{"自定义", QualityCustom}, {"custom", QualityCustom}, {"自定义…", QualityCustom},
		{" HIGH ", QualityHigh},
	}
	for _, c := range cases {
		got, ok := ParseQuality(c.in)
		if !ok || got != c.want {
			t.Errorf("ParseQuality(%q) = (%q,%v), want (%q,true)", c.in, got, ok, c.want)
		}
		if got.DisplayName() != string(c.want) {
			t.Errorf("DisplayName(%q) = %q", got, got.DisplayName())
		}
	}
	if _, ok := ParseQuality("ultra"); ok {
		t.Error("ParseQuality(ultra) should fail")
	}
	if QualityHigh.DisplayName() != "高质量" || QualityLow != "低质量" || QualityCustom != "自定义" {
		t.Fatal("unexpected Chinese display names")
	}
	for q, want := range map[Quality]float64{QualityLow: 2, QualityStandard: 4, QualityHigh: 10} {
		got, ok := QualityBudgetMB(q)
		if !ok || got != want {
			t.Errorf("QualityBudgetMB(%s) = (%v,%v), want %v", q, got, ok, want)
		}
	}
	for _, q := range []Quality{QualityBest, QualityCustom, "unknown"} {
		if _, ok := QualityBudgetMB(q); ok {
			t.Errorf("QualityBudgetMB(%s) should not have a budget", q)
		}
	}
}

func TestDecisionConstants(t *testing.T) {
	if DefaultFPSCap != 30 || DefaultQuantThreshold != 1.3 || DefaultMinColors != 24 {
		t.Fatalf("default constants changed: %v %v %v", DefaultFPSCap, DefaultQuantThreshold, DefaultMinColors)
	}
	if AnalysisWidth != 480 || SampleFrames != 8 || TrialWidth != 320 || MaxWidthRounds != 5 || MinWidth != 200 {
		t.Fatal("legacy analysis constants changed")
	}
	if ColorCandidates != [4]int{24, 64, 128, 256} {
		t.Fatalf("ColorCandidates = %v", ColorCandidates)
	}
	if MaxColorUpgrades != 4 || BudgetStop != 0.93 || AnalysisSeconds != 10.0 {
		t.Fatal("legacy upgrade constants changed")
	}
	wantDither := [4]string{"none", "bayer", "floyd_steinberg", "sierra2_4a"}
	if DitherChoices != wantDither {
		t.Fatalf("DitherChoices = %v", DitherChoices)
	}
}

func TestEvenFmtFPSAndLockFPS(t *testing.T) {
	evenCases := []struct {
		in   float64
		want int
	}{
		{0, 2}, {1, 2}, {2, 2}, {3, 4}, {4, 4}, {5, 4}, {135, 136}, {137, 136}, {138, 138},
		{112.5, 112}, {113.0625, 114},
	}
	for _, c := range evenCases {
		if got := even(c.in); got != c.want {
			t.Errorf("even(%v) = %d, want %d", c.in, got, c.want)
		}
	}
	fpsCases := []struct {
		in   float64
		want string
	}{
		{30, "30"}, {30.0, "30"}, {29.97002997, "29.97"}, {23.976023, "23.976"},
		{59.94005994, "59.9401"}, {0.5, "0.5"}, {0, "0"}, {24.00004, "24"},
	}
	for _, c := range fpsCases {
		if got := fmtFPS(c.in); got != c.want {
			t.Errorf("fmtFPS(%v) = %q, want %q", c.in, got, c.want)
		}
	}
	lockCases := []struct{ src, cap, want float64 }{
		{25, 30, 25}, {30, 30, 30}, {60, 30, 30}, {29.97, 29.97, 29.97}, {24, 60, 24},
	}
	for _, c := range lockCases {
		if got := lockFPS(c.src, c.cap); got != c.want {
			t.Errorf("lockFPS(%v,%v) = %v, want %v", c.src, c.cap, got, c.want)
		}
	}
}

func TestProgressMonotonicAndClamped(t *testing.T) {
	var seen []float64
	p := &progress{cb: func(v float64) { seen = append(seen, v) }}
	p.set(8)
	p.span(30, 85, 0.2)
	p.set(20) // lower than current: must stay at the previous high-water mark
	p.set(150)
	p.span(85, 95, 2)
	p.set(-5)
	want := []float64{8, 41, 41, 100, 100, 100}
	if len(seen) != len(want) {
		t.Fatalf("progress sequence = %v, want %v", seen, want)
	}
	for i := range want {
		if seen[i] != want[i] {
			t.Fatalf("progress[%d] = %v, want %v (all=%v)", i, seen[i], want[i], seen)
		}
	}
	nilCB := &progress{}
	nilCB.set(50)
	if nilCB.last != 50 {
		t.Fatalf("nil callback progress = %v", nilCB.last)
	}
}

func TestCustomParamsValidate(t *testing.T) {
	valid := []CustomParams{
		{Width: 1, FpsCap: 0.5, Colors: 2, Dither: ""},
		{Width: 640, FpsCap: 30, Colors: 256, Dither: "sierra2_4a"},
		{Width: 100, FpsCap: 1, Colors: 16, Dither: "none"},
	}
	for _, p := range valid {
		if err := p.Validate(); err != nil {
			t.Errorf("Validate(%+v) = %v, want nil", p, err)
		}
	}
	if got := (CustomParams{Dither: ""}).DitherOrDefault(); got != "none" {
		t.Errorf("empty dither default = %q", got)
	}
	bad := []struct {
		params CustomParams
		want   string
	}{
		{CustomParams{Width: 0, FpsCap: 30, Colors: 64}, "自定义宽度必须为正整数，当前: 0"},
		{CustomParams{Width: -12, FpsCap: 30, Colors: 64}, "自定义宽度必须为正整数，当前: -12"},
		{CustomParams{Width: 100, FpsCap: 0, Colors: 64}, "自定义帧率上限必须为正数，当前: 0.0"},
		{CustomParams{Width: 100, FpsCap: -2.5, Colors: 64}, "自定义帧率上限必须为正数，当前: -2.5"},
		{CustomParams{Width: 100, FpsCap: 30, Colors: 1}, "自定义色数必须在 2~256 之间，当前: 1"},
		{CustomParams{Width: 100, FpsCap: 30, Colors: 257}, "自定义色数必须在 2~256 之间，当前: 257"},
		{CustomParams{Width: 100, FpsCap: 30, Colors: 64, Dither: "swirl"}, "未知 dither 算法: 'swirl'（应为 none / bayer / floyd_steinberg / sierra2_4a）"},
	}
	for _, c := range bad {
		err := c.params.Validate()
		if err == nil || err.Error() != c.want {
			t.Errorf("Validate(%+v) = %v, want %q", c.params, err, c.want)
		}
	}
}

func TestConvertToGIFValidation(t *testing.T) {
	dir := t.TempDir()
	input := dir + "/dummy.mp4"
	if err := os.WriteFile(input, []byte("not a real video"), 0o644); err != nil {
		t.Fatal(err)
	}
	out := dir + "/out.gif"

	if _, err := ConvertToGIF(dir+"/missing.mp4", out, Options{}); err == nil || err.Error() != "输入文件不存在: "+dir+"/missing.mp4" {
		t.Errorf("missing input error = %v", err)
	}
	if _, err := ConvertToGIF(input, "", Options{}); err == nil || err.Error() != "未指定输出路径" {
		t.Errorf("empty output error = %v", err)
	}
	if _, err := ConvertToGIF(input, out, Options{Quality: "超清"}); err == nil || !strings.Contains(err.Error(), "未知的编码质量档位: '超清'") {
		t.Errorf("unknown quality error = %v", err)
	}
	zero := 0.0
	if _, err := ConvertToGIF(input, out, Options{MaxMB: &zero}); err == nil || err.Error() != "体积上界必须大于 0" {
		t.Errorf("zero max mb error = %v", err)
	}
	if _, err := ConvertToGIF(input, out, Options{Dither: "bogus"}); err == nil || !strings.Contains(err.Error(), "未知 dither 算法: 'bogus'") {
		t.Errorf("bad preset dither error = %v", err)
	}
	badCustom := []CustomParams{
		{Width: 0, FpsCap: 30, Colors: 64},
		{Width: 100, FpsCap: 0, Colors: 64},
		{Width: 100, FpsCap: 30, Colors: 300},
		{Width: 100, FpsCap: 30, Colors: 64, Dither: "nope"},
	}
	for _, cp := range badCustom {
		c := cp
		_, err := ConvertToGIF(input, out, Options{Quality: QualityBest, Custom: &c})
		if err == nil {
			t.Errorf("ConvertToGIF accepted invalid custom params %+v", cp)
		}
	}
	if exists(out) {
		t.Fatal("validation failures must not create output")
	}
	// Empty Dither defaults to none; BEST custom precedence irrelevant here —
	// validation succeeds, then ffprobe fails on the dummy input.
	cp := CustomParams{Width: 100, FpsCap: 30, Colors: 64}
	_, err := ConvertToGIF(input, out, Options{Custom: &cp})
	if err == nil || !strings.Contains(err.Error(), "ffprobe") {
		t.Errorf("dummy input with valid custom params: err = %v, want ffprobe failure", err)
	}
	if exists(out) {
		t.Fatal("failed conversion must not create output")
	}
}

func TestSampleIndexes(t *testing.T) {
	cases := []struct {
		n, count int
		want     []int
	}{
		{30, 8, []int{0, 4, 8, 12, 16, 20, 24, 29}},
		{9, 8, []int{0, 1, 2, 3, 4, 5, 6, 8}},
		{2, 8, []int{0, 1}},
		{1, 8, []int{0}},
		{5, 1, []int{0}},
		{5, 0, nil},
	}
	for _, c := range cases {
		got := sampleIndexes(c.n, c.count)
		if len(got) != len(c.want) {
			t.Errorf("sampleIndexes(%d,%d) = %v, want %v", c.n, c.count, got, c.want)
			continue
		}
		for i := range got {
			if got[i] != c.want[i] {
				t.Errorf("sampleIndexes(%d,%d) = %v, want %v", c.n, c.count, got, c.want)
				break
			}
		}
	}
}

func TestPureGoQuantizerBasics(t *testing.T) {
	// Two exact colours: palette keeps both, MAE is zero and decideColors picks 24.
	frame := make([]byte, 0, 4*3)
	for i := 0; i < 2; i++ {
		frame = append(frame, 200, 10, 30)
		frame = append(frame, 5, 250, 100)
	}
	entries, total := buildColorHistogram(frame)
	if total != 4 || len(entries) != 2 {
		t.Fatalf("histogram entries=%d total=%d, want 2/4", len(entries), total)
	}
	palette := medianCutPalette(entries, 24)
	if len(palette) != 2 {
		t.Fatalf("palette size = %d, want 2", len(palette))
	}
	if mae := quantizationMAE(entries, total, palette); mae != 0 {
		t.Fatalf("MAE for exact two-colour frame = %v, want 0", mae)
	}
	chosen, table := decideColors([][]byte{frame}, 1.3, 24)
	if chosen != 24 || len(table) != 4 {
		t.Fatalf("decideColors = %d table=%v, want 24 and 4 rows", chosen, table)
	}
	for _, row := range table {
		if row.Colors != 24 && row.MAE != 0 {
			t.Errorf("row %d MAE = %v, want 0", row.Colors, row.MAE)
		}
	}
	// A single-colour frame: all candidates are exact.
	solid := make([]byte, 30*3)
	for i := 0; i < 30; i++ {
		solid[i*3], solid[i*3+1], solid[i*3+2] = 1, 2, 3
	}
	if m := func() float64 {
		e, n := buildColorHistogram(solid)
		return quantizationMAE(e, n, medianCutPalette(e, 24))
	}(); m != 0 {
		t.Fatalf("solid frame MAE = %v", m)
	}
}
