// Package page is the page of appkatalog-wui and appkatalog-gui (spec 6.1),
// built from ../../web by web/build.sh: index.html and the bundled app.js.
package page

import "embed"

// Files are the page's files.
//
//go:embed index.html app.js
var Files embed.FS
