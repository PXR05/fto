package desktopui

import (
	_ "embed"
	"sync"

	"github.com/egoist/mygo/ui"
)

//go:embed fonts/Satoshi-Regular.ttf
var satoshiRegularTTF []byte

//go:embed fonts/Satoshi-Medium.ttf
var satoshiMediumTTF []byte

//go:embed fonts/Satoshi-Bold.ttf
var satoshiBoldTTF []byte

//go:embed fonts/JetBrainsMono.ttf
var jetBrainsMonoTTF []byte

var registerFontsOnce sync.Once

func RegisterFonts() {
	registerFontsOnce.Do(func() {
		_ = ui.RegisterFont(satoshiRegularTTF, "Satoshi")
		_ = ui.RegisterFont(satoshiMediumTTF, "Satoshi")
		_ = ui.RegisterFont(satoshiBoldTTF, "Satoshi")
		_ = ui.RegisterFont(jetBrainsMonoTTF, "JetBrains Mono")
	})
}
