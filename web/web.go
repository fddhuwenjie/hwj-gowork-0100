// Package web 通过 embed 托管前端静态资源。
package web

import "embed"

// StaticFS 内嵌前端静态资源（HTML/CSS/JS）。
//
//go:embed static
var StaticFS embed.FS
