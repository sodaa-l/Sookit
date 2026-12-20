// Package sniff owns yt-dlp discovery/invocation and the pure-Go normalisation
// of its metadata: format classification (decision 57), default-view option
// merging (decisions 47/58/60), thumbnails/X poster extraction, channel
// listings, live status and GIF entry classification.
//
// External processes are launched only through internal/proc. Nothing here
// imports a UI package; all pure functions are headless-testable.
package sniff
