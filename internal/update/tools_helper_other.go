//go:build !windows

package update

import "errors"

// IsToolsUpdateHelper reports whether args asks this process to run the
// elevated yt-dlp/Deno update helper. The helper is Windows-only.
func IsToolsUpdateHelper(args []string) bool {
	for _, a := range args {
		if a == ToolsUpdateHelperArg {
			return true
		}
	}
	return false
}

// StartToolsUpdateHelper is unavailable outside Windows.
func StartToolsUpdateHelper() error {
	return errors.New("当前平台不支持管理员组件更新器")
}

// RunToolsUpdateHelper is unavailable outside Windows.
func RunToolsUpdateHelper() int { return 1 }
