package telegram

import (
	"image"
	"image/color"
	"testing"

	"golang.org/x/image/font"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/font/sfnt"
)

// TestTerminalCJKFontResolves guards the screenshot path regression where the
// renderer only knew Debian font locations and silently fell back to a Latin
// only face, turning every Chinese cell into a box.
func TestTerminalCJKFontResolves(t *testing.T) {
	fonts, err := loadTerminalFonts()
	if err != nil {
		t.Fatalf("loadTerminalFonts: %v", err)
	}
	if fonts.cjk == nil {
		t.Skip("no CJK font installed on this host")
	}
	var buffer sfnt.Buffer
	for _, r := range "中文终端" {
		index, err := fonts.cjk.GlyphIndex(&buffer, r)
		if err != nil || index == 0 {
			t.Fatalf("alleged CJK font has no glyph for %q", r)
		}
	}
}

// TestTerminalCJKTextDrawsInk asserts that Chinese text actually rasterises.
// Without a matching face the drawer emits no pixels at all, so a blank image
// is exactly the bug users see as a row of boxes.
func TestTerminalCJKTextDrawsInk(t *testing.T) {
	fonts, err := loadTerminalFonts()
	if err != nil {
		t.Fatalf("loadTerminalFonts: %v", err)
	}
	if fonts.cjk == nil {
		t.Skip("no CJK font installed on this host")
	}
	mono, err := opentype.NewFace(fonts.mono, &opentype.FaceOptions{Size: 14, DPI: 72, Hinting: font.HintingFull})
	if err != nil {
		t.Fatalf("mono face: %v", err)
	}
	defer mono.Close()
	cjk, err := opentype.NewFace(fonts.cjk, &opentype.FaceOptions{Size: 14, DPI: 72, Hinting: font.HintingFull})
	if err != nil {
		t.Fatalf("cjk face: %v", err)
	}
	defer cjk.Close()

	faces := terminalFaces{mono: mono, cjk: cjk}
	if got := faces.faceFor('中'); got != cjk {
		t.Fatalf("faceFor('中') should pick the CJK face")
	}

	img := image.NewRGBA(image.Rect(0, 0, 6*terminalImageCellWidth, terminalImageCellHeight))
	drawTerminalText(img, img.Bounds(), "中文终端", color.RGBA{R: 255, G: 255, B: 255, A: 255}, faces)
	if ink := countInk(img); ink < 20 {
		t.Fatalf("Chinese text rendered %d ink pixels, expected a visible glyph", ink)
	}
}

// TestTerminalSymbolGlyphsDraw guards the other half of the screenshot
// regression: Codex and Claude draw their panels with box drawing, arrows and
// status marks, which the bundled Go Mono face does not have, so those cells
// used to come out as solid blocks.
func TestTerminalSymbolGlyphsDraw(t *testing.T) {
	fonts, err := loadTerminalFonts()
	if err != nil {
		t.Fatalf("loadTerminalFonts: %v", err)
	}
	if fonts.symbol == nil {
		t.Skip("no installed font covers box drawing on this host")
	}
	mono, err := opentype.NewFace(fonts.mono, &opentype.FaceOptions{Size: 14, DPI: 72, Hinting: font.HintingFull})
	if err != nil {
		t.Fatalf("mono face: %v", err)
	}
	defer mono.Close()
	symbol, err := opentype.NewFace(fonts.symbol, &opentype.FaceOptions{Size: 14, DPI: 72, Hinting: font.HintingFull})
	if err != nil {
		t.Fatalf("symbol face: %v", err)
	}
	defer symbol.Close()
	var cjk font.Face = mono
	if fonts.cjk != nil {
		if face, err := opentype.NewFace(fonts.cjk, &opentype.FaceOptions{Size: 14, DPI: 72, Hinting: font.HintingFull}); err == nil {
			defer face.Close()
			cjk = face
		}
	}
	faces := terminalFaces{mono: mono, symbol: symbol, cjk: cjk}
	// Go Mono already carries some box drawing glyphs, so pick a sample rune the
	// bundled face really lacks and assert the fallback takes over for it.
	probe := rune(0)
	for _, r := range terminalSymbolSample {
		if !faceCoversRune("mono", fonts.mono, r) && faceCoversRune("symbol", fonts.symbol, r) {
			probe = r
			break
		}
	}
	if probe == 0 {
		t.Skip("symbol font adds no glyphs beyond the bundled mono face")
	}
	if got := faces.faceFor(probe); got != symbol {
		t.Fatalf("faceFor(%q) should pick the symbol face", probe)
	}
	img := image.NewRGBA(image.Rect(0, 0, 4*terminalImageCellWidth, terminalImageCellHeight))
	drawTerminalText(img, img.Bounds(), "─│✓→", color.RGBA{R: 255, G: 255, B: 255, A: 255}, faces)
	if ink := countInk(img); ink < 20 {
		t.Fatalf("symbol text rendered %d ink pixels, expected visible strokes", ink)
	}
}

func countInk(img image.Image) int {
	ink := 0
	for y := img.Bounds().Min.Y; y < img.Bounds().Max.Y; y++ {
		for x := img.Bounds().Min.X; x < img.Bounds().Max.X; x++ {
			if _, _, _, a := img.At(x, y).RGBA(); a != 0 {
				ink++
			}
		}
	}
	return ink
}
