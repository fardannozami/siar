// Package web meng-embed hasil build frontend.
package web

import "embed"

//go:embed all:dist
var Dist embed.FS
