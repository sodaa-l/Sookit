package main

import (
	"sookit/internal/app"
	"sookit/internal/ui/kit"
	"sookit/internal/ui/pages/gifpage"
	"sookit/internal/ui/pages/monitorpage"
	"sookit/internal/ui/pages/queuepage"
	"sookit/internal/ui/pages/settingspage"
	"sookit/internal/ui/pages/sniffpage"
	"sookit/internal/ui/pages/toolspages"
	"sookit/internal/ui/shell"
)

// pageSet keeps the concrete page controllers reachable from the desktop
// chrome (the browser bridge starts the same sniff/gif/monitor pages the user
// sees) and exposes the shell's navigation list.
type pageSet struct {
	sniff    *sniffpage.Page
	gif      *gifpage.Page
	monitor  *monitorpage.Page
	queue    *queuepage.Page
	settings *settingspage.Page
	list     []shell.Page
}

// buildPages mounts every native page once; the shell keeps hidden pages
// alive so inputs and scroll positions survive navigation.
func buildPages(a *app.App) []shell.Page {
	return buildPageSet(a).list
}

func buildPageSet(a *app.App) *pageSet {
	sniffP := sniffpage.New(a)
	gifP := gifpage.New(a)
	monitorP := monitorpage.New(a)
	settingsP := settingspage.New(a)
	queueP := queuepage.New(a)
	return &pageSet{
		sniff: sniffP, gif: gifP, monitor: monitorP, queue: queueP, settings: settingsP,
		list: []shell.Page{
			{ID: "sniff", Title: "视频嗅探", Icon: kit.Get("sniff"), View: sniffP.View},
			{ID: "monitor", Title: "直播监控", Icon: kit.Get("monitor"), View: monitorP.View},
			{ID: "gif", Title: "动图下载", Icon: kit.Get("gif"), View: gifP.View},
			{ID: "subtitle", Title: "字幕烧录", Icon: kit.Get("subtitle"), View: toolspages.NewBurn(a).View},
			{ID: "replace", Title: "音频覆盖", Icon: kit.Get("replace"), View: toolspages.NewReplace(a).View},
			{ID: "extract", Title: "音频提取", Icon: kit.Get("extract"), View: toolspages.NewExtract(a).View},
			{ID: "queue", Title: "任务队列", Icon: kit.Get("queue"), View: queueP.View},
			{ID: "settings", Title: "设置", Icon: kit.Get("settings"), View: settingsP.View},
		},
	}
}
