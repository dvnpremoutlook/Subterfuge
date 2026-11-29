package pgstore

import "tidebound/frames"

// The frame format lives in package frames (shared with the WebAssembly replay).
type (
	Frame   = frames.Frame
	MapInfo = frames.MapInfo
)

var (
	Compact = frames.Compact
	MapOf   = frames.MapOf
)
