// Package templates embeds the default templates shipped with s3-proxy.
package templates

import "embed"

// FS contains the default templates.
//
//go:embed *.tpl
var FS embed.FS
