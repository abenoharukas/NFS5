package main

import (
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

func TestMain(m *testing.M) { nsgotest.Main(m) }

func TestCaptureNSGoScreenshots(t *testing.T) {
	if os.Getenv("NFS5_CAPTURE") == "" {
		t.Skip("set NFS5_CAPTURE=1 to render GPU screenshots")
	}
	var g *nfs5Game
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		return rootWithHook(cx, func(inst *nfs5Game) { g = inst })
	}, nsgotest.Size(800, 450), nsgotest.Idiom(core.IdiomDesktop), nsgotest.ManualFrames())

	outDir := filepath.Join("..", "screenshots")
	save := func(name string) {
		app.Advance(16 * time.Millisecond)
		if errMsg := g.errText.GetUntracked(); errMsg != "" {
			t.Fatalf("GPU/runtime error before %s: %s", name, errMsg)
		}
		img, err := app.GPUReadPixels("nfs5-view")
		if err != nil {
			t.Fatalf("GPUReadPixels(%s): %v", name, err)
		}
		f, err := os.Create(filepath.Join(outDir, name))
		if err != nil {
			t.Fatalf("create %s: %v", name, err)
		}
		defer f.Close()
		if err := png.Encode(f, img); err != nil {
			t.Fatalf("encode %s: %v", name, err)
		}
		t.Logf("saved %s (%dx%d)", name, img.Bounds().Dx(), img.Bounds().Dy())
	}

	// 1. Start line in pine forest with R32
	save("nsgo-r32-start.png")

	// 2. Same start view with R32 brake lights + 4 additive red halos ON!
	g.session.braking = true
	save("nsgo-r32-braking.png")
	g.session.braking = false

	// 3. Tour view at cargo ship bay (?tour=205)
	g.openTour()
	g.tourTime = 205
	g.tourPlaying = false
	save("nsgo-tour-cargo-ship.png")

	// 4. Tour view at fishing village (?tour=232)
	g.tourTime = 232
	save("nsgo-tour-village.png")
}
