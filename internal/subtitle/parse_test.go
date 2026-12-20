package subtitle

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

const sampleVTT = "WEBVTT\n\nNOTE test metadata\nignored\n\ncue-one\n00:01.000 --> 00:02.500 align:start\n<v Speaker><c.green>Hello &amp; <i>world</i></c><br>line two\n\n00:00:03.000 --> 00:00:04.000\nHello &amp; world\nline two\n"

func writeSubtitleFile(t *testing.T, dir, name, content string) string {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func readTextFile(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func cuePayloads(cues []cue) []string {
	out := make([]string, len(cues))
	for i, c := range cues {
		out[i] = c.payload
	}
	return out
}

func TestSampleVTTExportsSRTTXTAndVTT(t *testing.T) {
	dir := t.TempDir()
	source := writeSubtitleFile(t, dir, "source.vtt", sampleVTT)
	cues, err := readCues(source)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := cuePayloads(cues), []string{"Hello & world\nline two", "Hello & world\nline two"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("cues = %#v, want %#v", got, want)
	}
	st := &downloadState{ctx: context.Background()}
	files, err := exportTrack(st, source, "vtt", []string{"srt", "txt", "vtt"}, filepath.Join(dir, "export"))
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != 3 {
		t.Fatalf("expected 3 outputs, got %v", files)
	}
	wantSRT := "1\n00:00:01,000 --> 00:00:02,500\nHello &amp; world\nline two\n\n2\n00:00:03,000 --> 00:00:04,000\nHello &amp; world\nline two\n"
	wantTXT := "Hello & world\nline two\n\nHello & world\nline two\n"
	wantVTT := "WEBVTT\n\n00:00:01.000 --> 00:00:02.500\nHello &amp; world\nline two\n\n00:00:03.000 --> 00:00:04.000\nHello &amp; world\nline two\n"
	if got := readTextFile(t, files[0]); got != wantSRT {
		t.Fatalf("SRT = %q, want %q", got, wantSRT)
	}
	if got := readTextFile(t, files[1]); got != wantTXT {
		t.Fatalf("TXT = %q, want %q", got, wantTXT)
	}
	if got := readTextFile(t, files[2]); got != wantVTT {
		t.Fatalf("VTT = %q, want %q", got, wantVTT)
	}
}

func TestInlineTimestampsTagsEntitiesAndRepeatedCues(t *testing.T) {
	dir := t.TempDir()
	path := writeSubtitleFile(t, dir, "test.vtt", "WEBVTT\n\n00:00.000 --> 00:01.000\n<00:00.100><c>Hello</c> &lt;literal&gt;\n\n00:01.000 --> 00:02.000\nHello &lt;literal&gt;\n")
	cues, err := readCues(path)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"Hello <literal>", "Hello <literal>"}
	if got := cuePayloads(cues); !reflect.DeepEqual(got, want) {
		t.Fatalf("cues = %#v, want %#v", got, want)
	}
	files, err := exportTrack(&downloadState{ctx: context.Background()}, path, "vtt", []string{"vtt", "txt"}, filepath.Join(dir, "export"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(readTextFile(t, files[0]), "&lt;literal&gt;") {
		t.Fatalf("VTT did not escape literal tags: %q", readTextFile(t, files[0]))
	}
	if got, wantText := readTextFile(t, files[1]), "Hello <literal>\n\nHello <literal>\n"; got != wantText {
		t.Fatalf("TXT = %q, want %q", got, wantText)
	}
}

func TestYouTubeVTTWhitespaceLinesAfterTimingStayWithCue(t *testing.T) {
	dir := t.TempDir()
	path := writeSubtitleFile(t, dir, "youtube.vtt", "WEBVTT\nKind: captions\nLanguage: ja\n\n00:00:27.519 --> 00:00:57.270 align:start position:0%\n \n<00:00:27.720><c>First</c>\n\n00:00:57.270 --> 00:00:57.280 align:start position:0%\n \n \n\n00:00:57.280 --> 00:00:59.549 align:start position:0%\n \n<00:00:57.600><c>Second</c>\n")
	cues, err := readCues(path)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := cuePayloads(cues), []string{"First", "Second"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("cues = %#v, want %#v", got, want)
	}
}

func TestLiteralTagsAndEntitiesRoundTripInAllExports(t *testing.T) {
	dir := t.TempDir()
	source := writeSubtitleFile(t, dir, "source.vtt", "WEBVTT\n\n00:00.000 --> 00:01.000\n<b>Styled</b> &lt;b&gt;literal&lt;/b&gt; &amp; &amp;amp; &lt;00:00.500&gt;\nsecond line\n")
	payload := "Styled <b>literal</b> & &amp; <00:00.500>\nsecond line"
	files, err := exportTrack(&downloadState{ctx: context.Background()}, source, "vtt", []string{"srt", "txt", "vtt"}, filepath.Join(dir, "export"))
	if err != nil {
		t.Fatal(err)
	}
	for _, output := range files {
		text := readTextFile(t, output)
		switch filepath.Ext(output) {
		case ".txt":
			if text != payload+"\n" {
				t.Fatalf("TXT = %q, want %q", text, payload+"\n")
			}
		default:
			if !strings.Contains(text, "Styled &lt;b&gt;literal&lt;/b&gt; &amp; &amp;amp; &lt;00:00.500&gt;") {
				t.Fatalf("%s did not escape payload: %q", output, text)
			}
			cues, err := readCues(output)
			if err != nil {
				t.Fatal(err)
			}
			if len(cues) != 1 || cues[0].payload != payload {
				t.Fatalf("%s round trip payload = %#v, want %q", output, cues, payload)
			}
		}
	}
}

func TestIdentifiersSharingHeaderPrefixAreNotDropped(t *testing.T) {
	dir := t.TempDir()
	path := writeSubtitleFile(t, dir, "test.vtt", "WEBVTT\n\nNOTEworthy\n00:00.000 --> 00:01.000\nFirst\n\nSTYLE-example\n00:01.000 --> 00:02.000\nSecond\n")
	cues, err := readCues(path)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := cuePayloads(cues), []string{"First", "Second"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("cues = %#v, want %#v", got, want)
	}
}

func TestInvalidTimeAndEmptyPayloadFail(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "test.srt")
	for _, text := range []string{
		"1\n00:01:01,000 --> 00:00:00,000\nhi",
		"1\n00:99:01,000 --> 01:00:00,000\nhi",
		"1\n00:00:00,000 --> 00:00:01,000\n<b></b>",
		"1\nthis is not a subtitle",
	} {
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
		if _, err := readCues(path); err == nil {
			t.Fatalf("expected error for %q", text)
		}
	}
}

func TestSRTToleratesBOMAndCRLF(t *testing.T) {
	dir := t.TempDir()
	path := writeSubtitleFile(t, dir, "bom.srt", "\ufeff1\r\n00:00:01,000 --> 00:00:02,000\r\nHello &lt;world&gt;\r\n")
	cues, err := readCues(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(cues) != 1 || cues[0].start != 1000 || cues[0].end != 2000 || cues[0].payload != "Hello <world>" {
		t.Fatalf("unexpected cues: %#v", cues)
	}
}

func TestInvalidUTF8SubtitleFails(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "bad.srt")
	if err := os.WriteFile(path, []byte{0xff, 0xfe, 0x00}, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := readCues(path); err == nil {
		t.Fatal("expected invalid UTF-8 to fail")
	}
}

func TestPlainTextHandlesTagsCommentsAndEntities(t *testing.T) {
	cases := map[string]string{
		"<b>Styled</b> &lt;b&gt;literal&lt;/b&gt; &amp;amp;": "Styled <b>literal</b> &amp;",
		"a < b &amp; c":                  "a < b & c",
		"one<br/>two<!--comment-->three": "one\ntwothree",
		"<v Speaker><c.green>Hello</c>":  "Hello",
	}
	for input, want := range cases {
		if got := plainText(input); got != want {
			t.Errorf("plainText(%q) = %q, want %q", input, got, want)
		}
	}
}
