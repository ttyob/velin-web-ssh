package telegram

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"io"
	"os"
	"path/filepath"
	goruntime "runtime"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"

	uv "github.com/charmbracelet/ultraviolet"
	vt "github.com/charmbracelet/x/vt"
	"github.com/ttyob/velin-web-ssh/internal/sessionbridge"
	"golang.org/x/image/font"
	"golang.org/x/image/font/gofont/gomono"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/font/sfnt"
	"golang.org/x/image/math/fixed"
)

const (
	terminalImageCellWidth  = 9
	terminalImageCellHeight = 18
	terminalImageMargin     = 18
	terminalImageMaxCols    = 500
	terminalImageMaxRows    = 200
)

var terminalTheme = struct {
	bg, fg, cursor color.RGBA
}{
	bg:     color.RGBA{R: 17, G: 19, B: 24, A: 255},
	fg:     color.RGBA{R: 216, G: 222, B: 234, A: 255},
	cursor: color.RGBA{R: 129, G: 161, B: 255, A: 255},
}

type terminalFontData struct {
	mono, cjk *sfnt.Font
}

var terminalFonts struct {
	sync.Once
	data terminalFontData
	err  error
}

func loadTerminalFonts() (terminalFontData, error) {
	terminalFonts.Do(func() {
		mono, err := sfnt.Parse(gomono.TTF)
		if err != nil {
			terminalFonts.err = errors.New("无法加载终端字体")
			return
		}
		terminalFonts.data.mono = mono
		candidate := strings.TrimSpace(os.Getenv("VELIN_TERMINAL_FONT"))
		paths := []string{candidate}
		paths = append(paths,
			"/usr/share/fonts/truetype/wqy/wqy-zenhei.ttc",
			"/usr/share/fonts/truetype/wqy/wqy-microhei.ttc",
			"/usr/share/fonts/opentype/noto/NotoSansCJK-Regular.ttc",
			"/usr/share/fonts/opentype/noto/NotoSansMonoCJK-Regular.ttc",
			"/usr/share/fonts/truetype/noto/NotoSansMono-Regular.ttf",
		)
		if goruntime.GOOS == "windows" {
			root := os.Getenv("WINDIR")
			if root == "" {
				root = `C:\Windows`
			}
			paths = append(paths, filepath.Join(root, "Fonts", "msyh.ttc"), filepath.Join(root, "Fonts", "simsun.ttc"), filepath.Join(root, "Fonts", "consola.ttf"))
		}
		if goruntime.GOOS == "darwin" {
			paths = append(paths, "/System/Library/Fonts/PingFang.ttc", "/System/Library/Fonts/Menlo.ttc")
		}
		for _, path := range paths {
			if path == "" {
				continue
			}
			raw, err := os.ReadFile(path)
			if err != nil {
				continue
			}
			collection, err := sfnt.ParseCollection(raw)
			if err != nil || collection.NumFonts() == 0 {
				continue
			}
			cjk, err := collection.Font(0)
			if err == nil {
				terminalFonts.data.cjk = cjk
				break
			}
		}
	})
	return terminalFonts.data, terminalFonts.err
}

func imageTerminalGeometry(snapshot sessionbridge.Snapshot) (cols, rows int) {
	cols, rows = snapshot.Cols, snapshot.Rows
	if snapshot.Capture != nil {
		if len(*snapshot.Capture) > 512<<10 {
			return 0, 0
		}
		lines := strings.Split(strings.TrimRight(*snapshot.Capture, "\r\n"), "\n")
		if rows < len(lines) && len(lines) > rows {
			rows = min(terminalImageMaxRows, len(lines))
		}
		longest := 0
		for _, line := range lines {
			longest = max(longest, utf8.RuneCountInString(line))
		}
		if cols < longest {
			if longest > terminalImageMaxCols {
				return 0, 0
			}
			cols = longest
		}
	}
	if cols > terminalImageMaxCols || rows > terminalImageMaxRows {
		return 0, 0
	}
	if cols < 2 {
		cols = 120
	}
	if rows < 2 {
		rows = 30
	}
	return cols, rows
}

func screenANSI(snapshot sessionbridge.Snapshot) []byte {
	if snapshot.Capture != nil && strings.ContainsRune(*snapshot.Capture, 0x1b) {
		return []byte(*snapshot.Capture)
	}
	if len(snapshot.Raw) > 0 {
		return snapshot.Raw
	}
	if snapshot.Capture != nil {
		return []byte(*snapshot.Capture)
	}
	return nil
}

func terminalImagePNG(snapshot sessionbridge.Snapshot) ([]byte, error) {
	cols, rows := imageTerminalGeometry(snapshot)
	if cols > terminalImageMaxCols || rows > terminalImageMaxRows {
		return nil, fmt.Errorf("终端尺寸 %d×%d 过大，暂时无法生成图片", cols, rows)
	}
	if cols == 0 || rows == 0 {
		return nil, errors.New("终端画面过大，暂时无法生成图片")
	}
	raw := screenANSI(snapshot)
	if len(raw) == 0 {
		return nil, errors.New("当前没有可截图的终端画面")
	}
	fonts, err := loadTerminalFonts()
	if err != nil {
		return nil, err
	}
	mono, err := opentype.NewFace(fonts.mono, &opentype.FaceOptions{Size: 14, DPI: 72, Hinting: font.HintingFull})
	if err != nil {
		return nil, errors.New("无法创建终端字体")
	}
	defer mono.Close()
	var cjk font.Face = mono
	if fonts.cjk != nil {
		cjk, err = opentype.NewFace(fonts.cjk, &opentype.FaceOptions{Size: 14, DPI: 72, Hinting: font.HintingFull})
		if err != nil {
			cjk = mono
		} else {
			defer cjk.Close()
		}
	}

	emulator := vt.NewEmulator(cols, rows)
	emulator.SetScrollbackSize(0)
	emulator.SetDefaultForegroundColor(terminalTheme.fg)
	emulator.SetDefaultBackgroundColor(terminalTheme.bg)
	emulator.SetDefaultCursorColor(terminalTheme.cursor)
	cursorX, cursorY, cursorKnown := 0, 0, false
	emulator.SetCallbacks(vt.Callbacks{
		CursorPosition: func(_, position uv.Position) {
			cursorX, cursorY, cursorKnown = position.X, position.Y, true
		},
	})
	if closer, ok := emulator.InputPipe().(io.Closer); ok {
		_ = closer.Close()
	}
	defer emulator.Close()
	if _, err = emulator.Write(raw); err != nil {
		return nil, errors.New("无法解析终端画面")
	}
	if strings.HasPrefix(snapshot.Source, "tmux") && snapshot.Capture != nil && utf8.ValidString(*snapshot.Capture) {
		cursorText := string(bytes.TrimRight([]byte(*snapshot.Capture), "\r\n"))
		cursorRow := strings.Count(cursorText, "\n")
		cursorCol := utf8.RuneCountInString(cursorText[strings.LastIndex(cursorText, "\n")+1:])
		if cursorRow < rows && cursorCol < cols {
			// A tmux capture contains pane contents, not a synchronized cursor
			// report. Put the composed cursor at the end of captured output.
			cursorX, cursorY, cursorKnown = cursorCol, cursorRow, true
		}
	}

	width := terminalImageMargin*2 + cols*terminalImageCellWidth
	height := terminalImageMargin*2 + rows*terminalImageCellHeight
	img := image.NewRGBA(image.Rect(0, 0, width, height))
	draw.Draw(img, img.Bounds(), &image.Uniform{C: terminalTheme.bg}, image.Point{}, draw.Src)
	for row := 0; row < rows; row++ {
		for col := 0; col < cols; {
			cell := emulator.CellAt(col, row)
			if cell == nil {
				col++
				continue
			}
			span := max(1, cell.Width)
			// tmux emits each terminal cell separately. A wide CJK glyph can be
			// followed by an empty continuation cell; keep it inside one glyph
			// rectangle instead of drawing its right half as a blank box.
			if span == 1 && col+1 < cols {
				if next := emulator.CellAt(col+1, row); next != nil && next.Content == "" && next.Width == 0 {
					span = 2
				}
			}
			rect := image.Rect(terminalImageMargin+col*terminalImageCellWidth, terminalImageMargin+row*terminalImageCellHeight,
				terminalImageMargin+min(cols, col+span)*terminalImageCellWidth, terminalImageMargin+(row+1)*terminalImageCellHeight)
			bg, fg := cellColors(cell.Style)
			draw.Draw(img, rect, &image.Uniform{C: bg}, image.Point{}, draw.Src)
			if cell.Style.Attrs&uv.AttrConceal == 0 && strings.TrimSpace(cell.Content) != "" {
				drawTerminalText(img, rect, cell.Content, fg, mono, cjk)
			}
			if cell.Style.Underline != uv.UnderlineNone {
				draw.Draw(img, image.Rect(rect.Min.X, rect.Max.Y-2, rect.Max.X, rect.Max.Y), &image.Uniform{C: fg}, image.Point{}, draw.Src)
			}
			if cell.Style.Attrs&uv.AttrStrikethrough != 0 {
				y := rect.Min.Y + rect.Dy()/2
				draw.Draw(img, image.Rect(rect.Min.X, y, rect.Max.X, y+1), &image.Uniform{C: fg}, image.Point{}, draw.Src)
			}
			col += span
		}
	}
	if !emulator.CursorHidden() && cursorKnown {
		if cursorX >= 0 && cursorX < cols && cursorY >= 0 && cursorY < rows {
			style, _ := emulator.CursorStyle()
			x := terminalImageMargin + cursorX*terminalImageCellWidth
			y := terminalImageMargin + cursorY*terminalImageCellHeight
			cursor := image.Rect(x, y, x+terminalImageCellWidth, y+terminalImageCellHeight)
			switch style {
			case vt.CursorBar:
				cursor.Max.X = x + 2
			case vt.CursorUnderline:
				cursor.Min.Y = y + terminalImageCellHeight - 2
			}
			draw.Draw(img, cursor, &image.Uniform{C: colorFrom(emulator.CursorColor(), terminalTheme.cursor)}, image.Point{}, draw.Over)
		}
	}
	var output bytes.Buffer
	if err = png.Encode(&output, img); err != nil {
		return nil, errors.New("无法生成终端图片")
	}
	if output.Len() > MaxFileSize {
		return nil, errors.New("终端图片超过 Telegram 限制")
	}
	return output.Bytes(), nil
}

func drawTerminalText(dst draw.Image, rect image.Rectangle, content string, foreground color.Color, mono, cjk font.Face) {
	metrics := mono.Metrics()
	baseline := rect.Min.Y + (rect.Dy()+metrics.Ascent.Ceil()-metrics.Descent.Ceil())/2
	x := fixed.I(rect.Min.X)
	for _, r := range content {
		if unicode.IsControl(r) {
			continue
		}
		face := mono
		if r >= 0x2e80 {
			face = cjk
		}
		advance, ok := face.GlyphAdvance(r)
		if !ok && face != mono {
			face = mono
			advance, ok = face.GlyphAdvance(r)
		}
		if !ok && face != cjk {
			face = cjk
			advance, _ = face.GlyphAdvance(r)
		}
		if advance <= 0 {
			advance = fixed.I(terminalImageCellWidth)
		}
		if x+advance > fixed.I(rect.Max.X) {
			break
		}
		d := font.Drawer{Dst: dst, Src: &image.Uniform{C: foreground}, Face: face, Dot: fixed.Point26_6{X: x, Y: fixed.I(baseline)}}
		d.DrawString(string(r))
		x += advance
	}
}

func cellColors(style uv.Style) (background, foreground color.Color) {
	background = colorFrom(style.Bg, terminalTheme.bg)
	foreground = colorFrom(style.Fg, terminalTheme.fg)
	if style.Attrs&uv.AttrReverse != 0 {
		background, foreground = foreground, background
	}
	if style.Attrs&uv.AttrFaint != 0 {
		foreground = blendColor(foreground, background, 0.5)
	}
	return background, foreground
}

func colorFrom(value color.Color, fallback color.RGBA) color.RGBA {
	if value == nil {
		return fallback
	}
	r, g, b, a := value.RGBA()
	if a == 0 {
		return fallback
	}
	return color.RGBA{R: uint8(r >> 8), G: uint8(g >> 8), B: uint8(b >> 8), A: uint8(a >> 8)}
}

func blendColor(top, bottom color.Color, alpha float64) color.Color {
	t := colorFrom(top, terminalTheme.fg)
	b := colorFrom(bottom, terminalTheme.bg)
	mix := func(a, b uint8) uint8 { return uint8(float64(a)*alpha + float64(b)*(1-alpha)) }
	return color.RGBA{R: mix(t.R, b.R), G: mix(t.G, b.G), B: mix(t.B, b.B), A: 255}
}
