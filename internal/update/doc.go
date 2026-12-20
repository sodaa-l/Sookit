// Package update implements Sookit's self-update checks and the management of
// the bundled yt-dlp and Deno runtimes without depending on the UI or on cgo.
//
// It is a pure Go port of the old core/app_update.py and the update half of
// core/ytdlp_utils.py. Network operations accept a context.Context for
// cancellation/timeouts and an *http.Client for transport injection, so tests
// stay on httptest servers; all filesystem operations take explicit target
// directories and never touch the real user profile unless the caller asks.
//
// Write permission is probed by creating a small probe file. When the target
// directory is not writable the returned error wraps ErrNeedsElevation; this
// package never attempts to change ACLs or raise privileges by itself.
package update
