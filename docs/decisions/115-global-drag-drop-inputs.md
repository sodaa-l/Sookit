# 决策 115. 本地文件/链接拖放填入输入框（D-07）

> 日期：2026-12-21　实现 D-07（旧版 PageBase 全局文件拖放）。

## 方案

- 使用 MyGo beta.14 原生 `ui.Element.OnFileDrop`（Explorer 等拖入本地文件/目录）与 `ui.Element.OnDataDrop(kit.TextDropOptions())`（其他应用拖入的 text/plain、text/uri-list 链接文本），未引入自定义窗口过程/WebView/cgo。
- `internal/ui/kit/drop.go`：`CleanDroppedPath` 去首尾空白与复制为路径引号、拒绝空/换行/NUL、`filepath.Clean`（不读盘）；`FirstDroppedPath` 取第一个有效路径（多个文件仅填第一个，对齐旧仓 urls[0]）；`DroppedText` 优先 URI-list 中首个非 file: 链接，其次单行纯文本（去引号），拒绝 file: 本地 URL、多行/空白/二进制不可读内容；`TextDropOptions` 仅声明 Text/URIList + Copy。
- 页面根容器注册拖放监听；子输入框优先接收，因此“拖到哪个输入框填哪个”由 MyGo 最内层元素规则处理；根容器再按旧仓优先级兜底。
- 工具页：
  - `toolspages.BurnPage`：视频/字幕输入各自 OnFocus 记录焦点目标并提供输入级 OnFileDrop；页面空白处文件拖放优先填当前焦点输入，否则填主视频框；成功清空 errMsg，无效路径显示“拖入的路径无效，请拖入本地视频或字幕文件”。`ReplacePage` 对视频/音频同理（焦点为音频则填音频，否则视频）。
  - `ExtractPage`：保留旧仓 `_drop_target = video` 最高优先级——页面根监听所有文件拖放都填视频框，不受输出目录等焦点影响；无效路径写 errMsg 且不改已有输入。
  - 所有拖入路径复用输入信号，启动时走现有 `BurnOutputPath/ReplaceOutputPath/ExtractOutputPath` 与 `preflightOutput`（存在性、非目录、输出不得与任一输入同路径/os.SameFile），不另造流程；仅改信号，无 UI 线程磁盘/外部进程阻塞。
- URL 页：`sniffpage`、`monitorpage`、`gifpage` 根容器接受拖入文本/链接（OnDataDrop）填入 `url` 信号并清除旧告警；无效/多行/不可读负载给出警告提示，不改 URL。本地文件拖入这些 URL 页显示“仅支持拖入链接文本/不支持本地文件”等警告，不以本地路径覆盖 URL，也不崩溃。嗅探继续用 yt-dlp 既有清洗/校验；监控/动图仍按各自入口逻辑处理。
- 不支持的数据类型（如二进制/图片）MyGo 不会匹配 Text/URIList 选项，元素不接收、不会崩溃；没有额外可展示事件时保持现状。

## 测试与边界

- 新增：`internal/ui/kit/drop_test.go`（清洗/引号/非法路径、URI-list 优先、单行文本、本地 file: 排除、多行/空白拒绝）；`toolspages/drop_test.go`（烧录焦点字幕优先、替换焦点音频优先、提取 _drop_target 优先、多文件取首、清洗、非法提示不改值）；`sniffpage/monitorpage/gifpage` 的 drop_test（链接填入/清告警、非法文本不改值、文件拖入警告且不改 URL）。
- Tester 无直接模拟 Windows OLE 文件拖放接口，MyGo 框架层 OnFileDrop/OnDataDrop 分发由其自测覆盖；页面业务处理以单测覆盖。原生桌面真实 Explorer 拖放建议人工冒烟（MANUAL_FOLLOWUPS）。
- 真实拖入多文件后续图片/文档类型过滤与原 Qt `LineEdit` 文本拖入行为略有差异，但保持“每页单目标、首路径、警告不崩溃”的约定。
