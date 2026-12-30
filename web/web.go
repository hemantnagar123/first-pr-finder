// Package web holds the files of the website, built into the program.
package web

import "embed"

//go:embed index.html support.html style.css app.js favicon.svg favicon.png google8f1260636e417154.html robots.txt sitemap.xml
var Files embed.FS
