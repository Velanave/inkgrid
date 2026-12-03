package font

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"unicode"

	"golang.org/x/image/font/sfnt"
	"golang.org/x/image/math/fixed"

	"github.com/inkgrid/inkgrid/pkg/layout"
)

const DefaultFontFamily = "NotoSansSC"

type FontEntry struct {
	Family   string
	Path     string
	Data     []byte
	sfntFont *sfnt.Font
	units    fixed.Int26_6
	mu       sync.RWMutex
	advCache map[rune]float64 // normalized advance width in em units
}

type Registry struct {
	mu    sync.RWMutex
	fonts map[string]*FontEntry
	order []string
}

var (
	defaultRegOnce sync.Once
	defaultReg     *Registry
)

// Default returns the process-wide font registry with auto-discovered CJK TTF fonts.
func Default() *Registry {
	defaultRegOnce.Do(func() {
		r := NewRegistry()
		r.AutoDiscover("")
		defaultReg = r
	})
	return defaultReg
}

func NewRegistry() *Registry {
	return &Registry{fonts: make(map[string]*FontEntry)}
}

// RegisterBytes registers a TrueType/OpenType font from memory.
func (r *Registry) RegisterBytes(family string, data []byte, path string) error {
	f, err := sfnt.Parse(data)
	if err != nil {
		return fmt.Errorf("parse font %s: %w", family, err)
	}
	entry := &FontEntry{
		Family:   family,
		Path:     path,
		Data:     data,
		sfntFont: f,
		units:    fixed.Int26_6(f.UnitsPerEm()),
		advCache: make(map[rune]float64, 512),
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, exists := r.fonts[family]; !exists {
		r.order = append(r.order, family)
	}
	r.fonts[family] = entry
	return nil
}

// RegisterFile loads a TTF file from disk.
func (r *Registry) RegisterFile(family, path string) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	return r.RegisterBytes(family, data, path)
}

// AutoDiscover locates static TrueType CJK fonts compatible with gopdf UTF-8 subsetting.
func (r *Registry) AutoDiscover(extraDir string) {
	candidates := []struct {
		family string
		paths  []string
	}{
		{
			family: DefaultFontFamily,
			paths: []string{
				filepath.Join(extraDir, "NotoSansSC-Regular.ttf"),
				"assets/fonts/NotoSansSC-Regular.ttf",
				`C:\Windows\Fonts\Deng.ttf`,
				`C:\Windows\Fonts\simhei.ttf`,
				"/usr/share/fonts/opentype/noto/NotoSansCJK-Regular.ttc",
				"/usr/share/fonts/truetype/noto/NotoSansSC-Regular.ttf",
				"/usr/share/fonts/truetype/wqy/wqy-zenhei.ttc",
				"/System/Library/Fonts/STHeiti Light.ttc",
			},
		},
		{
			family: "SimHei",
			paths: []string{
				filepath.Join(extraDir, "simhei.ttf"),
				`C:\Windows\Fonts\simhei.ttf`,
			},
		},
		{
			family: "FangSong",
			paths: []string{
				filepath.Join(extraDir, "simfang.ttf"),
				`C:\Windows\Fonts\simfang.ttf`,
			},
		},
		{
			family: "KaiTi",
			paths: []string{
				filepath.Join(extraDir, "simkai.ttf"),
				`C:\Windows\Fonts\simkai.ttf`,
			},
		},
	}

	for _, c := range candidates {
		for _, p := range c.paths {
			if p == "" || strings.HasPrefix(p, string(filepath.Separator)+"NotoSans") && extraDir == "" {
				continue
			}
			// gopdf requires standard .ttf (not .ttc collections)
			if strings.HasSuffix(strings.ToLower(p), ".ttc") {
				continue
			}
			if _, err := os.Stat(p); err == nil {
				if err := r.RegisterFile(c.family, p); err == nil {
					break
				}
			}
		}
	}
}

func (r *Registry) Get(family string) *FontEntry {
	r.mu.RLock()
	defer r.mu.RUnlock()
	if f, ok := r.fonts[family]; ok {
		return f
	}
	if f, ok := r.fonts[DefaultFontFamily]; ok {
		return f
	}
	if len(r.order) > 0 {
		return r.fonts[r.order[0]]
	}
	return nil
}

func (r *Registry) List() []string {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return append([]string(nil), r.order...)
}

// MeasureRuneMm measures a single rune advance width in physical millimeters at fontSizePt.
func (f *FontEntry) MeasureRuneMm(r rune, fontSizePt float64) float64 {
	if f == nil {
		// Deterministic fallback when no TTF is registered
		em := 0.55
		if isWideRune(r) {
			em = 1.0
		}
		return em * layout.PtToMM(fontSizePt)
	}
	f.mu.RLock()
	em, ok := f.advCache[r]
	f.mu.RUnlock()
	if !ok {
		var buf sfnt.Buffer
		gi, err := f.sfntFont.GlyphIndex(&buf, r)
		if err != nil || gi == 0 {
			em = 0.55
			if isWideRune(r) {
				em = 1.0
			}
		} else {
			adv, err := f.sfntFont.GlyphAdvance(&buf, gi, f.units, 0)
			if err != nil {
				em = 1.0
			} else {
				em = float64(adv) / float64(f.units)
			}
		}
		f.mu.Lock()
		f.advCache[r] = em
		f.mu.Unlock()
	}
	return em * layout.PtToMM(fontSizePt)
}

func (f *FontEntry) MeasureStringMm(s string, fontSizePt float64) float64 {
	total := 0.0
	for _, r := range s {
		total += f.MeasureRuneMm(r, fontSizePt)
	}
	return total
}

func isWideRune(r rune) bool {
	return r > 0x2E7F
}

// Chinese punctuation prohibition rules (避头尾)
func isNoLineStart(r rune) bool {
	switch r {
	case '，', '。', '！', '？', '；', '：', '、', '）', '》', '】', '”', '’', ',', '.', '!', '?', ';', ':', ')', ']', '%':
		return true
	}
	return false
}

func isNoLineEnd(r rune) bool {
	switch r {
	case '（', '《', '【', '“', '‘', '(', '[':
		return true
	}
	return false
}

// WrapText performs authoritative CJK-aware line wrapping and alignment in mm coordinates.
// Returns wrapped TextLines, effective fontSizePt (may shrink if shrinkToFit), and total text block heightMm.
func WrapText(
	reg *Registry,
	family string,
	text string,
	fontSizePt float64,
	lineHeight float64,
	boxWidthMm float64,
	boxHeightMm float64,
	wrap bool,
	shrinkToFit bool,
	align string,
	valign string,
) ([]layout.TextLine, float64, float64) {
	if text == "" {
		return nil, fontSizePt, 0
	}
	if lineHeight <= 0 {
		lineHeight = 1.35
	}
	if boxWidthMm < 1 {
		boxWidthMm = 1
	}
	fe := reg.Get(family)
	effSize := fontSizePt

	if shrinkToFit && boxWidthMm > 0 {
		// Binary search largest fontSizePt in [5.0, fontSizePt] that fits boxWidthMm (single line or boxHeightMm)
		maxW := 0.0
		for _, para := range strings.Split(text, "\n") {
			w := fe.MeasureStringMm(para, effSize)
			if w > maxW {
				maxW = w
			}
		}
		if maxW > boxWidthMm && (!wrap || (boxHeightMm > 0 && layout.PtToMM(effSize)*lineHeight*2 > boxHeightMm)) {
			lo, hi := 5.0, fontSizePt
			for iter := 0; iter < 10; iter++ {
				mid := (lo + hi) / 2
				mw := 0.0
				for _, para := range strings.Split(text, "\n") {
					w := fe.MeasureStringMm(para, mid)
					if w > mw {
						mw = w
					}
				}
				if mw <= boxWidthMm {
					lo = mid
				} else {
					hi = mid
				}
			}
			effSize = float64(int(lo*2)) / 2.0 // quantize to 0.5pt
			if effSize < 5.0 {
				effSize = 5.0
			}
		}
	}

	var rawLines []string
	var lineWidths []float64
	paragraphs := strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n")

	for _, para := range paragraphs {
		if para == "" {
			rawLines = append(rawLines, "")
			lineWidths = append(lineWidths, 0)
			continue
		}
		if !wrap {
			rawLines = append(rawLines, para)
			lineWidths = append(lineWidths, fe.MeasureStringMm(para, effSize))
			continue
		}
		runes := []rune(para)
		start := 0
		for start < len(runes) {
			curW := 0.0
			end := start
			lastSpace := -1
			for end < len(runes) {
				rw := fe.MeasureRuneMm(runes[end], effSize)
				if end > start && curW+rw > boxWidthMm {
					break
				}
				curW += rw
				if unicode.IsSpace(runes[end]) {
					lastSpace = end
				}
				end++
			}
			if end == start {
				end = start + 1
				curW = fe.MeasureRuneMm(runes[start], effSize)
			} else if end < len(runes) {
				// Avoid breaking inside an ASCII word if we saw a space recently
				if !isWideRune(runes[end]) && !isWideRune(runes[end-1]) && lastSpace > start {
					end = lastSpace + 1
					curW = fe.MeasureStringMm(string(runes[start:end]), effSize)
				} else {
					// Apply Chinese punctuation prohibition (避头尾)
					if isNoLineStart(runes[end]) && end-start > 1 {
						end--
						curW = fe.MeasureStringMm(string(runes[start:end]), effSize)
					} else if isNoLineEnd(runes[end-1]) && end-start > 1 {
						end--
						curW = fe.MeasureStringMm(string(runes[start:end]), effSize)
					}
				}
			}
			lineStr := strings.TrimRight(string(runes[start:end]), " ")
			rawLines = append(rawLines, lineStr)
			lineWidths = append(lineWidths, fe.MeasureStringMm(lineStr, effSize))
			start = end
		}
	}

	lineStepMm := layout.PtToMM(effSize) * lineHeight
	totalH := float64(len(rawLines)) * lineStepMm

	// Vertical offset inside boxHeightMm
	startY := 0.0
	if boxHeightMm > 0 {
		switch valign {
		case "bottom":
			startY = boxHeightMm - totalH
		case "middle", "":
			startY = (boxHeightMm - totalH) / 2.0
		default: // top
			startY = 0
		}
		if startY < 0 {
			startY = 0
		}
	}

	lines := make([]layout.TextLine, len(rawLines))
	for i, s := range rawLines {
		w := lineWidths[i]
		ox := 0.0
		switch align {
		case "center":
			ox = (boxWidthMm - w) / 2.0
		case "right":
			ox = boxWidthMm - w
		default:
			ox = 0
		}
		if ox < 0 {
			ox = 0
		}
		lines[i] = layout.TextLine{
			Text:    s,
			OffsetX: layout.Quantize(ox),
			OffsetY: layout.Quantize(startY + float64(i)*lineStepMm),
			WidthMm: layout.Quantize(w),
		}
	}
	return lines, effSize, layout.Quantize(totalH)
}
