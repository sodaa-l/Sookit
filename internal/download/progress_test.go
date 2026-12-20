package download

import (
	"math"
	"testing"
)

func TestParseYTDLPLine(t *testing.T) {
	cases := []struct {
		name string
		line string
		want *Progress
	}{
		{
			"native_full",
			"[download]   5.2% of   50.21MiB at  2.50MiB/s ETA 00:19",
			&Progress{Progress: 5.2, Speed: "2.50MiB/s", ETA: "00:19", Total: "50.21MiB"},
		},
		{
			"native_100_in",
			"[download] 100% of 1.00MiB in 00:01",
			&Progress{Progress: 100, Total: "1.00MiB"},
		},
		{
			"native_percent_only",
			"[download]  1.5%",
			&Progress{Progress: 1.5},
		},
		{
			"wrapped_aria2c",
			"[aria2c] Downloaded 5.2% of 50.21MiB at 2.50MiB/s ETA 00:19",
			&Progress{Progress: 5.2, Speed: "2.50MiB/s", ETA: "00:19", Total: "50.21MiB"},
		},
		{
			"native_downloader_wrapper",
			"[NativeDownloader] Downloaded 12.5% of 8.00MiB at 1.20MiB/s ETA 00:06",
			&Progress{Progress: 12.5, Speed: "1.20MiB/s", ETA: "00:06", Total: "8.00MiB"},
		},
		{
			"wget_wrapper",
			"[wget] 33.3% of 3.00MiB at 300KiB/s ETA 00:05",
			&Progress{Progress: 33.3, Speed: "300KiB/s", ETA: "00:05", Total: "3.00MiB"},
		},
		{
			"curl_wrapper",
			"[curl]   7.5% of 100.00MiB at  5.00MiB/s ETA 00:18",
			&Progress{Progress: 7.5, Speed: "5.00MiB/s", ETA: "00:18", Total: "100.00MiB"},
		},
		{
			"hls_frag_preferred",
			"[download]  14.1% of ~   1.12GiB at 4.42MiB/s ETA 03:52 (frag 142/1004)",
			&Progress{Progress: 142.0 / 1004.0 * 100, Speed: "4.42MiB/s", ETA: "03:52", Total: "1.12GiB"},
		},
		{
			"hls_frag_below_min_uses_bytes",
			"[download]  50.0% of 10.00MiB at 1.00MiB/s ETA 00:10 (frag 2/4)",
			&Progress{Progress: 50.0, Speed: "1.00MiB/s", ETA: "00:10", Total: "10.00MiB"},
		},
		{
			"hls_frag_at_min_uses_frag",
			"[download]   0.5% of ~ 100.00MiB at 1.00MiB/s ETA 00:30 (frag 1/5)",
			&Progress{Progress: 20.0, Speed: "1.00MiB/s", ETA: "00:30", Total: "100.00MiB"},
		},
		{
			"hls_frag_zero_with_unknown_speed_eta",
			"[download] 0.0% of ~ 50.00MiB at Unknown B/s ETA Unknown (frag 0/1004)",
			&Progress{Progress: 0, Total: "50.00MiB"},
		},
		{
			"hls_frag_caps_at_100",
			"[download] 120.0% of ~ 1.00MiB at 1.00MiB/s ETA 00:01 (frag 10/5)",
			&Progress{Progress: 100.0, Speed: "1.00MiB/s", ETA: "00:01", Total: "1.00MiB"},
		},
		{
			"hls_frag_without_percentage",
			"[download] (frag 3/6)",
			&Progress{Progress: 50.0},
		},
		{
			"hls_frag_zero_total_falls_back",
			"[download] 10.0% of 1.00MiB at 1.00MiB/s ETA 00:01 (frag 0/0)",
			&Progress{Progress: 10.0, Speed: "1.00MiB/s", ETA: "00:01", Total: "1.00MiB"},
		},
		{
			"eta_unknown_has_no_eta",
			"[download]  42.0% of 100.00MiB at 3.00MiB/s ETA Unknown",
			&Progress{Progress: 42, Speed: "3.00MiB/s", Total: "100.00MiB"},
		},
		{
			"eta_missing_has_no_eta",
			"[download]  42.0% of 100.00MiB at 3.00MiB/s",
			&Progress{Progress: 42, Speed: "3.00MiB/s", Total: "100.00MiB"},
		},
		{
			"aria2c_native_19s",
			"[#a1b2c3 0.1MiB/50.2MiB(5%) CN:2 DL:1.2MiB ETA:19s]",
			&Progress{Progress: 5, Speed: "1.2MiB/s", ETA: "00:19", Total: "50.2MiB"},
		},
		{
			"aria2c_native_no_eta",
			"[#abc 4.0MiB/17.3MiB(23%) CN:16 DL:5.0MiB]",
			&Progress{Progress: 23, Speed: "5.0MiB/s", Total: "17.3MiB"},
		},
		{
			"aria2c_eta_1m42s",
			"[#a1b2 1.0MiB/10.0MiB(10%) CN:1 DL:1.0MiB ETA:1m42s]",
			&Progress{Progress: 10, Speed: "1.0MiB/s", ETA: "01:42", Total: "10.0MiB"},
		},
		{
			"aria2c_eta_3m",
			"[#a1b2 1.0MiB/10.0MiB(10%) CN:1 DL:1.0MiB ETA:3m]",
			&Progress{Progress: 10, Speed: "1.0MiB/s", ETA: "03:00", Total: "10.0MiB"},
		},
		{
			"aria2c_eta_1h2m3s",
			"[#a1b2 1.0MiB/10.0MiB(10%) CN:1 DL:1.0MiB ETA:1h2m3s]",
			&Progress{Progress: 10, Speed: "1.0MiB/s", ETA: "1:02:03", Total: "10.0MiB"},
		},
		{
			"aria2c_eta_1h",
			"[#a1b2 1.0MiB/10.0MiB(10%) CN:1 DL:1.0MiB ETA:1h]",
			&Progress{Progress: 10, Speed: "1.0MiB/s", ETA: "1:00:00", Total: "10.0MiB"},
		},
		{
			"aria2c_eta_59m59s",
			"[#a1b2 1.0MiB/10.0MiB(10%) CN:1 DL:1.0MiB ETA:59m59s]",
			&Progress{Progress: 10, Speed: "1.0MiB/s", ETA: "59:59", Total: "10.0MiB"},
		},
		{
			"aria2c_eta_0s_clears",
			"[#a1b2 0.0MiB/10.0MiB(0%) CN:1 DL:0B ETA:0s]",
			&Progress{Progress: 0, Speed: "0B/s", Total: "10.0MiB"},
		},
		{
			"aria2c_eta_2m9s",
			"[#a1b2 1.0MiB/10.0MiB(10%) CN:1 DL:1.0MiB ETA:2m9s]",
			&Progress{Progress: 10, Speed: "1.0MiB/s", ETA: "02:09", Total: "10.0MiB"},
		},
		{"non_progress_youtube", "[youtube] abc: Downloading webpage", nil},
		{"non_progress_info", "[info] abc: Downloading 1 format(s): 137+140", nil},
		{"non_progress_error", "[download] Got error: HTTP Error 403: Forbidden", nil},
		{"non_progress_destination", "[download] Destination: C:\\x\\video.mp4", nil},
		{"non_progress_plain", "plain text", nil},
		{"non_progress_empty", "", nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := ParseYTDLPLine(tc.line)
			if tc.want == nil {
				if got != nil {
					t.Fatalf("ParseYTDLPLine(%q) = %+v, want nil", tc.line, *got)
				}
				return
			}
			if got == nil {
				t.Fatalf("ParseYTDLPLine(%q) = nil, want %+v", tc.line, *tc.want)
			}
			if math.Abs(got.Progress-tc.want.Progress) > 1e-9 {
				t.Errorf("Progress = %v, want %v", got.Progress, tc.want.Progress)
			}
			if got.Speed != tc.want.Speed {
				t.Errorf("Speed = %q, want %q", got.Speed, tc.want.Speed)
			}
			if got.ETA != tc.want.ETA {
				t.Errorf("ETA = %q, want %q", got.ETA, tc.want.ETA)
			}
			if got.Total != tc.want.Total {
				t.Errorf("Total = %q, want %q", got.Total, tc.want.Total)
			}
		})
	}
}

func TestAria2cETAToMMSS(t *testing.T) {
	cases := []struct{ in, want string }{
		{"19s", "00:19"},
		{"1m42s", "01:42"},
		{"3m", "03:00"},
		{"1h2m3s", "1:02:03"},
		{"1h", "1:00:00"},
		{"59m59s", "59:59"},
		{"0s", ""},
		{"", ""},
		{"1m", "01:00"},
		{"2m9s", "02:09"},
		{"10h", "10:00:00"},
	}
	for _, tc := range cases {
		if got := aria2cETAToMMSS(tc.in); got != tc.want {
			t.Errorf("aria2cETAToMMSS(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestParseYTDLPLineHLSFragmentMonotonic(t *testing.T) {
	prev := -1.0
	for i := 0; i <= 100; i += 5 {
		line := "[download]  99.9% of ~ 10.00MiB at 1.00MiB/s ETA 00:01 (frag " +
			itoaTest(i) + "/100)"
		p := ParseYTDLPLine(line)
		if p == nil {
			t.Fatalf("nil progress for frag %d", i)
		}
		want := float64(i)
		if math.Abs(p.Progress-want) > 1e-9 {
			t.Fatalf("frag %d progress = %v, want %v", i, p.Progress, want)
		}
		if p.Progress < prev {
			t.Fatalf("progress went backwards: %v -> %v", prev, p.Progress)
		}
		prev = p.Progress
	}
}

func itoaTest(n int) string {
	if n == 0 {
		return "0"
	}
	var buf [20]byte
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	return string(buf[i:])
}
