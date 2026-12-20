package queue

import (
	"math"
	"testing"
)

func approxEqual(a, b float64) bool {
	if math.IsNaN(a) && math.IsNaN(b) {
		return true
	}
	return math.Abs(a-b) < 1e-9
}

func TestParseYTDLPOutputTable(t *testing.T) {
	cases := []struct {
		name string
		line string
		ok   bool
		want Progress
	}{
		{
			name: "yt-dlp native line",
			line: "[download]   5.2% of   50.21MiB at  2.50MiB/s ETA 00:19",
			ok:   true,
			want: Progress{Percent: 5.2, Speed: "2.50MiB/s", ETA: "00:19", Size: "50.21MiB", HasPercent: true, HasSpeed: true},
		},
		{
			name: "aria2c wrapper line",
			line: "[aria2c] Downloaded 5.2% of 50.21MiB at 2.50MiB/s ETA 00:19",
			ok:   true,
			want: Progress{Percent: 5.2, Speed: "2.50MiB/s", ETA: "00:19", Size: "50.21MiB", HasPercent: true, HasSpeed: true},
		},
		{
			name: "NativeDownloader wrapper",
			line: "[NativeDownloader] 12.3% of 1.00GiB at 1.00MiB/s ETA 00:10",
			ok:   true,
			want: Progress{Percent: 12.3, Speed: "1.00MiB/s", ETA: "00:10", Size: "1.00GiB", HasPercent: true, HasSpeed: true},
		},
		{
			name: "wget wrapper without of",
			line: "[wget] 33.0%",
			ok:   true,
			want: Progress{Percent: 33, HasPercent: true},
		},
		{
			name: "HLS fragment uses i/M not byte percent",
			line: "[download]  14.1% of ~   1.12GiB at 4.42MiB/s ETA 03:52 (frag 142/1004)",
			ok:   true,
			want: Progress{Percent: float64(142) / 1004 * 100, Speed: "4.42MiB/s", ETA: "03:52", Size: "1.12GiB", HasPercent: true, HasSpeed: true},
		},
		{
			name: "HLS small total falls back to byte percent",
			line: "[download]  14.1% of ~   1.12GiB at 4.42MiB/s ETA 03:52 (frag 2/4)",
			ok:   true,
			want: Progress{Percent: 14.1, Speed: "4.42MiB/s", ETA: "03:52", Size: "1.12GiB", HasPercent: true, HasSpeed: true},
		},
		{
			name: "HLS total exactly 5 is used",
			line: "[download] 14.1% of 10MiB at 1.0MiB/s ETA 00:10 (frag 2/5)",
			ok:   true,
			want: Progress{Percent: 40, Speed: "1.0MiB/s", ETA: "00:10", Size: "10MiB", HasPercent: true, HasSpeed: true},
		},
		{
			name: "HLS zero fragment",
			line: "[download] 0.0% of ~ 1.00MiB at 1.00MiB/s ETA Unknown (frag 0/29)",
			ok:   true,
			want: Progress{Percent: 0, Speed: "1.00MiB/s", ETA: "", Size: "1.00MiB", HasPercent: true, HasSpeed: true},
		},
		{
			name: "HLS fragment progress cap at 100",
			line: "[download]  99.0% of 10MiB at 1.0MiB/s ETA 00:01 (frag 6/5)",
			ok:   true,
			want: Progress{Percent: 100, Speed: "1.0MiB/s", ETA: "00:01", Size: "10MiB", HasPercent: true, HasSpeed: true},
		},
		{
			name: "ETA Unknown clears eta but keeps speed",
			line: "[download]  14.1% of ~   1.12GiB at 4.42MiB/s ETA Unknown (frag 14/100)",
			ok:   true,
			want: Progress{Percent: 14, Speed: "4.42MiB/s", ETA: "", Size: "1.12GiB", HasPercent: true, HasSpeed: true},
		},
		{
			name: "finished line only has percent and size",
			line: "[download] 100% of 9.03MiB in 00:00",
			ok:   true,
			want: Progress{Percent: 100, Size: "9.03MiB", HasPercent: true},
		},
		{
			name: "native aria2c real format",
			line: "[#a1b2c3 0.1MiB/50.2MiB(5%) CN:2 DL:1.2MiB ETA:19s]",
			ok:   true,
			want: Progress{Percent: 5, Speed: "1.2MiB/s", ETA: "00:19", Size: "50.2MiB", HasPercent: true, HasSpeed: true},
		},
		{
			name: "native aria2c minutes and seconds ETA",
			line: "[#A1B2C3 10.0MiB/50.2MiB(19%) CN:16 DL:512KiB ETA:1m42s]",
			ok:   true,
			want: Progress{Percent: 19, Speed: "512KiB/s", ETA: "01:42", Size: "50.2MiB", HasPercent: true, HasSpeed: true},
		},
		{
			name: "native aria2c hour ETA",
			line: "[#abc123 1.0GiB/4.0GiB(25%) CN:4 DL:1.2MiB ETA:1h2m3s]",
			ok:   true,
			want: Progress{Percent: 25, Speed: "1.2MiB/s", ETA: "1:02:03", Size: "4.0GiB", HasPercent: true, HasSpeed: true},
		},
		{
			name: "native aria2c stuck at zero gives no ETA",
			line: "[#a1b2c3 0.1MiB/50.2MiB(0%) CN:2 DL:0B ETA:0s]",
			ok:   true,
			want: Progress{Percent: 0, Speed: "0B/s", ETA: "", Size: "50.2MiB", HasPercent: true, HasSpeed: true},
		},
		{
			name: "native aria2c without ETA token",
			line: "[#a1b2c3 0.1MiB/50.2MiB(5%) CN:2 DL:1.2MiB]",
			ok:   true,
			want: Progress{Percent: 5, Speed: "1.2MiB/s", ETA: "", Size: "50.2MiB", HasPercent: true, HasSpeed: true},
		},
		{
			name: "aria2c old guessed colon ETA is not parsed",
			line: "[#a1b2c3 0.1MiB/50.2MiB(5%) CN:2 DL:1.2MiB ETA:00:19]",
			ok:   true,
			want: Progress{Percent: 5, Speed: "1.2MiB/s", ETA: "", Size: "50.2MiB", HasPercent: true, HasSpeed: true},
		},
		{
			name: "aria2c native line with [download] suffix uses main branch",
			line: "[#a1b2c3 0.1MiB/50.2MiB(5%) CN:2 DL:1.2MiB ETA:19s] [download] 100% of 50.2MiB in 00:01",
			ok:   true,
			want: Progress{Percent: 100, Size: "50.2MiB", HasPercent: true},
		},
		{
			name: "non-hex aria2c gid is not a native progress line (legacy regex)",
			line: "[#gxyz 0.1MiB/50.2MiB(5%) CN:2 DL:1.2MiB ETA:19s]",
			ok:   false,
		},
		{name: "url line", line: "[youtube] Extracting URL: https://example.test/watch?v=abc", ok: false},
		{name: "error line", line: "ERROR: [youtube] abc: Video unavailable", ok: false},
		{name: "destination line", line: "[download] Destination: foo.mp4", ok: false},
		{name: "empty line", line: "", ok: false},
		{name: "merger line", line: "[Merger] Merging formats into \"foo.mkv\"", ok: false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := ParseYTDLPOutput(tc.line)
			if ok != tc.ok {
				t.Fatalf("ok = %v, want %v (got %+v)", ok, tc.ok, got)
			}
			if !ok {
				return
			}
			if !approxEqual(got.Percent, tc.want.Percent) {
				t.Errorf("Percent = %v, want %v", got.Percent, tc.want.Percent)
			}
			if got.Speed != tc.want.Speed || got.ETA != tc.want.ETA || got.Size != tc.want.Size {
				t.Errorf("got speed/eta/size = %q/%q/%q, want %q/%q/%q", got.Speed, got.ETA, got.Size, tc.want.Speed, tc.want.ETA, tc.want.Size)
			}
			if got.HasPercent != tc.want.HasPercent || got.HasSpeed != tc.want.HasSpeed {
				t.Errorf("presence flags = %v/%v, want %v/%v", got.HasPercent, got.HasSpeed, tc.want.HasPercent, tc.want.HasSpeed)
			}
		})
	}
}

func TestAria2cETAToMMSS(t *testing.T) {
	cases := map[string]string{
		"19s":    "00:19",
		"1m42s":  "01:42",
		"3m":     "03:00",
		"1h2m3s": "1:02:03",
		"1h":     "1:00:00",
		"59m59s": "59:59",
		"60s":    "01:00",
		"0s":     "",
		"":       "",
		"2m0s":   "02:00",
		"00:19":  "",
	}
	for in, want := range cases {
		if got := aria2cETAToMMSS(in); got != want {
			t.Errorf("aria2cETAToMMSS(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestParseFFmpegOutputTable(t *testing.T) {
	statsPrefix := "frame=  120 fps=30 q=28.0 size=    1024kB "
	cases := []struct {
		name  string
		line  string
		total float64
		ok    bool
		want  Progress
	}{
		{
			name:  "standard stats line",
			line:  statsPrefix + "time=00:00:04.00 bitrate= 2097.2kbits/s speed=2.0x",
			total: 10,
			ok:    true,
			want:  Progress{Percent: 40, Speed: "2.0x", ETA: "00:03", HasPercent: true, HasSpeed: true},
		},
		{
			name:  "completion",
			line:  statsPrefix + "time=00:00:04.00 bitrate= 2097.2kbits/s speed=2.0x",
			total: 4,
			ok:    true,
			want:  Progress{Percent: 100, Speed: "2.0x", ETA: "00:00", HasPercent: true, HasSpeed: true},
		},
		{
			name:  "fractional seconds ignored like the old parser",
			line:  statsPrefix + "time=00:00:04.90 bitrate= 2097.2kbits/s speed=2.0x",
			total: 10,
			ok:    true,
			want:  Progress{Percent: 40, Speed: "2.0x", ETA: "00:03", HasPercent: true, HasSpeed: true},
		},
		{
			name:  "speed zero still reports progress but no eta",
			line:  statsPrefix + "time=00:00:04.00 bitrate= 2097.2kbits/s speed=0.0x",
			total: 10,
			ok:    true,
			want:  Progress{Percent: 40, Speed: "0.0x", ETA: "", HasPercent: true, HasSpeed: true},
		},
		{
			name:  "no speed defaults eta calculation to 1x",
			line:  statsPrefix + "time=00:00:04.00 bitrate= 2097.2kbits/s",
			total: 10,
			ok:    true,
			want:  Progress{Percent: 40, Speed: "", ETA: "00:06", HasPercent: true, HasSpeed: false},
		},
		{
			name:  "speed only when duration is unknown",
			line:  statsPrefix + "time=00:00:04.00 bitrate= 2097.2kbits/s speed=1.5x",
			total: 0,
			ok:    true,
			want:  Progress{HasPercent: false, HasSpeed: true, Speed: "1.5x", ETA: ""},
		},
		{
			name:  "speed only with total speed N/A",
			line:  statsPrefix + "time=00:00:04.00 bitrate= 2097.2kbits/s speed=N/A",
			total: 10,
			ok:    true,
			want:  Progress{Percent: 40, Speed: "", ETA: "00:06", HasPercent: true, HasSpeed: false},
		},
		{
			name:  "long duration ETA minutes",
			line:  "frame=1 time=00:01:40.00 bitrate= 1.0kbits/s speed=1.0x",
			total: 3600,
			ok:    true,
			want:  Progress{Percent: float64(100) / 3600 * 100, Speed: "1.0x", ETA: "58:20", HasPercent: true, HasSpeed: true},
		},
		{name: "input header", line: "Input #0, mov,mp4,m4a,3gp,3g2,mj2, from 'a.mp4':", total: 10, ok: false},
		{name: "progress line without time", line: "frame=10 fps=0.0 q=28.0 size=0kB bitrate=N/A speed=N/A", total: 10, ok: false},
		{name: "empty line", line: "", total: 10, ok: false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := ParseFFmpegOutput(tc.line, tc.total)
			if ok != tc.ok {
				t.Fatalf("ok = %v, want %v (got %+v)", ok, tc.ok, got)
			}
			if !ok {
				return
			}
			if !approxEqual(got.Percent, tc.want.Percent) {
				t.Errorf("Percent = %v, want %v", got.Percent, tc.want.Percent)
			}
			if got.Speed != tc.want.Speed || got.ETA != tc.want.ETA {
				t.Errorf("speed/eta = %q/%q, want %q/%q", got.Speed, got.ETA, tc.want.Speed, tc.want.ETA)
			}
			if got.HasPercent != tc.want.HasPercent || got.HasSpeed != tc.want.HasSpeed {
				t.Errorf("flags = %v/%v, want %v/%v", got.HasPercent, got.HasSpeed, tc.want.HasPercent, tc.want.HasSpeed)
			}
		})
	}
}

func TestParseFFmpegDuration(t *testing.T) {
	cases := []struct {
		line string
		want float64
		ok   bool
	}{
		{"  Duration: 00:00:10.50, start: 0.000000, bitrate: 123 kb/s", 10.5, true},
		{"Duration: 01:02:03.00, start: 0.0", 3723, true},
		{"  Duration: N/A, start: 0.000000, bitrate: N/A", 0, false},
		{"Input #0", 0, false},
	}
	for _, tc := range cases {
		got, ok := ParseFFmpegDuration(tc.line)
		if ok != tc.ok || !approxEqual(got, tc.want) {
			t.Errorf("ParseFFmpegDuration(%q) = %v,%v want %v,%v", tc.line, got, ok, tc.want, tc.ok)
		}
	}
}
