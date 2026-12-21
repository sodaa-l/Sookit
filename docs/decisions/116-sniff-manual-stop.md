# 决策 116. 嗅探进行中手动停止（D-08）

> 日期：2026-12-21　实现 D-08（旧仓 do_sniff/stop_sniff 的“停止嗅探”）。

## 实现

- 嗅探主按钮在空闲时显示“嗅探”，点击走原 `startSniff`；`sniffing=true` 期间同一 `sniff-button`（Key 不变）文案切换为“停止嗅探”且保持可点击，点击调用 `onSniffButton` → `stopSniff`。状态徽标“嗅探中”、进度条与封面占位“正在嗅探…”仍在运行中显示。
- `stopSniff`：先 `p.gen.Add(1)` 使本轮代次作废（迟到的成功/失败/封面回调均被现有代次校验丢弃），取消并清空当前 sniff context（yt-dlp 通过 `proc`/sniff context 取消整个进程树，60 秒超时计时随之结束），取消封面兜底 `cancelCoverFallback()`，复位 `sniffing=false`、`failed=false`、`sniffErr=""`，提示“嗅探已停止”（info alert）并写内部日志“嗅探已停止”。不弹失败通知，不保存部分结果。
- `finishSniff` 正常结束时也释放当前 timeout context（`cancel` 并置空）；手动停止后的迟到 `finishSniff` 因 gen 不匹配直接返回，不会覆盖新一轮状态或发失败通知。停止后可立即重新点击嗅探开始新一轮。
- 已经成功加载并显示的封面/兜底缓存不因停止 sniff 而被清空；已完成的封面缓存/页级 cover fallback tried 集合保留（与嗅探代次解耦的封面文件缓存不受影响）。`Stop()` 退出清理仍取消 sniff 与 fallback。
- 浏览器直推 sniff 的忙碌拒绝（“Sookit 正在嗅探其他请求，请完成后再试”）不变；停止后自然可接受新请求。

## 测试

- 更新 `TestSniffShowsLoadingAndBlocksDuplicate` 为运行中按钮“停止嗅探”→ 点击取消 context、提示停止、不报失败、立即重新嗅探成功；
- 新增 `TestStopSniffDropsLateResultWithoutNotification`：SniffFunc 故意忽略 ctx 并在停止后返回旧结果，页面不显示旧结果/不报失败、保持“嗅探已停止”而非重新进入加载态。
- SniffFunc 真实路径的进程树终止沿用既有 `internal/sniff`/`internal/proc` 取消测试；未做真实公网慢请求手动停止的现场验证。
