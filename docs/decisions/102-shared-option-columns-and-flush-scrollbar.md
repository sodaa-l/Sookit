# 决策 102. 默认视图两组共享最大列数；滚动条贴白色外卡右缘

> 决策索引：[DEVELOPMENT.md](../DEVELOPMENT.md#决策索引)
> 日期：2026-12-21　来源：用户要求（1）视频区和音频区取较大的规则列数，例如视频按规则 2 列、音频 3 列时视频也改为 3 列；（2）滚动条贴到白色区域边缘。
> 关联：决策 101 的共享白色外卡；决策 93/87 的末行同列宽保留。未构建发布包，版本仍 .13。

## 默认视图列数

- `internal/ui/pages/sniffpage/helpers.go`：
  * `optionColumns(n)` 仍是单组基础规则：n<=0→0；n<=3→n；n==4→2；n>=5→3。
  * 新增 `sharedOptionColumns(videoCount, audioCount int) int { return max(optionColumns(videoCount), optionColumns(audioCount)) }`。视频组和音频组使用同一个结果列数。
  * `buildOptionRows(kind string, opts []sniff.ViewOption, cols int) []optionRow` 改为显式接收共享列数（不再组内自行算 `optionColumns(len(opts))`）；空 opts 或 cols<=0 返回 nil；每行 `optionRow.Cols=cols`，末行不足时仍保留空槽，卡片不拉伸。
- `actions.go buildOptions`：`opts := sniff.BuildViewOptions(info)` 后 `cols := sharedOptionColumns(len(opts.Video), len(opts.Audio))`，video/audio 两次都传 cols。
- 例子：视频 4 + 音频 3 → max(2,3)=3 → 视频 3+1（第 4 张在第二行第一列，和第一列等宽），音频 3 一张行三列，二者 X 坐标/列宽一致；视频 4 + 音频 2 → max(2,2)=2 → 视频 2+2、音频 2；只有一组时取组的规则值；两组都空无行。
- `defaultViewBody`、`optionRowView`、`optionCard` 未改；末行同宽由 grid 槽位保留。

## 滚动条贴边

- `internal/ui/pages/sniffpage/page.go contentPanelView`：外层 Column 从 `s.Padding(12,14)` 改为 `s.Padding(12,0,12,14)`（顶部12、右0、底部12、左14），移除面板右侧内边距；标签/视图切换行增加 `s.PaddingRight(14)`；三个滚动内容列（默认/表格/字幕）各增加 `s.PaddingRight(14)`。因此 ScrollView 本身向右延伸到共享白色外卡的内边缘，内容仍距白卡右边缘 14 DIP；标签行右侧对齐不变。ScrollView 加 `.Key("sniff-scroll")`，外层白卡的 Radius14/Border1/Overflow Clip 保留。
- MyGo beta.14 的 ScrollView 垂直滚动条画在自己的右缘：默认轨道宽 12 DIP（thumb 6 + 两侧各3），thumb 自然距右缘 3 DIP。给 ScrollView 加 `.ScrollbarInsets(s.Pad(0,-3,0,0))`，把轨道整体右移 3 DIP，6 DIP 拇指正好紧邻白卡 1px 边框；外卡 Overflow Clip 把超出部分裁在边框内。该写法依赖 beta.14 的 `Element.ScrollbarInsets`（`ui/scrollbar.go` 的 barGeometry 直接把 inset.Right 代入 x 计算，负数向右移）；若升级 MyGo 需重跑像素测试确认。

## 验证

- 新增 `TestSharedOptionColumnsTakeLargerRuleAcrossGroups`：表驱覆盖 (0,0)->0、(1,0)->1、(2,3)->3、(4,2)->2、(4,3)->3、(3,4)->3、(5,1)->3、(1,4)->2、(4,0)->2、(0,4)->2、(5,5)->3、(7,4)->3；Groups 的 rows、Cols、Cells 数、索引顺序都断言使用共享列。
- 新增 `TestSharedColumnsAlignVideoAndAudioCards`（880×1000）：设置 p.info、4 video/3 audio 选项，shared=3；断言 V1/V2/V3 同一行递增列、V4 换行且 X 与 V1 对齐且等宽、A1-A3 排成一行并与对应视频列 X/W 对齐、所有 video 行宽一致。
- 新增 `internal/ui/pages/sniffpage/scrollbar_ui_test.go` 的 `TestContentScrollbarFlushWithSharedWhiteCardEdge`：24 个视频格式（shared=3）在 880×820 溢出；MoveTo hover→Advance 300ms→Wheel(0,80)→Advance 300ms→Frame；验证第一张卡 Y 从 391.01 减到 311.01（确实滚动）；tt.Image 在 y=tabs.Y+120 从右扫到第一个非白像素即白卡 1px border（x=855），断言 borderX-1..borderX-6（x=849..854）为连续相同的 6px 非 border/非 surface 拇指像素、borderX-7 起为 surface；并断言最右列卡片 X+W 到 borderX 的 gap≈14 DIP（13..15），内容不被滚动条覆盖。修复前（默认3 DIP内缩）实测拇指为 x=846..851，修复后 x=849..854，紧邻 x=855 边框。
- page-level Tester 无 shell/kit 主题：默认 MyGo light，page background #FFFFFF、surface #F4F4F5、border #D9D9DE、Scrollbar thumb #A6A6A6；真实应用 kit 主题仍是 Surface #FFFFFF/Border #DCE7E3/Accent 等，geometry 相同。
- 现有 `TestBuildOptionRowsAdaptiveColumns` 调用改为显式传 `optionColumns(tc.n)`，仍验证基础规则；其它手动设置 rows 的测试改用 shared 列数；全 `go test ./internal/ui/pages/sniffpage`、全量 `CGO_ENABLED=0 go test ./...` 与 vet 结果见提交/进度记录。

