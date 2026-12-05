// Package herdrgraph holds the web page, embedded so the binary is all you install.
package herdrgraph

import "embed"

//go:embed web
var Web embed.FS
