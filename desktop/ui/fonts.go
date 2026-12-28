package desktopui

import (
	_ "embed"
	"sync"

	"github.com/egoist/mygo/ui"
)

//go:embed fonts/SpaceGrotesk.ttf
var spaceGroteskTTF []byte

//go:embed fonts/JetBrainsMono.ttf
var jetBrainsMonoTTF []byte

var registerFontsOnce sync.Once

func RegisterFonts() {
	registerFontsOnce.Do(func() {
		_ = ui.RegisterFont(spaceGroteskTTF, "Space Grotesk")
		_ = ui.RegisterFont(jetBrainsMonoTTF, "JetBrains Mono")
	})
}
