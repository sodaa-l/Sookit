package sniff

import (
	"fmt"
	"sort"
	"strings"
)

// MaxVideoRows is the old MAX_VIDEO_ROWS: default-view video cards are built
// for at most this many distinct heights.
const MaxVideoRows = 5

// LangSep separates the language tag in multi-language card titles (the old
// LANG_SEP, a full-width katakana middle dot distinct from the subtitle dot).
const LangSep = "・"

// Option kinds (old option dict "kind").
const (
	OptionKindVideo = "video"
	OptionKindAudio = "audio"
)

// ViewOption is one default-view card (old option dict). Spec is the exact
// yt-dlp selector built from real format ids, e.g. "313+251" or "140".
type ViewOption struct {
	ID            string
	Kind          string
	Title         string
	Subtitle      string
	ShortSubtitle string
	Spec          string
}

// ViewOptions is the default-view grouping: video and audio cards are
// mutually exclusive in the UI (one download produces one thing).
type ViewOptions struct {
	Video []ViewOption
	Audio []ViewOption
}

// DefaultSelection is the old preselection rule: video[0] when present,
// otherwise audio[0]. ok is false when both groups are empty.
func (v ViewOptions) DefaultSelection() (kind string, index int, ok bool) {
	if len(v.Video) > 0 {
		return OptionKindVideo, 0, true
	}
	if len(v.Audio) > 0 {
		return OptionKindAudio, 0, true
	}
	return "", -1, false
}

// DefaultOption returns the preselected card.
func (v ViewOptions) DefaultOption() (ViewOption, bool) {
	kind, index, ok := v.DefaultSelection()
	if !ok {
		return ViewOption{}, false
	}
	if kind == OptionKindVideo {
		return v.Video[index], true
	}
	return v.Audio[index], true
}

const (
	containerWebm uint8 = 1 << iota
	containerMP4
)

// codecContainers is the old _CODEC_CONTAINERS: the standard containers a
// single codec main name (after sniff normalisation, e.g. "vp9", not
// "vp09.00.10.08") can land in. av01/av1 can land in either family.
var codecContainers = map[string]uint8{
	"vp8":    containerWebm,
	"vp9":    containerWebm,
	"vp09":   containerWebm,
	"opus":   containerWebm,
	"vorbis": containerWebm,
	"av01":   containerWebm | containerMP4,
	"av1":    containerWebm | containerMP4,
	"avc1":   containerMP4,
	"h264":   containerMP4,
	"h265":   containerMP4,
	"hev1":   containerMP4,
	"hevc":   containerMP4,
	"dvh1":   containerMP4,
	"dva1":   containerMP4,
	"mp4a":   containerMP4,
	"aac":    containerMP4,
	"m4a":    containerMP4,
}

func containersFor(codec string) uint8 {
	return codecContainers[strings.ToLower(strings.TrimSpace(codec))]
}

// IsStandardPair is the decision-38 merge check shared by the table-view mkv
// warning: video+audio codecs have a common standard container. Unknown or
// missing codecs are allowed through (true); only two known codecs with no
// common container return false.
func IsStandardPair(vcodec, acodec string) bool {
	v := strings.ToLower(strings.TrimSpace(vcodec))
	a := strings.ToLower(strings.TrimSpace(acodec))
	if v == "" || a == "" {
		return true
	}
	vSet, aSet := containersFor(v), containersFor(a)
	if vSet == 0 || aSet == 0 {
		return true
	}
	return vSet&aSet != 0
}

// MergedExt predicts the container ffmpeg will produce for a video+audio pair.
// Known codecs: the common standard container decides; no common container
// falls back to "mkv"; unknown codecs yield "" (never guess). When codec
// information is missing the stream extensions are used instead.
func MergedExt(vcodec, acodec, vExt, aExt string) string {
	v := strings.ToLower(strings.TrimSpace(vcodec))
	a := strings.ToLower(strings.TrimSpace(acodec))
	if v == "" || a == "" {
		ve := strings.ToLower(vExt)
		ae := strings.ToLower(aExt)
		if ve == "webm" && ae == "webm" {
			return "webm"
		}
		if (ve == "mp4" || ve == "m4v") && (ae == "m4a" || ae == "mp4") {
			return "mp4"
		}
		return ""
	}
	vSet, aSet := containersFor(v), containersFor(a)
	if vSet == 0 || aSet == 0 {
		return ""
	}
	common := vSet & aSet
	switch {
	case common == 0:
		return "mkv"
	case common == containerWebm:
		return "webm"
	case common == containerMP4:
		return "mp4"
	}
	// Both families work (av01); follow the video stream's own ext.
	if ve := strings.ToLower(vExt); ve == "mp4" || ve == "m4v" {
		return "mp4"
	}
	return "webm"
}

func sizeText(filesize int64) string {
	if filesize == 0 {
		return ""
	}
	return "约 " + FormatFilesize(filesize)
}

func joinMeta(parts ...string) string {
	kept := make([]string, 0, len(parts))
	for _, p := range parts {
		if p != "" {
			kept = append(kept, p)
		}
	}
	return strings.Join(kept, " · ")
}

func langTag(f Format) string {
	return strings.ToLower(strings.TrimSpace(f.Language))
}

func isAutoDubbed(f Format) bool {
	return strings.Contains(strings.ToLower(f.FormatNote), "dubbed-auto")
}

func autoDubbedLanguages(formats []Format) map[string]bool {
	langs := map[string]bool{}
	for _, f := range formats {
		if isAutoDubbed(f) {
			if tag := langTag(f); tag != "" {
				langs[tag] = true
			}
		}
	}
	return langs
}

func multiLanguages(formats []Format) []string {
	prefs := map[string]float64{}
	for _, f := range formats {
		if f.Type != TypeAudioOnly {
			continue
		}
		tag := langTag(f)
		if tag == "" {
			continue
		}
		pref := f.LanguagePreference
		if cur, ok := prefs[tag]; !ok || pref > cur {
			prefs[tag] = pref
		}
	}
	if len(prefs) < 2 {
		return nil
	}
	tags := make([]string, 0, len(prefs))
	for tag := range prefs {
		tags = append(tags, tag)
	}
	sort.SliceStable(tags, func(i, j int) bool {
		if prefs[tags[i]] != prefs[tags[j]] {
			return prefs[tags[i]] > prefs[tags[j]]
		}
		return tags[i] < tags[j]
	})
	return tags
}

func extFamily(ext string) string {
	switch strings.ToLower(ext) {
	case "webm":
		return "webm"
	case "mp4", "m4v", "m4a":
		return "mp4"
	default:
		return strings.ToLower(ext)
	}
}

type audioScore struct {
	sameExt  bool
	standard bool
	abr      int
	filesize int64
}

func compareAudioScore(a, b audioScore) int {
	if a.sameExt != b.sameExt {
		if a.sameExt {
			return 1
		}
		return -1
	}
	if a.standard != b.standard {
		if a.standard {
			return 1
		}
		return -1
	}
	if a.abr != b.abr {
		if a.abr > b.abr {
			return 1
		}
		return -1
	}
	if a.filesize != b.filesize {
		if a.filesize > b.filesize {
			return 1
		}
		return -1
	}
	return 0
}

func compareRate(aAbr int, aSize int64, bAbr int, bSize int64) int {
	if aAbr != bAbr {
		if aAbr > bAbr {
			return 1
		}
		return -1
	}
	if aSize != bSize {
		if aSize > bSize {
			return 1
		}
		return -1
	}
	return 0
}

func pickCompatibleAudio(formats []Format, videoFmt Format, language string) *Format {
	audio := make([]Format, 0)
	for _, f := range formats {
		if f.Type != TypeAudioOnly {
			continue
		}
		if language != "" && langTag(f) != language {
			continue
		}
		audio = append(audio, f)
	}
	if len(audio) == 0 {
		return nil
	}
	vFamily := extFamily(videoFmt.Ext)
	scoreOf := func(f Format) audioScore {
		return audioScore{
			sameExt:  vFamily != "" && extFamily(f.Ext) == vFamily,
			standard: IsStandardPair(videoFmt.VCodec, f.ACodec),
			abr:      f.Abr,
			filesize: f.Filesize,
		}
	}
	best := audio[0]
	bestScore := scoreOf(best)
	for _, f := range audio[1:] {
		s := scoreOf(f)
		if compareAudioScore(s, bestScore) > 0 {
			best, bestScore = f, s
		}
	}
	if bestScore.sameExt || bestScore.standard {
		return &best
	}
	// Neither compatible: stay with audio, but take the highest rate.
	best = audio[0]
	for _, f := range audio[1:] {
		if compareRate(f.Abr, f.Filesize, best.Abr, best.Filesize) > 0 {
			best = f
		}
	}
	return &best
}

func pickVideoAtHeight(formats []Format, height int, language string) *Format {
	bestIdx := -1
	for i, f := range formats {
		if f.Type != TypeVideoOnly || f.Height != height {
			continue
		}
		if bestIdx < 0 || f.FPS > formats[bestIdx].FPS || (f.FPS == formats[bestIdx].FPS && f.Filesize > formats[bestIdx].Filesize) {
			bestIdx = i
		}
	}
	if bestIdx >= 0 {
		best := formats[bestIdx]
		return &best
	}
	for i, f := range formats {
		if f.Type != TypeVideoAudio || f.Height != height {
			continue
		}
		if language != "" {
			tag := langTag(f)
			if tag != "" && tag != language {
				continue
			}
		}
		if bestIdx < 0 || f.FPS > formats[bestIdx].FPS || (f.FPS == formats[bestIdx].FPS && f.Filesize > formats[bestIdx].Filesize) {
			bestIdx = i
		}
	}
	if bestIdx < 0 {
		return nil
	}
	best := formats[bestIdx]
	return &best
}

func videoOption(formats []Format, height int, language string) *ViewOption {
	fmtp := pickVideoAtHeight(formats, height, language)
	if fmtp == nil {
		return nil
	}
	f := *fmtp
	title := fmt.Sprintf("%dp", height)
	if f.FPS >= 50 {
		title += fmt.Sprintf(" %dfps", f.FPS)
	}
	optionID := fmt.Sprintf("h%d", height)
	if language != "" {
		title += LangSep + language
		optionID += "_" + language
	}
	if f.Type == TypeVideoAudio {
		codec := f.VCodec
		if codec == "" {
			codec = f.ACodec
		}
		return &ViewOption{
			ID:            optionID,
			Kind:          OptionKindVideo,
			Title:         title,
			Subtitle:      joinMeta(codec, f.Ext, sizeText(f.Filesize)),
			ShortSubtitle: joinMeta(f.Ext, sizeText(f.Filesize)),
			Spec:          f.FormatID,
		}
	}
	audioFmt := pickCompatibleAudio(formats, f, language)
	vcodec := f.VCodec
	if vcodec == "" {
		vcodec = "视频"
	}
	if audioFmt == nil {
		return &ViewOption{
			ID:            optionID,
			Kind:          OptionKindVideo,
			Title:         title,
			Subtitle:      joinMeta(vcodec, f.Ext, "无音频流", sizeText(f.Filesize)),
			ShortSubtitle: joinMeta(f.Ext, "无音频流", sizeText(f.Filesize)),
			Spec:          f.FormatID,
		}
	}
	a := *audioFmt
	acodec := a.ACodec
	if acodec == "" {
		acodec = "音频"
	}
	codec := vcodec + "+" + acodec
	size := f.Filesize + a.Filesize
	mergedExt := MergedExt(f.VCodec, a.ACodec, f.Ext, a.Ext)
	return &ViewOption{
		ID:            optionID,
		Kind:          OptionKindVideo,
		Title:         title,
		Subtitle:      joinMeta(codec, mergedExt, sizeText(size)),
		ShortSubtitle: joinMeta(mergedExt, sizeText(size)),
		Spec:          f.FormatID + "+" + a.FormatID,
	}
}

type audioGroupKey struct {
	unknown  bool
	abr      int
	language string
	formatID string
}

func audioTracks(formats []Format, languages []string) []Format {
	groups := map[audioGroupKey][]Format{}
	order := make([]audioGroupKey, 0)
	for _, f := range formats {
		if f.Type != TypeAudioOnly {
			continue
		}
		lang := ""
		if len(languages) > 0 {
			lang = langTag(f)
		}
		var key audioGroupKey
		if f.Abr <= 0 {
			key = audioGroupKey{unknown: true, language: lang, formatID: f.FormatID}
		} else {
			key = audioGroupKey{abr: f.Abr, language: lang}
		}
		if _, exists := groups[key]; !exists {
			order = append(order, key)
		}
		if key.unknown {
			groups[key] = []Format{f}
		} else {
			groups[key] = append(groups[key], f)
		}
	}
	picked := make([]Format, 0, len(order))
	for _, key := range order {
		group := groups[key]
		if key.unknown {
			picked = append(picked, group...)
			continue
		}
		best := group[0]
		bestNonDrc := !strings.Contains(best.FormatID, "drc")
		for _, f := range group[1:] {
			nonDrc := !strings.Contains(f.FormatID, "drc")
			if nonDrc != bestNonDrc {
				if nonDrc {
					best, bestNonDrc = f, nonDrc
				}
				continue
			}
			if f.Filesize > best.Filesize {
				best = f
			}
		}
		picked = append(picked, best)
	}
	sort.SliceStable(picked, func(i, j int) bool {
		if picked[i].Abr != picked[j].Abr {
			return picked[i].Abr > picked[j].Abr
		}
		return picked[i].Filesize > picked[j].Filesize
	})
	return picked
}

const audioFallbackSubtitle = "只保留声音，转换为音频文件"

func audioOption(f Format, title, fallbackSubtitle string) ViewOption {
	codec := f.ACodec
	if codec == "" {
		codec = f.VCodec
	}
	subtitle := joinMeta(codec, f.Ext, sizeText(f.Filesize))
	if subtitle == "" {
		subtitle = fallbackSubtitle
	}
	short := joinMeta(f.Ext, sizeText(f.Filesize))
	if short == "" {
		short = fallbackSubtitle
	}
	return ViewOption{
		ID:            "a_" + f.FormatID,
		Kind:          OptionKindAudio,
		Title:         title,
		Subtitle:      subtitle,
		ShortSubtitle: short,
		Spec:          f.FormatID,
	}
}

// BuildViewOptions turns one sniffed Info into default-view cards, following
// decisions 47/57/58/60: at most five heights (descending), each with its
// language variants when there are >=2 audio languages; audio cards per rate;
// auto-dubbed (format_note contains "dubbed-auto") languages filtered out of
// the default view entirely. The input Formats are never modified.
func BuildViewOptions(info *Info) ViewOptions {
	if info == nil {
		return ViewOptions{Video: []ViewOption{}, Audio: []ViewOption{}}
	}
	return BuildViewOptionsFromFormats(info.Formats)
}

// BuildViewOptionsFromFormats is BuildViewOptions for an already-normalised
// format list (useful for tests and callers holding formats from a saved
// sniff result).
func BuildViewOptionsFromFormats(formats []Format) ViewOptions {
	// Drop auto-dubbed languages first, so language lists, pairing and audio
	// grouping all see the same filtered set.
	autoLangs := autoDubbedLanguages(formats)
	filtered := make([]Format, 0, len(formats))
	for _, f := range formats {
		if isAutoDubbed(f) || autoLangs[langTag(f)] {
			continue
		}
		filtered = append(filtered, f)
	}
	languages := multiLanguages(filtered)

	heightSet := map[int]bool{}
	for _, f := range filtered {
		if (f.Type == TypeVideoOnly || f.Type == TypeVideoAudio) && f.Height > 0 {
			heightSet[f.Height] = true
		}
	}
	heights := make([]int, 0, len(heightSet))
	for h := range heightSet {
		heights = append(heights, h)
	}
	sort.Sort(sort.Reverse(sort.IntSlice(heights)))
	if len(heights) > MaxVideoRows {
		heights = heights[:MaxVideoRows]
	}
	videoOptions := make([]ViewOption, 0)
	langs := languages
	if len(langs) == 0 {
		langs = []string{""}
	}
	for _, height := range heights {
		for _, lang := range langs {
			if opt := videoOption(filtered, height, lang); opt != nil {
				videoOptions = append(videoOptions, *opt)
			}
		}
	}

	audioOptions := make([]ViewOption, 0)
	for _, f := range audioTracks(filtered, languages) {
		title := ""
		if f.Abr != 0 {
			title = fmt.Sprintf("%dkbps", f.Abr)
		} else {
			title = firstNonEmpty(f.Quality, f.ACodec, "音频")
		}
		if len(languages) > 0 {
			if tag := langTag(f); tag != "" {
				title += LangSep + tag
			}
		}
		audioOptions = append(audioOptions, audioOption(f, title, audioFallbackSubtitle))
	}
	return ViewOptions{Video: videoOptions, Audio: audioOptions}
}
