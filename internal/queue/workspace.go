package queue

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const (
	workspacePrefix = "._sookit_tmp_"
	crockfordBase32 = "0123456789ABCDEFGHJKMNPQRSTVWXYZ"
)

// newULID returns a 26-character Crockford Base32 ULID: 10 chars of 48-bit
// millisecond timestamp followed by 16 chars (80 bits) of randomness.
func newULID(now time.Time) string {
	var out [26]byte
	ts := uint64(now.UnixMilli())
	for i := 9; i >= 0; i-- {
		out[i] = crockfordBase32[ts&0x1F]
		ts >>= 5
	}
	var rb [10]byte
	if _, err := rand.Read(rb[:]); err != nil {
		// crypto/rand is not expected to fail; keep workspace names unique with
		// a simple fallback instead of panicking.
		x := uint64(now.UnixNano()) ^ uint64(os.Getpid())<<32
		for i := range rb {
			x ^= x << 13
			x ^= x >> 7
			x ^= x << 17
			rb[i] = byte(x)
		}
	}
	var bitBuf uint32
	bits := 0
	next := 0
	for i := 10; i < 26; i++ {
		for bits < 5 {
			bitBuf = bitBuf<<8 | uint32(rb[next])
			next++
			bits += 8
		}
		bits -= 5
		out[i] = crockfordBase32[(bitBuf>>uint(bits))&0x1F]
	}
	return string(out[:])
}

func randomHex(nBytes int) (string, bool) {
	b := make([]byte, nBytes)
	if _, err := rand.Read(b); err != nil {
		return "", false
	}
	return hex.EncodeToString(b), true
}

// isSookitWorkspacePath accepts only absolute paths whose basename is the
// workspace prefix followed by one complete 26-character Crockford ULID —
// exactly the names newULID generates. The startup cleanup only deletes
// directories that still pass this structural check, so a damaged or
// tampered registry entry such as "x/._sookit_tmp_anything" is skipped.
func isSookitWorkspacePath(path string) bool {
	if path == "" || strings.ContainsRune(path, 0) || !filepath.IsAbs(path) {
		return false
	}
	base := filepath.Base(filepath.Clean(path))
	if !strings.HasPrefix(base, workspacePrefix) {
		return false
	}
	suffix := base[len(workspacePrefix):]
	if len(suffix) != 26 {
		return false
	}
	for i := 0; i < len(suffix); i++ {
		if !strings.ContainsRune(crockfordBase32, rune(suffix[i])) {
			return false
		}
	}
	return true
}

// safeTaskID reports whether an id loaded from completed_tasks.json may be
// used as a single filename component (covers/<task_id>.jpg). Generated IDs
// are 8 hex characters; underscores and hyphens stay accepted for forward
// compatibility. Path separators, drive colons, dots-only names and NUL are
// rejected so tampered records cannot escape the cover directory.
func safeTaskID(id string) bool {
	if id == "" || len(id) > 64 || id == "." || id == ".." {
		return false
	}
	for _, r := range id {
		if !((r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '_' || r == '-') {
			return false
		}
	}
	return filepath.Base(id) == id
}

func (m *Manager) loadWorkspacesFile() []string {
	data, err := os.ReadFile(m.activeWorkspacesFile)
	if err != nil {
		return nil
	}
	var paths []string
	if err := json.Unmarshal(data, &paths); err != nil {
		return nil
	}
	return paths
}

// cleanupStaleWorkspacesLocked implements the startup/close cleanup from the
// old manager: only paths recorded in active_workspaces.json are considered,
// then the registry is reset to []. It never scans user directories.
func (m *Manager) cleanupStaleWorkspacesLocked() {
	loaded := m.loadWorkspacesFile()
	for _, path := range loaded {
		if isSookitWorkspacePath(path) {
			_ = os.RemoveAll(path)
		}
	}
	m.workspaces = []string{}
	_ = m.saveWorkspacesLocked()
}

func (m *Manager) saveWorkspacesLocked() error {
	list := m.workspaces
	if list == nil {
		list = []string{}
	}
	data, err := marshalIndentJSON(list)
	if err != nil {
		return err
	}
	return writeFileAtomic(m.activeWorkspacesFile, data, 0o644)
}

// registerWorkspaceLocked records a workspace path before its directory is
// created, so a crash between the two steps never leaves an unregistered
// workspace behind.
func (m *Manager) registerWorkspaceLocked(path string) {
	if path == "" {
		return
	}
	for _, p := range m.workspaces {
		if p == path {
			return
		}
	}
	m.workspaces = append(m.workspaces, path)
	_ = m.saveWorkspacesLocked()
}

func (m *Manager) unregisterWorkspaceLocked(path string) {
	if path == "" {
		return
	}
	for i, p := range m.workspaces {
		if p == path {
			m.workspaces = append(m.workspaces[:i], m.workspaces[i+1:]...)
			_ = m.saveWorkspacesLocked()
			return
		}
	}
}

func (m *Manager) ensureWorkspaceLocked(t *task) {
	if t.workspace != "" || t.outputDir == "" {
		return
	}
	if t.typ != TaskTypeYTDLP && !t.useWorkspace {
		return
	}
	for attempt := 0; attempt < 8; attempt++ {
		ws := filepath.Join(t.outputDir, workspacePrefix+newULID(time.Now()))
		if _, err := os.Stat(ws); err == nil {
			continue
		}
		// Register first so even a crash during MkdirAll leaves a trace to clean.
		m.registerWorkspaceLocked(ws)
		if err := os.MkdirAll(ws, 0o755); err != nil {
			m.unregisterWorkspaceLocked(ws)
			return
		}
		markWorkspaceHidden(ws)
		t.workspace = ws
		return
	}
}

// removeWorkspaceLocked deletes a workspace directory and unregisters it. Used
// while m.mu is already held (finish paths).
func (m *Manager) removeWorkspaceLocked(path string) {
	if path == "" {
		return
	}
	_ = os.RemoveAll(path)
	m.unregisterWorkspaceLocked(path)
}

// removeWorkspace deletes a workspace and unregisters it without holding m.mu
// across the directory walk.
func (m *Manager) removeWorkspace(path string) {
	if path == "" {
		return
	}
	_ = os.RemoveAll(path)
	m.mu.Lock()
	m.unregisterWorkspaceLocked(path)
	m.mu.Unlock()
}

// finalizeWorkspaceLocked moves a completed task's outputs from its workspace
// into the user's output directory (falling back to the currently configured
// default download directory when a file cannot be placed there), using the
// old `_1`, `_2` suffix rule to avoid overwrites. The workspace is removed
// only when every source file was moved.
func (m *Manager) finalizeWorkspaceLocked(t *task) []string {
	srcs := append([]string(nil), t.outputFiles...)
	if len(srcs) == 0 {
		entries, err := os.ReadDir(t.workspace)
		if err == nil {
			for _, entry := range entries {
				info, err := entry.Info()
				if err == nil && info.Mode().IsRegular() {
					srcs = append(srcs, filepath.Join(t.workspace, entry.Name()))
				}
			}
		}
	}

	var destCandidates []string
	if t.outputDir != "" {
		destCandidates = append(destCandidates, t.outputDir)
	}
	if m.downloadsDir != nil {
		if fallback := strings.TrimSpace(m.downloadsDir()); fallback != "" {
			destCandidates = append(destCandidates, fallback)
		}
	}

	moved := make([]string, 0, len(srcs))
	for _, src := range srcs {
		if src == "" {
			continue
		}
		placed := ""
		for _, destDir := range destCandidates {
			info, err := os.Stat(destDir)
			if err != nil || !info.IsDir() {
				continue
			}
			p, err := moveUniqueFile(src, destDir)
			if err == nil {
				placed = p
				break
			}
		}
		if placed != "" {
			moved = append(moved, placed)
		}
	}

	allMoved := len(srcs) > 0 && len(moved) == len(srcs)
	if allMoved {
		m.removeWorkspaceLocked(t.workspace)
	}
	return moved
}

func splitNameExt(name string) (base, ext string) {
	ext = filepath.Ext(name)
	if ext == name { // dotfile: Python's os.path.splitext gives no extension
		ext = ""
	}
	return strings.TrimSuffix(name, ext), ext
}

func moveUniqueFile(src, destDir string) (string, error) {
	name := filepath.Base(src)
	base, ext := splitNameExt(name)
	for counter := 0; ; counter++ {
		candidate := name
		if counter > 0 {
			candidate = fmt.Sprintf("%s_%d%s", base, counter, ext)
		}
		target := filepath.Join(destDir, candidate)
		if _, err := os.Lstat(target); err == nil {
			continue
		} else if !os.IsNotExist(err) {
			return "", err
		}
		if err := moveFile(src, target); err != nil {
			// Another process may have created the target between Lstat and
			// Rename. Retry with the next suffix in that case.
			if _, statErr := os.Lstat(target); statErr == nil {
				continue
			}
			return "", err
		}
		return target, nil
	}
}

// moveFile renames within a volume (the normal case: workspace and output dir
// share a volume), with a copy+remove fallback for cross-volume fallback moves.
func moveFile(src, target string) error {
	if err := os.Rename(src, target); err == nil {
		return nil
	}
	info, err := os.Stat(src)
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("无法移动非普通文件: %s", src)
	}
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	out, err := os.OpenFile(target, os.O_WRONLY|os.O_CREATE|os.O_EXCL, info.Mode().Perm())
	if err != nil {
		in.Close()
		return err
	}
	_, copyErr := io.Copy(out, in)
	closeOutErr := out.Close()
	closeInErr := in.Close()
	if copyErr == nil {
		copyErr = closeOutErr
	}
	if copyErr == nil {
		copyErr = closeInErr
	}
	if copyErr != nil {
		_ = os.Remove(target)
		return copyErr
	}
	if err := os.Remove(src); err != nil {
		_ = os.Remove(target)
		return err
	}
	return nil
}
