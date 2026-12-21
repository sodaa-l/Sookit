// Command browser-bridge prepares and registers the source-layout Chrome
// Native Messaging bridge for the current checkout.
package main

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"

	"sookit/internal/browser"
)

func main() {
	buildOnly := flag.Bool("build-only", false, "只重建源码桥接产物和启动配置，不写注册表")
	sourceRoot := flag.String("source-root", "", "源码目录（默认当前目录）")
	flag.Parse()
	root := *sourceRoot
	if root == "" {
		working, err := os.Getwd()
		if err != nil {
			fail(err)
		}
		root = working
	}
	absolute, err := filepath.Abs(root)
	if err != nil {
		fail(err)
	}
	layout := browser.Layout{Frozen: false, ProjectRoot: absolute}
	if *buildOnly {
		if err := browser.PrepareSourceBridge(layout); err != nil {
			fail(err)
		}
		fmt.Println("本机桥接已准备：" + layout.HostManifestPath())
		fmt.Println("在 chrome://extensions 加载已解压的扩展：" + layout.ExtensionDir())
		return
	}
	if err := browser.Repair(browser.RepairOptions{Layout: layout}); err != nil {
		fail(err)
	}
	fmt.Println("本机桥接已注册：" + layout.HostManifestPath())
	fmt.Println("在 chrome://extensions 加载已解压的扩展：" + layout.ExtensionDir())
}

func fail(err error) {
	fmt.Fprintln(os.Stderr, "错误：", err)
	os.Exit(1)
}
