// Package web holds the files of the website, built into the program.
package web

import "embed"

//go:embed index.html support.html style.css app.js favicon.svg
var Files embed.FS
