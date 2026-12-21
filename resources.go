package main

import (
	_ "embed"

	"github.com/egoist/mygo/ui"
)

// appIconPNG is the desktop app icon, also rendered into the Windows
// executable and installers by `go tool mygo build`.
//
//go:embed resources/icon.png
var appIconPNG []byte

// brandIcon is the in-app brand mark shown beside the app name.
var brandIcon = func() *ui.Bitmap {
	b, err := ui.DecodeBitmapScaled(appIconPNG, 128)
	if err != nil {
		return nil
	}
	return b
}()
