package logo

import _ "embed"

// SVG is the vector brand logo, rasterized on demand by the UI at the exact
// pixel size it is displayed at.
//
//go:embed tidy-unpack.svg
var SVG string
