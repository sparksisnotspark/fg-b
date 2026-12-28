package app

import (
	"github.com/egoist/mygo/ui"
)

// brandIcon is the in-app brand mark shown beside the app name.
var brandIcon *ui.Bitmap

// SetBrandIcon decodes the desktop icon used in the sidebar brand header.
func SetBrandIcon(iconPNG []byte) {
	b, err := ui.DecodeBitmapScaled(iconPNG, 128)
	if err != nil {
		brandIcon = nil
		return
	}
	brandIcon = b
}
