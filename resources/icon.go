package resources

import (
	_ "embed"
	"sync"

	"github.com/egoist/mygo/ui"
)

//go:embed icon.png
var iconPNG []byte

// AppLogo decodes the application icon only when About is first opened.
var AppLogo = sync.OnceValue(func() *ui.Bitmap {
	logo, err := ui.DecodeBitmapScaled(iconPNG, 144)
	if err != nil {
		panic(err)
	}
	return logo
})
