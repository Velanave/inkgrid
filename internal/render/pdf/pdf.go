package pdf

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"image/color"
	"math"
	"sort"
	"strconv"
	"strings"

	"github.com/boombuler/barcode"
	"github.com/boombuler/barcode/code128"
	"github.com/boombuler/barcode/code39"
	"github.com/boombuler/barcode/ean"
	"github.com/boombuler/barcode/qr"
	"github.com/signintech/gopdf"

	"github.com/inkgrid/inkgrid/internal/font"
	"github.com/inkgrid/inkgrid/pkg/layout"
)

type AssetResolver func(assetID string) ([]byte, string, error)

type Options struct {
	Fonts           *font.Registry
	ResolveAsset    AssetResolver
	PrintBackground *bool // overrides page.Background.PrintBackground if non-nil
}

// Render converts a single LayoutDocument into a pure-vector PDF with embedded CJK font subsets.
func Render(doc *layout.LayoutDocument, opts Options) ([]byte, error) {
	return RenderBatch([]*layout.LayoutDocument{doc}, opts)
}

// RenderBatch merges multiple LayoutDocuments into a single vector PDF sharing one embedded font subset.
func RenderBatch(docs []*layout.LayoutDocument, opts Options) ([]byte, error) {
	if len(docs) == 0 {
		return nil, fmt.Errorf("inkgrid.render.empty_document: 无可渲染文档")
	}
	if opts.Fonts == nil {
		opts.Fonts = font.Default()
	}

	// Pick initial page size from first page
	initW, initH := 210.0, 297.0
	for _, d := range docs {
		if d != nil && len(d.Pages) > 0 {
			initW = d.Pages[0].WidthMm
			initH = d.Pages[0].HeightMm
			break
		}
	}

	pdf := &gopdf.GoPdf{}
	pdf.Start(gopdf.Config{
		PageSize: gopdf.Rect{W: layout.MMToPt(initW), H: layout.MMToPt(initH)},
		Unit:     gopdf.UnitPT,
	})

	// Register all fonts referenced across documents
	loadedFonts := map[string]bool{}
	registerFont := func(family string) string {
		if family == "" {
			family = font.DefaultFontFamily
		}
		if loadedFonts[family] {
			return family
		}
		fe := opts.Fonts.Get(family)
		if fe == nil || len(fe.Data) == 0 {
			return ""
		}
		// Load under requested family alias so SetFont works cleanly
		if err := pdf.AddTTFFontData(family, fe.Data); err == nil {
			loadedFonts[family] = true
			return family
		}
		return ""
	}

	registerFont(font.DefaultFontFamily)
	for _, d := range docs {
		if d == nil {
			continue
		}
		for _, f := range d.FontsUsed {
			registerFont(f)
		}
	}

	for _, doc := range docs {
		if doc == nil {
			continue
		}
		for _, page := range doc.Pages {
			pdf.AddPageWithOption(gopdf.PageOption{
				PageSize: &gopdf.Rect{W: layout.MMToPt(page.WidthMm), H: layout.MMToPt(page.HeightMm)},
			})

			// 1. Optional pre-printed form background (only when PrintBackground is true)
			if page.Background != nil {
				shouldPrint := page.Background.PrintBackground
				if opts.PrintBackground != nil {
					shouldPrint = *opts.PrintBackground
				}
				if shouldPrint {
					drawImageBytes(pdf, page.Background.AssetID, page.Background.DataURI,
						page.Background.XMm, page.Background.YMm, page.Background.WidthMm, page.Background.HeightMm,
						page.Background.Opacity, opts.ResolveAsset)
				}
			}

			// 2. Sort ops stably by ZIndex
			ops := append([]layout.DrawOp(nil), page.Ops...)
			sort.SliceStable(ops, func(i, j int) bool { return ops[i].ZIndex < ops[j].ZIndex })

			for _, op := range ops {
				switch op.Kind {
				case layout.OpRect:
					drawRect(pdf, op)
				case layout.OpLine:
					drawLine(pdf, op)
				case layout.OpText:
					fam := registerFont(op.FontFamily)
					if fam == "" {
						fam = registerFont(font.DefaultFontFamily)
					}
					if fam != "" {
						drawText(pdf, op, fam)
					}
				case layout.OpBarcode:
					fam := registerFont(font.DefaultFontFamily)
					drawBarcode(pdf, op, fam)
				case layout.OpQRCode:
					drawQRCode(pdf, op)
				case layout.OpImage:
					drawImageBytes(pdf, op.AssetID, op.DataURI, op.X, op.Y, op.W, op.H, op.Opacity, opts.ResolveAsset)
				}
			}

			// 3. Optional Watermark
			if page.Watermark != nil && page.Watermark.Text != "" {
				fam := registerFont(page.Watermark.FontFamily)
				if fam != "" {
					drawWatermark(pdf, page, fam)
				}
			}
		}
	}

	var buf bytes.Buffer
	if _, err := pdf.WriteTo(&buf); err != nil {
		return nil, fmt.Errorf("inkgrid.render.pdf_write_failed: %w", err)
	}
	return buf.Bytes(), nil
}

func drawRect(pdf *gopdf.GoPdf, op layout.DrawOp) {
	x, y, w, h := layout.MMToPt(op.X), layout.MMToPt(op.Y), layout.MMToPt(op.W), layout.MMToPt(op.H)
	hasFill := op.FillColor != ""
	hasStroke := op.StrokeColor != "" && op.StrokeWidth > 0

	if hasFill {
		r, g, b := parseHexColor(op.FillColor)
		pdf.SetFillColor(r, g, b)
	}
	if hasStroke {
		r, g, b := parseHexColor(op.StrokeColor)
		pdf.SetStrokeColor(r, g, b)
		pdf.SetLineWidth(layout.MMToPt(op.StrokeWidth))
		if op.LineStyle == "dashed" {
			pdf.SetLineType("dashed")
		} else {
			pdf.SetLineType("solid")
		}
	}

	style := ""
	if hasFill && hasStroke {
		style = "DF"
	} else if hasFill {
		style = "F"
	} else if hasStroke {
		style = "D"
	} else {
		return
	}

	if op.Radius > 0 {
		_ = pdf.Rectangle(x, y, x+w, y+h, style, layout.MMToPt(op.Radius), 8)
	} else {
		pdf.RectFromUpperLeftWithStyle(x, y, w, h, style)
	}
	pdf.SetLineType("solid")
}

func drawLine(pdf *gopdf.GoPdf, op layout.DrawOp) {
	if op.StrokeWidth <= 0 {
		return
	}
	r, g, b := parseHexColor(op.StrokeColor)
	pdf.SetStrokeColor(r, g, b)
	pdf.SetLineWidth(layout.MMToPt(op.StrokeWidth))
	if op.LineStyle == "dashed" {
		pdf.SetLineType("dashed")
	} else {
		pdf.SetLineType("solid")
	}
	pdf.Line(layout.MMToPt(op.X), layout.MMToPt(op.Y), layout.MMToPt(op.X2), layout.MMToPt(op.Y2))
	pdf.SetLineType("solid")
}

func drawText(pdf *gopdf.GoPdf, op layout.DrawOp, family string) {
	if len(op.Lines) == 0 {
		return
	}
	fs := op.FontSizePt
	if fs <= 0 {
		fs = 9.5
	}
	_ = pdf.SetFont(family, "", fs)
	r, g, b := parseHexColor(op.Color)
	pdf.SetTextColor(r, g, b)

	// Simulate bold cleanly with slight stroke when using single-weight TTF subset
	if op.Bold {
		pdf.SetStrokeColor(r, g, b)
		pdf.SetLineWidth(fs * 0.025)
	}

	if op.Rotation != 0 {
		pdf.Rotate(op.Rotation, layout.MMToPt(op.X), layout.MMToPt(op.Y))
		defer pdf.RotateReset()
	}

	for _, ln := range op.Lines {
		if ln.Text == "" {
			continue
		}
		lx := layout.MMToPt(op.X + ln.OffsetX)
		ly := layout.MMToPt(op.Y + ln.OffsetY)
		pdf.SetXY(lx, ly)
		_ = pdf.Cell(nil, ln.Text)
		if op.Bold {
			// Crisp micro-offset faux-bold for CJK TTF without separate bold file
			pdf.SetXY(lx+0.22, ly)
			_ = pdf.Cell(nil, ln.Text)
		}
		if op.Underline {
			uy := ly + fs*1.08
			pdf.SetStrokeColor(r, g, b)
			pdf.SetLineWidth(0.5)
			pdf.Line(lx, uy, lx+layout.MMToPt(ln.WidthMm), uy)
		}
		if op.Strikethrough {
			sy := ly + fs*0.52
			pdf.SetStrokeColor(r, g, b)
			pdf.SetLineWidth(0.5)
			pdf.Line(lx, sy, lx+layout.MMToPt(ln.WidthMm), sy)
		}
	}
}

// drawBarcode renders crisp pure-vector 1D barcode rectangles (zero blurry raster scaling!).
func drawBarcode(pdf *gopdf.GoPdf, op layout.DrawOp, family string) {
	if strings.TrimSpace(op.Content) == "" {
		return
	}
	var bc barcode.Barcode
	var err error
	switch strings.ToLower(op.Format) {
	case "ean13":
		bc, err = ean.Encode(op.Content)
	case "code39":
		bc, err = code39.Encode(op.Content, false, true)
	default:
		bc, err = code128.Encode(op.Content)
	}
	if err != nil || bc == nil {
		// Fallback to Code128
		bc, err = code128.Encode(op.Content)
		if err != nil || bc == nil {
			return
		}
	}

	bounds := bc.Bounds()
	cols := bounds.Dx()
	if cols <= 0 {
		return
	}

	textH := 0.0
	if op.ShowText {
		textH = 3.2
	}
	barH := math.Max(2.0, op.H-textH)
	modW := op.W / float64(cols)

	if op.Rotation != 0 {
		pdf.Rotate(op.Rotation, layout.MMToPt(op.X+op.W/2), layout.MMToPt(op.Y+op.H/2))
		defer pdf.RotateReset()
	}

	pdf.SetFillColor(0, 0, 0)
	// Merge adjacent black bars into single vector rectangles for tiny PDF size & ultra-crisp edges
	yMid := bounds.Min.Y + bounds.Dy()/2
	for x := 0; x < cols; {
		if isDark(bc.At(bounds.Min.X+x, yMid)) {
			run := 1
			for x+run < cols && isDark(bc.At(bounds.Min.X+x+run, yMid)) {
				run++
			}
			rx := layout.MMToPt(op.X + float64(x)*modW)
			ry := layout.MMToPt(op.Y)
			rw := layout.MMToPt(float64(run) * modW)
			rh := layout.MMToPt(barH)
			pdf.RectFromUpperLeftWithStyle(rx, ry, rw, rh, "F")
			x += run
		} else {
			x++
		}
	}

	if op.ShowText && family != "" {
		_ = pdf.SetFont(family, "", 7.5)
		pdf.SetTextColor(15, 23, 42)
		tw, _ := pdf.MeasureTextWidth(op.Content)
		tx := layout.MMToPt(op.X) + (layout.MMToPt(op.W)-tw)/2
		if tx < layout.MMToPt(op.X) {
			tx = layout.MMToPt(op.X)
		}
		pdf.SetXY(tx, layout.MMToPt(op.Y+barH+0.4))
		_ = pdf.Cell(nil, op.Content)
	}
}

// drawQRCode renders crisp pure-vector QR code modules.
func drawQRCode(pdf *gopdf.GoPdf, op layout.DrawOp) {
	if strings.TrimSpace(op.Content) == "" {
		return
	}
	ec := qr.M
	switch strings.ToUpper(op.ECLevel) {
	case "L":
		ec = qr.L
	case "Q":
		ec = qr.Q
	case "H":
		ec = qr.H
	}
	bc, err := qr.Encode(op.Content, ec, qr.Auto)
	if err != nil || bc == nil {
		return
	}
	bounds := bc.Bounds()
	n := bounds.Dx()
	if n <= 0 {
		return
	}
	side := math.Min(op.W, op.H)
	cellMm := side / float64(n)
	startX := op.X + (op.W-side)/2
	startY := op.Y + (op.H-side)/2

	pdf.SetFillColor(0, 0, 0)
	for row := 0; row < n; row++ {
		for col := 0; col < n; {
			if isDark(bc.At(bounds.Min.X+col, bounds.Min.Y+row)) {
				run := 1
				for col+run < n && isDark(bc.At(bounds.Min.X+col+run, bounds.Min.Y+row)) {
					run++
				}
				pdf.RectFromUpperLeftWithStyle(
					layout.MMToPt(startX+float64(col)*cellMm),
					layout.MMToPt(startY+float64(row)*cellMm),
					layout.MMToPt(float64(run)*cellMm)+0.05,
					layout.MMToPt(cellMm)+0.05,
					"F",
				)
				col += run
			} else {
				col++
			}
		}
	}
}

func drawImageBytes(pdf *gopdf.GoPdf, assetID, dataURI string, x, y, w, h, opacity float64, resolve AssetResolver) {
	var raw []byte
	if dataURI != "" {
		if idx := strings.Index(dataURI, ","); idx >= 0 {
			decoded, err := base64.StdEncoding.DecodeString(dataURI[idx+1:])
			if err == nil {
				raw = decoded
			}
		}
	}
	if len(raw) == 0 && assetID != "" && resolve != nil {
		if b, _, err := resolve(assetID); err == nil {
			raw = b
		}
	}
	if len(raw) == 0 {
		return
	}
	holder, err := gopdf.ImageHolderByBytes(raw)
	if err != nil {
		return
	}
	if opacity > 0 && opacity < 1.0 {
		_ = pdf.SetTransparency(gopdf.Transparency{Alpha: opacity, BlendModeType: gopdf.ColorBurn})
		defer pdf.ClearTransparency()
	}
	_ = pdf.ImageByHolder(holder, layout.MMToPt(x), layout.MMToPt(y), &gopdf.Rect{
		W: layout.MMToPt(w),
		H: layout.MMToPt(h),
	})
}

func drawWatermark(pdf *gopdf.GoPdf, page layout.LayoutPage, family string) {
	wm := page.Watermark
	_ = pdf.SetFont(family, "", wm.FontSizePt)
	r, g, b := parseHexColor(wm.Color)
	pdf.SetTextColor(r, g, b)
	if wm.Opacity > 0 && wm.Opacity < 1.0 {
		_ = pdf.SetTransparency(gopdf.Transparency{Alpha: wm.Opacity, BlendModeType: ""})
		defer pdf.ClearTransparency()
	}
	cx := layout.MMToPt(page.WidthMm / 2)
	cy := layout.MMToPt(page.HeightMm / 2)
	pdf.Rotate(wm.Angle, cx, cy)
	tw, _ := pdf.MeasureTextWidth(wm.Text)
	pdf.SetXY(cx-tw/2, cy-wm.FontSizePt/2)
	_ = pdf.Cell(nil, wm.Text)
	pdf.RotateReset()
}

func isDark(c color.Color) bool {
	r, g, b, a := c.RGBA()
	if a < 0x8000 {
		return false
	}
	return (r+g+b)/3 < 0x8000
}

func parseHexColor(hex string) (uint8, uint8, uint8) {
	s := strings.TrimPrefix(strings.TrimSpace(hex), "#")
	if len(s) == 3 {
		s = string([]byte{s[0], s[0], s[1], s[1], s[2], s[2]})
	}
	if len(s) != 6 {
		return 15, 23, 42
	}
	v, err := strconv.ParseUint(s, 16, 32)
	if err != nil {
		return 15, 23, 42
	}
	return uint8((v >> 16) & 0xFF), uint8((v >> 8) & 0xFF), uint8(v & 0xFF)
}
