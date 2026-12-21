package kit

import (
	"path/filepath"
	"strings"

	"github.com/egoist/mygo/transfer"
)

// CleanDroppedPath normalises a path dropped from Explorer or another app:
// surrounding whitespace and copy-as-path quotes are removed and the result is
// cleaned exactly like a manually entered path. It never touches the disk.
func CleanDroppedPath(raw string) string {
	s := strings.TrimSpace(raw)
	s = strings.Trim(s, "\"'")
	s = strings.TrimSpace(s)
	if s == "" || strings.ContainsAny(s, "\r\n\x00") {
		return ""
	}
	return filepath.Clean(s)
}

// FirstDroppedPath returns the cleaned first path of a file drop. The legacy
// page filled only the first local URL when several files were dropped.
func FirstDroppedPath(files []string) string {
	for _, raw := range files {
		if p := CleanDroppedPath(raw); p != "" {
			return p
		}
	}
	return ""
}

// DroppedText extracts one plain-text or web-URL item from an external data
// drop. A URI list (for example dragging a link from a browser) wins over the
// plain-text fallback; local file URLs are ignored because files take the file
// drop path instead. Multi-line pasted text is rejected rather than guessed.
func DroppedText(drop transfer.Drop) string {
	if urls, err := drop.Data.URLs(); err == nil {
		for _, raw := range urls {
			u := strings.TrimSpace(raw)
			if u == "" {
				continue
			}
			if strings.HasPrefix(strings.ToLower(u), "file:") {
				continue
			}
			if strings.ContainsAny(u, "\r\n\x00") {
				continue
			}
			return u
		}
	}
	b, err := drop.Data.Read(transfer.Text)
	if err != nil {
		return ""
	}
	s := strings.TrimSpace(string(b))
	if s == "" || strings.ContainsAny(s, "\r\n\x00") {
		return ""
	}
	s = strings.TrimSpace(strings.Trim(s, "\"'"))
	return s
}

// TextDropOptions accepts plain text and web URLs dragged from another app.
// File drops are handled separately through Element.OnFileDrop.
func TextDropOptions() transfer.DropOptions {
	return transfer.DropOptions{
		Formats:    []transfer.Format{transfer.Text, transfer.URIList},
		Operations: transfer.Copy,
	}
}
