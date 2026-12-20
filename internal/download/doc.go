// Package download ports Sookit's yt-dlp download layer: command assembly in
// the legacy argument order, line-streamed execution with cancellation and
// diagnostics, artifact collection, progress parsing, and cover downloads.
//
// The package only writes to destinations the caller supplies (output or
// workspace directories, the subtitle manifest path, the cover file) and to a
// temporary --print-to-file list under the OS temp directory.
package download
