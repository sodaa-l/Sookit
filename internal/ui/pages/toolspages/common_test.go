package toolspages

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestOutputPathResolution(t *testing.T) {
	root := t.TempDir()
	videoDir := filepath.Join(root, "素材 目录")
	video := filepath.Join(videoDir, "第 01 集.final.mp4")
	outDir := filepath.Join(root, "输出 目录")
	explicit := filepath.Join(root, "自定义 目录", "成片 最终.mkv")
	dottedDir := filepath.Join(root, "out.v1")
	base := "第 01 集.final"
	kinds := []struct {
		name   string
		suffix string
		fn     func(string, string) (string, error)
	}{
		{"burn", "_sub.mkv", BurnOutputPath},
		{"replace", "_newaudio.mkv", ReplaceOutputPath},
		{"extract", ".m4a", ExtractOutputPath},
	}
	for _, kind := range kinds {
		t.Run(kind.name, func(t *testing.T) {
			wantDefault := filepath.Join(videoDir, base+kind.suffix)
			wantInDir := filepath.Join(outDir, base+kind.suffix)
			cases := []struct {
				name, video, out, want string
				wantErr                bool
			}{
				{"default same dir", video, "", wantDefault, false},
				{"whitespace output is default", "  " + video + "  ", "   ", wantDefault, false},
				{"directory", video, outDir, wantInDir, false},
				{"directory with trailing separator", video, outDir + string(filepath.Separator), wantInDir, false},
				{"dotted directory picked with separator", video, dottedDir + string(filepath.Separator), filepath.Join(dottedDir, base+kind.suffix), false},
				{"explicit full path", video, explicit, explicit, false},
				{"explicit full path with spaces", video, explicit, explicit, false},
				{"forward slash path", "D:/视频 目录/片段 01.mp4", "", "D:/视频 目录/片段 01" + kind.suffix, false},
				{"no extension input", filepath.Join(videoDir, "无扩展名 视频"), "", filepath.Join(videoDir, "无扩展名 视频"+kind.suffix), false},
				{"leading dot basename", filepath.Join(videoDir, ".clip"), "", filepath.Join(videoDir, ".clip"+kind.suffix), false},
				{"empty video", "", "", "", true},
				{"whitespace video", "   ", outDir, "", true},
			}
			for _, tc := range cases {
				t.Run(tc.name, func(t *testing.T) {
					got, err := kind.fn(tc.video, tc.out)
					if tc.wantErr {
						if err == nil {
							t.Fatalf("expected error, got path %q", got)
						}
						return
					}
					if err != nil {
						t.Fatalf("unexpected error: %v", err)
					}
					if got != tc.want {
						t.Fatalf("path = %q, want %q", got, tc.want)
					}
				})
			}
		})
	}
}

func TestMediaBaseName(t *testing.T) {
	cases := []struct{ in, want string }{
		{"第 01 集.final.mp4", "第 01 集.final"},
		{`D:\素材 目录\片段 01.mkv`, "片段 01"},
		{"/home/user/片段 02", "片段 02"},
		{"a.b.c.mp4", "a.b.c"},
		{".clip", ".clip"},
	}
	for _, tc := range cases {
		if got := mediaBaseName(tc.in); got != tc.want {
			t.Errorf("mediaBaseName(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestPreflightOutputReadableErrors(t *testing.T) {
	dir := t.TempDir()
	v := filepath.Join(dir, "视频 文件.mp4")
	writeEmptyFile(t, v)
	if err := preflightOutput(filepath.Join(dir, "out.mkv"), inputSpec{"视频文件", filepath.Join(dir, "不存在.mp4")}); err == nil || !strings.Contains(err.Error(), "视频文件不存在") {
		t.Errorf("missing input error = %v", err)
	}
	if err := preflightOutput(filepath.Join(dir, "missing", "out.mkv"), inputSpec{"视频文件", v}); err == nil || !strings.Contains(err.Error(), "输出目录不存在") {
		t.Errorf("missing output dir error = %v", err)
	}
	if err := preflightOutput(dir, inputSpec{"视频文件", v}); err == nil || !strings.Contains(err.Error(), "输出路径是目录") {
		t.Errorf("directory output error = %v", err)
	}
	if err := preflightOutput(filepath.Join(dir, "out.mkv"), inputSpec{"视频文件", dir}); err == nil || !strings.Contains(err.Error(), "是目录") {
		t.Errorf("directory input error = %v", err)
	}
}
