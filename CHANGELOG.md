# Changelog

## 261220.13

- D-05（决策 111，部分取代 110）：普通权限 Sookit 定时/手动检查并通知更新；用户确认后经 UAC 启动同 exe 的更新 helper，由 MyGo 签名更新核心校验、下载、原子替换与回滚，进度可取消，成功后普通权限重启。
- 自维护 NSIS：默认 Program Files、管理员、可改目录；组件选择页（完整/精简/自定义，FFmpeg/ffprobe、yt-dlp/Deno）；已存在组件不降级；包含 .mygo-files、旧当前用户安装提示；卸载可选删除 %APPDATA%\Sookit / %LOCALAPPDATA%\Sookit（默认保留，静默不删）。组件 FFmpeg 8.1.1 固定哈希，yt-dlp/Deno 用 GitHub latest release + 摘要校验。
- 工具检查：恢复 yt-dlp/Deno（内置）与 PATH yt-dlp 的后台检查：启动约 2 秒首查，成功 4 小时 ±15% 抖动，失败 5 分钟起指数退避封顶 1 小时；新版本通知遵守现有 toast 开关与焦点门控。
- D-01/D-02: 浏览器扩展直推 sniff/parse_gif/monitor 与 download_best 对齐旧仓（目录/增强嗅探/yt-dlp 预检/迟到 X 封面）。
- D-09: 动图解析结果通知（成功含数量摘要、失败/超时、未找到动图，点击回 gif 页）。
- 旧 PyQt6（Inno Setup）升级迁移：沿用旧目录、确认后清理旧程序/旧卸载器/旧卸载登记，保留原 `tools`（含用户已更新组件）与 %APPDATA%/%LOCALAPPDATA% 数据，不运行旧卸载器；安装器预置 Chrome 宿主清单。
- 字幕烧录改为内联 -vf 字幕滤镜，兼容 FFmpeg 9 移除的 -filter_script:v（决策 112）。
