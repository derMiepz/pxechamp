// Package guide holds the guide pages, embedded: pxechamp help --guide shows them.
package guide

import "embed"

// Pages are the pages, *.md; README.md lists them in order.
//
//go:embed *.md
var Pages embed.FS
