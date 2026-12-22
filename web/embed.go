// Package web embeds the dashboard assets into the binary, so the
// monitor ships as a single executable with no static-file setup.
package web

import "embed"

// Assets contains dashboard.html, styles.css and app.js.
//
//go:embed dashboard.html styles.css app.js
var Assets embed.FS
