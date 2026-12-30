package uiapp

import (
	_ "embed"
	"github.com/egoist/mygo/ui"
)

//go:embed app_icon.png
var appIconPNG []byte

var appIconBitmap *ui.Bitmap

func appIcon() *ui.Bitmap {
	if appIconBitmap == nil {
		appIconBitmap, _ = ui.DecodeBitmap(appIconPNG)
	}
	return appIconBitmap
}

// brandIcon is a provider's mark in its own colours; what has none of its own takes the text's.
func brandIcon(c *ui.Context, svg *ui.SVG, size float32) {
	ui.Image(c, svg).Size(size, size).TextColor(c.Theme().Text)
}
