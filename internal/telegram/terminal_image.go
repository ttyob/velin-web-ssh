package telegram

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	goruntime "runtime"
	"sort"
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
	mono, symbol, cjk *sfnt.Font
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
		terminalFonts.data.symbol = findTerminalSymbolFont()
		terminalFonts.data.cjk = findTerminalCJKFont()
	})
	return terminalFonts.data, terminalFonts.err
}

// findTerminalCJKFont locates a font that can actually draw Chinese text.
// Containers ship the CJK font in different places (Alpine uses
// /usr/share/fonts/wqy-zenhei while Debian uses /usr/share/fonts/truetype/wqy),
// so every candidate is checked for real glyph coverage instead of trusting a
// fixed path list.
func findTerminalCJKFont() *sfnt.Font {
	var buffer sfnt.Buffer
	for _, path := range terminalFontSearchPaths() {
		raw, err := os.ReadFile(path)
		if err != nil || len(raw) == 0 {
			continue
		}
		for _, candidate := range terminalFontFaces(raw) {
			if candidate == nil || !terminalFontCoversCJK(&buffer, candidate) {
				continue
			}
			return candidate
		}
	}
	return nil
}

func terminalFontCoversCJK(buffer *sfnt.Buffer, face *sfnt.Font) bool {
	for _, r := range "中文终端" {
		index, err := face.GlyphIndex(buffer, r)
		if err != nil || index == 0 {
			return false
		}
	}
	return true
}

// terminalSymbolSample covers the box drawing, arrow, block and dingbat
// characters the Codex and Claude TUIs draw their panels with. The bundled Go
// Mono face has almost none of them, so those cells rendered as solid boxes.
const terminalSymbolSample = "─│┌┐└┘├┤┬┴┼━┃╭╮╰╯▁▂▃▄▅▆▇█▉▊▋▌▍▎▏░▒▓←→↑↓↔↕✓✔✗✘●○◎◆◇■□▸▾▲▼…"

// findTerminalSymbolFont picks the installed font that covers the most of
// terminalSymbolSample, preferring monospaced files so symbol cells keep the
// same rhythm as text cells. Reading every font in a large system font
// directory is wasteful, so the scan stops once a face covers the whole
// sample.
func findTerminalSymbolFont() *sfnt.Font {
	sample := []rune(terminalSymbolSample)
	var buffer sfnt.Buffer
	var best *sfnt.Font
	bestScore, reads := 0, 0
	for _, path := range terminalFontSearchPaths() {
		if reads >= 96 {
			break
		}
		raw, err := os.ReadFile(path)
		if err != nil || len(raw) == 0 {
			continue
		}
		reads++
		monoBonus := 0
		if strings.Contains(strings.ToLower(filepath.Base(path)), "mono") {
			monoBonus = 2
		}
		for _, candidate := range terminalFontFaces(raw) {
			if candidate == nil {
				continue
			}
			score := monoBonus
			for _, r := range sample {
				if index, err := candidate.GlyphIndex(&buffer, r); err == nil && index != 0 {
					score++
				}
			}
			if score > bestScore {
				best, bestScore = candidate, score
				if bestScore >= len(sample)+monoBonus {
					return best
				}
			}
		}
	}
	if best == nil || bestScore < len(sample)/3 {
		return nil
	}
	return best
}

func parseTerminalFontFile(raw []byte) []*sfnt.Font {
	if collection, err := sfnt.ParseCollection(raw); err == nil && collection.NumFonts() > 0 {
		faces := make([]*sfnt.Font, 0, min(collection.NumFonts(), 16))
		for index := 0; index < min(collection.NumFonts(), 16); index++ {
			face, err := collection.Font(index)
			if err == nil {
				faces = append(faces, face)
			}
		}
		return faces
	}
	face, err := sfnt.Parse(raw)
	if err != nil {
		return nil
	}
	return []*sfnt.Font{face}
}

// rebuildTerminalFont copies one font out of raw into a standalone file whose
// table data starts on a four byte boundary. Several CJK packages ship tables
// that are not aligned (WenQuanYi Zen Hei on Alpine is one), and
// golang.org/x/image/font/sfnt rejects those with "invalid table offset", which
// used to leave the screenshot renderer without any CJK face.
func rebuildTerminalFont(raw []byte, tableDirectory uint32) ([]byte, bool) {
	if uint64(tableDirectory)+12 > uint64(len(raw)) {
		return nil, false
	}
	version := binary.BigEndian.Uint32(raw[tableDirectory:])
	numTables := int(binary.BigEndian.Uint16(raw[tableDirectory+4:]))
	if numTables < 1 || numTables > 512 {
		return nil, false
	}
	records := uint64(tableDirectory) + 12
	if records+16*uint64(numTables) > uint64(len(raw)) {
		return nil, false
	}
	type table struct {
		tag, checksum, offset, length uint32
	}
	tables := make([]table, 0, numTables)
	previousTag := uint32(0)
	for index := 0; index < numTables; index++ {
		record := raw[records+16*uint64(index):]
		tag := binary.BigEndian.Uint32(record)
		if index > 0 && tag <= previousTag {
			return nil, false
		}
		previousTag = tag
		offset, length := binary.BigEndian.Uint32(record[8:]), binary.BigEndian.Uint32(record[12:])
		if uint64(offset)+uint64(length) > uint64(len(raw)) {
			return nil, false
		}
		tables = append(tables, table{tag: tag, checksum: binary.BigEndian.Uint32(record[4:]), offset: offset, length: length})
	}
	align := func(value int) int { return (value + 3) &^ 3 }
	headerLength := 12 + 16*numTables
	total := headerLength
	for _, item := range tables {
		total += align(int(item.length))
	}
	out := make([]byte, total)
	binary.BigEndian.PutUint32(out, version)
	binary.BigEndian.PutUint16(out[4:], uint16(numTables))
	entrySelector := 0
	for 1<<(entrySelector+1) <= numTables {
		entrySelector++
	}
	searchRange := 16 << entrySelector
	binary.BigEndian.PutUint16(out[6:], uint16(searchRange))
	binary.BigEndian.PutUint16(out[8:], uint16(entrySelector))
	binary.BigEndian.PutUint16(out[10:], uint16(16*numTables-searchRange))
	cursor := headerLength
	for index, item := range tables {
		record := out[12+16*index:]
		binary.BigEndian.PutUint32(record, item.tag)
		binary.BigEndian.PutUint32(record[4:], item.checksum)
		binary.BigEndian.PutUint32(record[8:], uint32(cursor))
		binary.BigEndian.PutUint32(record[12:], item.length)
		copy(out[cursor:cursor+int(item.length)], raw[item.offset:item.offset+item.length])
		cursor += align(int(item.length))
	}
	return out, true
}

// terminalFontFaces returns every font that can be parsed out of raw, including
// members of a collection that had to be rebuilt first.
func terminalFontFaces(raw []byte) []*sfnt.Font {
	if faces := parseTerminalFontFile(raw); len(faces) > 0 {
		return faces
	}
	if len(raw) < 12 || binary.BigEndian.Uint32(raw) != 0x74746366 { // "ttcf"
		if blob, ok := rebuildTerminalFont(raw, 0); ok {
			if face, err := sfnt.Parse(blob); err == nil {
				return []*sfnt.Font{face}
			}
		}
		return nil
	}
	numFonts := min(int(binary.BigEndian.Uint32(raw[8:])), 16)
	faces := make([]*sfnt.Font, 0, numFonts)
	for index := 0; index < numFonts; index++ {
		offsetPos := 12 + 4*index
		if offsetPos+4 > len(raw) {
			break
		}
		blob, ok := rebuildTerminalFont(raw, binary.BigEndian.Uint32(raw[offsetPos:]))
		if !ok {
			continue
		}
		if face, err := sfnt.Parse(blob); err == nil {
			faces = append(faces, face)
		}
	}
	return faces
}

var terminalFontSearch struct {
	sync.Once
	paths []string
}

// terminalFontSearchPaths resolves the candidate list once: the CJK and the
// symbol lookup both walk it, and scanning /usr/share/fonts twice per
// screenshot is pointless work.
func terminalFontSearchPaths() []string {
	terminalFontSearch.Do(func() {
		terminalFontSearch.paths = terminalFontCandidates()
	})
	return terminalFontSearch.paths
}

func terminalFontCandidates() []string {
	paths := []string{strings.TrimSpace(os.Getenv("VELIN_TERMINAL_FONT"))}
	switch goruntime.GOOS {
	case "windows":
		root := os.Getenv("WINDIR")
		if root == "" {
			root = `C:\Windows`
		}
		fonts := filepath.Join(root, "Fonts")
		paths = append(paths,
			filepath.Join(fonts, "msyh.ttc"),
			filepath.Join(fonts, "msyh.ttf"),
			filepath.Join(fonts, "simsun.ttc"),
			filepath.Join(fonts, "simhei.ttf"),
			filepath.Join(fonts, "Deng.ttf"),
		)
	case "darwin":
		paths = append(paths,
			"/System/Library/Fonts/PingFang.ttc",
			"/System/Library/Fonts/Hiragino Sans GB.ttc",
			"/System/Library/Fonts/STHeiti Light.ttc",
		)
	default:
		paths = append(paths,
			// Alpine
			"/usr/share/fonts/wqy-zenhei/wqy-zenhei.ttc",
			"/usr/share/fonts/wqy-microhei/wqy-microhei.ttc",
			"/usr/share/fonts/noto-cjk/NotoSansCJK-Regular.ttc",
			"/usr/share/fonts/noto-cjk/NotoSansCJKsc-Regular.otf",
			// Debian / Ubuntu
			"/usr/share/fonts/truetype/wqy/wqy-zenhei.ttc",
			"/usr/share/fonts/truetype/wqy/wqy-microhei.ttc",
			"/usr/share/fonts/opentype/noto/NotoSansCJK-Regular.ttc",
			"/usr/share/fonts/opentype/noto/NotoSansMonoCJK-Regular.ttc",
			"/usr/share/fonts/truetype/arphic/uming.ttc",
		)
	}
	paths = append(paths, scanTerminalFontDirectories()...)
	return compactTerminalFontPaths(paths)
}

func scanTerminalFontDirectories() []string {
	type foundFont struct {
		path  string
		score int
	}
	var found []foundFont
	visited := make(map[string]bool)
	for _, root := range terminalFontRoots() {
		root = filepath.Clean(root)
		if root == "." || root == "" || visited[root] {
			continue
		}
		if info, err := os.Stat(root); err != nil || !info.IsDir() {
			continue
		}
		visited[root] = true
		depth := strings.Count(root, string(filepath.Separator))
		_ = filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
			if err != nil {
				return nil
			}
			if entry.IsDir() {
				if strings.Count(path, string(filepath.Separator))-depth > 3 {
					return fs.SkipDir
				}
				return nil
			}
			if len(found) >= 400 {
				return fs.SkipAll
			}
			switch strings.ToLower(filepath.Ext(path)) {
			case ".ttf", ".ttc", ".otf":
				found = append(found, foundFont{path: path, score: terminalFontPreference(path)})
			}
			return nil
		})
	}
	sort.SliceStable(found, func(i, j int) bool { return found[i].score > found[j].score })
	paths := make([]string, 0, len(found))
	for _, item := range found {
		paths = append(paths, item.path)
	}
	return paths
}

func terminalFontRoots() []string {
	roots := []string{"/usr/share/fonts", "/usr/local/share/fonts"}
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		roots = append(roots, filepath.Join(home, ".fonts"), filepath.Join(home, ".local", "share", "fonts"))
	}
	switch goruntime.GOOS {
	case "windows":
		root := os.Getenv("WINDIR")
		if root == "" {
			root = `C:\Windows`
		}
		roots = append(roots, filepath.Join(root, "Fonts"))
		if local := strings.TrimSpace(os.Getenv("LOCALAPPDATA")); local != "" {
			roots = append(roots, filepath.Join(local, "Microsoft", "Windows", "Fonts"))
		}
	case "darwin":
		roots = append(roots, "/System/Library/Fonts", "/Library/Fonts")
	}
	return roots
}

func terminalFontPreference(path string) int {
	name := strings.ToLower(filepath.Base(path))
	score := 0
	for _, hint := range []string{"zenhei", "microhei", "sourcehan", "source-han", "notosanscjk", "notosansmonocjk", "notoserifcjk", "msyh", "simsun", "simhei", "pingfang", "hiragino", "heiti", "sarasa", "unifont", "deng"} {
		if strings.Contains(name, hint) {
			score = 60
			break
		}
	}
	if strings.Contains(name, "mono") {
		score += 8
	}
	if strings.Contains(name, "regular") {
		score += 4
	}
	for _, hint := range []string{"bold", "italic", "oblique", "light", "thin", "black", "heavy", "semibold", "medium"} {
		if strings.Contains(name, hint) {
			score -= 20
			break
		}
	}
	if strings.HasSuffix(name, ".ttc") {
		score++
	}
	return score
}

func compactTerminalFontPaths(paths []string) []string {
	seen := make(map[string]bool, len(paths))
	out := make([]string, 0, len(paths))
	for _, path := range paths {
		path = strings.TrimSpace(path)
		if path == "" || seen[path] {
			continue
		}
		seen[path] = true
		out = append(out, path)
	}
	return out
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
	var symbol font.Face = mono
	if fonts.symbol != nil {
		symbol, err = opentype.NewFace(fonts.symbol, &opentype.FaceOptions{Size: 14, DPI: 72, Hinting: font.HintingFull})
		if err != nil {
			symbol = mono
		} else {
			defer symbol.Close()
		}
	}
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
				drawTerminalText(img, rect, cell.Content, fg, terminalFaces{mono: mono, symbol: symbol, cjk: cjk})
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

type terminalFaces struct {
	mono, symbol, cjk font.Face
}

var terminalGlyphCoverage struct {
	sync.Mutex
	faces map[string]map[rune]bool
}

// faceCoversRune reports whether face draws r, caching the answer per font role
// because a large screenshot asks the same question for every cell it paints.
func faceCoversRune(kind string, face *sfnt.Font, r rune) bool {
	if face == nil {
		return false
	}
	terminalGlyphCoverage.Lock()
	if covered, ok := terminalGlyphCoverage.faces[kind][r]; ok {
		terminalGlyphCoverage.Unlock()
		return covered
	}
	terminalGlyphCoverage.Unlock()
	var buffer sfnt.Buffer
	index, err := face.GlyphIndex(&buffer, r)
	covered := err == nil && index != 0
	terminalGlyphCoverage.Lock()
	if terminalGlyphCoverage.faces == nil {
		terminalGlyphCoverage.faces = make(map[string]map[rune]bool)
	}
	cache := terminalGlyphCoverage.faces[kind]
	if cache == nil {
		cache = make(map[rune]bool)
		terminalGlyphCoverage.faces[kind] = cache
	}
	if len(cache) < 8192 {
		cache[r] = covered
	}
	terminalGlyphCoverage.Unlock()
	return covered
}

// faceFor picks the font that owns r: CJK ideographs and full width forms first
// go to the CJK face, everything else prefers the monospace face and falls back
// to a symbol face for box drawing, arrows and status marks the bundled Go Mono
// font does not carry.
func (faces terminalFaces) faceFor(r rune) font.Face {
	cjk := faces.cjk
	if cjk == faces.mono {
		cjk = nil
	}
	symbol := faces.symbol
	if symbol == faces.mono || symbol == cjk {
		symbol = nil
	}
	cjkCovers := cjk != nil && faceCoversRune("cjk", terminalFonts.data.cjk, r)
	if r >= 0x2e80 {
		switch {
		case cjkCovers:
			return cjk
		case symbol != nil && faceCoversRune("symbol", terminalFonts.data.symbol, r):
			return symbol
		}
		return faces.mono
	}
	if faceCoversRune("mono", terminalFonts.data.mono, r) {
		return faces.mono
	}
	if symbol != nil && faceCoversRune("symbol", terminalFonts.data.symbol, r) {
		return symbol
	}
	if cjkCovers {
		return cjk
	}
	return faces.mono
}

func drawTerminalText(dst draw.Image, rect image.Rectangle, content string, foreground color.Color, faces terminalFaces) {
	mono := faces.mono
	metrics := mono.Metrics()
	baseline := rect.Min.Y + (rect.Dy()+metrics.Ascent.Ceil()-metrics.Descent.Ceil())/2
	x := fixed.I(rect.Min.X)
	for _, r := range content {
		if unicode.IsControl(r) {
			continue
		}
		face := faces.faceFor(r)
		advance, ok := face.GlyphAdvance(r)
		if (!ok || advance <= 0) && face != mono {
			face = mono
			advance, ok = face.GlyphAdvance(r)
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
