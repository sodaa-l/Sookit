// Package gifconv ports Sookit's legacy MP4 -> GIF decision kernel and the X
// animated-GIF download flow to pure Go (no Python, numpy, Pillow or cgo).
//
// ConvertToGIF mirrors core/gif_utils.py: ffprobe, fps locking, the LOW/
// STANDARD/HIGH soft budgets (2/4/10 MB), palettegen+paletteuse two-pass
// encoding, a 320px trial for BPP, up to five width-search rounds, colour
// upgrades, over-budget fallback and monotonic stage progress. BEST and
// customizable presets encode once. FetchItems, DownloadAndConvert and the
// classification helpers mirror core/functions.py decision 30/44.
//
// Approximation: the legacy colour decision measured Pillow MEDIANCUT
// quantisation error. This package uses a Go standard-library median-cut
// quantiser over a 5-bit RGB histogram and nearest-palette mean absolute
// error, so MAE numbers (and therefore occasionally the chosen starting
// colour count) can differ slightly from Pillow. Every other decision rule,
// log line and the two ffmpeg command lines follow the old implementation.
// GIF bytes are produced by the same ffmpeg commands, so when the colour
// decision matches, output matches what the same ffmpeg build wrote before.
//
// Processes: every external tool runs through sookit/internal/proc. Streaming
// calls (ffmpeg encode, yt-dlp, ffprobe) honour Options.Context and register
// Options.OnProcess so a queue can kill the process tree; binary rawvideo
// capture uses proc.CaptureBytesTimeout because proc's line reader cannot
// transport binary stdout. Cancellation during that bounded capture is
// reported as soon as it returns.
package gifconv
