// Package web holds the page. It is plain ES modules: nothing to build but the
// AI's WebAssembly (see the Makefile).
package web

import "embed"

//go:embed *
var Files embed.FS
