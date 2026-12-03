package svg

import (
	"fmt"
	"html"
	"math"
	"sort"
	"strings"

	"github.com/boombuler/barcode"
	"github.com/boombuler/barcode/code128"
	"github.com/boombuler/barcode/code39"
	"github.com/boombuler/barcode/ean"
	"github.com/boombuler/barcode/qr"

	"github.com/inkgrid/inkgrid/pkg/layout"
)

// RenderPage renders a single LayoutPage into a crisp standalone vector SVG in physical mm units.
func RenderPage(page *layout.LayoutPage) string {
	var sb strings.Builder
	fmt.Fprintf(&sb, `<svg xmlns="http://www.w3.org/2000/svg" width="%.2fmm" height="%.2fmm" viewBox="0 0 %.2f %.2f">`,
		page.WidthMm, page.HeightMm, page.WidthMm, page.HeightMm)
	fmt.Fprintf(&sb, `<rect x="0" y="0" width="%.2f" height="%.2f" fill="#ffffff"/>`, page.WidthMm, page.HeightMm)

	if page.Background != nil && (page.Background.DataURI != "" || page.Background.AssetID != "") {
		href := page.Background.DataURI
		if href == "" {
			href = "/api/v1/assets/" + page.Background.AssetID
		}
		fmt.Fprintf(&sb, `<image href="%s" x="%.2f" y="%.2f" width="%.2f" height="%.2f" opacity="%.2f" preserveAspectRatio="none"/>`,
			html.EscapeString(href), page.Background.XMm, page.Background.YMm, page.Background.WidthMm, page.Background.HeightMm, page.Background.Opacity)
	}

	ops := append([]layout.DrawOp(nil), page.Ops...)
	sort.SliceStable(ops, func(i, j int) bool { return ops[i].ZIndex < ops[j].ZIndex })

	for _, op := range ops {
		switch op.Kind {
		case layout.OpRect:
			fill := op.FillColor
			if fill == "" {
				fill = "none"
			}
			stroke := op.StrokeColor
			if stroke == "" || op.StrokeWidth <= 0 {
				stroke = "none"
			}
			dash := ""
			if op.LineStyle == "dashed" {
				dash = ` stroke-dasharray="1.5,1"`
			}
			fmt.Fprintf(&sb, `<rect x="%.2f" y="%.2f" width="%.2f" height="%.2f" rx="%.2f" fill="%s" stroke="%s" stroke-width="%.2f"%s/>`,
				op.X, op.Y, op.W, op.H, op.Radius, fill, stroke, op.StrokeWidth, dash)
		case layout.OpLine:
			dash := ""
			if op.LineStyle == "dashed" {
				dash = ` stroke-dasharray="1.5,1"`
			}
			fmt.Fprintf(&sb, `<line x1="%.2f" y1="%.2f" x2="%.2f" y2="%.2f" stroke="%s" stroke-width="%.2f"%s/>`,
				op.X, op.Y, op.X2, op.Y2, op.StrokeColor, op.StrokeWidth, dash)
		case layout.OpText:
			fsMm := layout.PtToMM(op.FontSizePt)
			weight := "normal"
			if op.Bold {
				weight = "700"
			}
			for _, ln := range op.Lines {
				fmt.Fprintf(&sb, `<text x="%.2f" y="%.2f" font-family="%s, sans-serif" font-size="%.2f" font-weight="%s" fill="%s" dominant-baseline="hanging">%s</text>`,
					op.X+ln.OffsetX, op.Y+ln.OffsetY, html.EscapeString(op.FontFamily), fsMm, weight, op.Color, html.EscapeString(ln.Text))
			}
		case layout.OpImage:
			href := op.DataURI
			if href == "" && op.AssetID != "" {
				href = "/api/v1/assets/" + op.AssetID
			}
			if href != "" {
				opVal := op.Opacity
				if opVal <= 0 {
					opVal = 1
				}
				fmt.Fprintf(&sb, `<image href="%s" x="%.2f" y="%.2f" width="%.2f" height="%.2f" opacity="%.2f" preserveAspectRatio="xMidYMid meet"/>`,
					html.EscapeString(href), op.X, op.Y, op.W, op.H, opVal)
			}
		case layout.OpBarcode:
			renderBarcodeSVG(&sb, op)
		case layout.OpQRCode:
			renderQRSVG(&sb, op)
		}
	}
	if page.Watermark != nil && page.Watermark.Text != "" {
		wm := page.Watermark
		cx, cy := page.WidthMm/2, page.HeightMm/2
		fsMm := layout.PtToMM(wm.FontSizePt)
		fmt.Fprintf(&sb, `<text x="%.2f" y="%.2f" font-family="NotoSansSC, sans-serif" font-size="%.2f" font-weight="700" fill="%s" fill-opacity="%.2f" text-anchor="middle" dominant-baseline="middle" transform="rotate(%.1f %.2f %.2f)">%s</text>`,
			cx, cy, fsMm, wm.Color, wm.Opacity, wm.Angle, cx, cy, html.EscapeString(wm.Text))
	}
	sb.WriteString(`</svg>`)
	return sb.String()
}

func renderBarcodeSVG(sb *strings.Builder, op layout.DrawOp) {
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
		return
	}
	b := bc.Bounds()
	cols := b.Dx()
	if cols <= 0 {
		return
	}
	barH := op.H
	if op.ShowText {
		barH = math.Max(2, op.H-3.2)
	}
	modW := op.W / float64(cols)
	yMid := b.Min.Y + b.Dy()/2
	for x := 0; x < cols; {
		r, g, bl, _ := bc.At(b.Min.X+x, yMid).RGBA()
		if (r+g+bl)/3 < 0x8000 {
			run := 1
			for x+run < cols {
				r2, g2, b2, _ := bc.At(b.Min.X+x+run, yMid).RGBA()
				if (r2+g2+b2)/3 >= 0x8000 {
					break
				}
				run++
			}
			fmt.Fprintf(sb, `<rect x="%.2f" y="%.2f" width="%.2f" height="%.2f" fill="#000"/>`,
				op.X+float64(x)*modW, op.Y, float64(run)*modW, barH)
			x += run
		} else {
			x++
		}
	}
}

func renderQRSVG(sb *strings.Builder, op layout.DrawOp) {
	bc, err := qr.Encode(op.Content, qr.M, qr.Auto)
	if err != nil || bc == nil {
		return
	}
	b := bc.Bounds()
	n := b.Dx()
	if n <= 0 {
		return
	}
	side := math.Min(op.W, op.H)
	cell := side / float64(n)
	sx := op.X + (op.W-side)/2
	sy := op.Y + (op.H-side)/2
	for row := 0; row < n; row++ {
		for col := 0; col < n; col++ {
			r, g, bl, _ := bc.At(b.Min.X+col, b.Min.Y+row).RGBA()
			if (r+g+bl)/3 < 0x8000 {
				fmt.Fprintf(sb, `<rect x="%.2f" y="%.2f" width="%.2f" height="%.2f" fill="#000"/>`,
					sx+float64(col)*cell, sy+float64(row)*cell, cell+0.02, cell+0.02)
			}
		}
	}
}
