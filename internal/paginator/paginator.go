package paginator

import (
	"fmt"
	"math"
	"strings"

	"github.com/shopspring/decimal"

	"github.com/inkgrid/inkgrid/internal/expr"
	"github.com/inkgrid/inkgrid/internal/font"
	"github.com/inkgrid/inkgrid/internal/grid"
	"github.com/inkgrid/inkgrid/pkg/layout"
	"github.com/inkgrid/inkgrid/pkg/schema"
)

type Options struct {
	PrintOffset schema.OffsetMm
	Fonts       *font.Registry
}

// PaginateGrid converts an ExpandedSheet into a physically paginated LayoutDocument (D03 §3).
func PaginateGrid(sheet *grid.ExpandedSheet, opts Options) (*layout.LayoutDocument, error) {
	if opts.Fonts == nil {
		opts.Fonts = font.Default()
	}
	tpl := sheet.Template
	ps := tpl.PageSetup
	offX := ps.PrintOffset.X + opts.PrintOffset.X
	offY := ps.PrintOffset.Y + opts.PrintOffset.Y

	// Index cells by starting row
	cellsByRow := make([][]*grid.ExpandedCell, sheet.RowCount)
	for i := range sheet.Cells {
		c := &sheet.Cells[i]
		if c.Row >= 0 && c.Row < sheet.RowCount {
			cellsByRow[c.Row] = append(cellsByRow[c.Row], c)
		}
	}

	// Step 1: Recalculate AutoHeight rows using authoritative TTF metrics
	rowHeights := make([]float64, sheet.RowCount)
	for r := 0; r < sheet.RowCount; r++ {
		h := sheet.Rows[r].HeightMm
		if h <= 0 {
			h = 7.5
		}
		if sheet.Rows[r].AutoHeight {
			for _, c := range cellsByRow[r] {
				if c.RowSpan != 1 || c.DisplayText == "" {
					continue
				}
				cw := spanWidth(sheet.ColWidthsMm, c.Col, c.ColSpan) - c.Style.Padding.Left - c.Style.Padding.Right
				_, _, textH := font.WrapText(
					opts.Fonts, c.Style.FontFamily, c.DisplayText, c.Style.FontSize,
					c.Style.LineHeight, cw, 0, c.Style.Wrap, c.Style.ShrinkToFit,
					c.Style.Align, c.Style.Valign,
				)
				req := textH + c.Style.Padding.Top + c.Style.Padding.Bottom
				if req > h {
					h = req
				}
			}
		}
		rowHeights[r] = layout.Quantize(h)
	}

	// Step 2: Partition rows by Band
	var reportHeaderRows, pageHeaderRows, detailRows, pageFooterRows, reportFooterRows []int
	for r := 0; r < sheet.RowCount; r++ {
		switch sheet.Rows[r].Band {
		case schema.BandReportHeader:
			reportHeaderRows = append(reportHeaderRows, r)
		case schema.BandPageHeader:
			pageHeaderRows = append(pageHeaderRows, r)
		case schema.BandPageFooter:
			pageFooterRows = append(pageFooterRows, r)
		case schema.BandReportFooter:
			reportFooterRows = append(reportFooterRows, r)
		default:
			detailRows = append(detailRows, r)
		}
	}

	sumH := func(rows []int) float64 {
		s := 0.0
		for _, r := range rows {
			s += rowHeights[r]
		}
		return s
	}

	rhH := sumH(reportHeaderRows)
	phH := sumH(pageHeaderRows)
	pfH := sumH(pageFooterRows)
	rfH := sumH(reportFooterRows)
	usableH := ps.HeightMm - ps.Margins.Top - ps.Margins.Bottom
	usableW := ps.WidthMm - ps.Margins.Left - ps.Margins.Right

	// Step 3: Slice detail rows into vertical pages (supporting fixedDetailRowsPerPage + padBlankRows!)
	type vPageSpec struct {
		detailIdx  []int
		blankCount int
		isFirst    bool
		isLast     bool
	}
	var vPages []vPageSpec
	fixedN := sheet.Pagination.FixedDetailRowsPerPage

	if ps.Continuous {
		vPages = []vPageSpec{{detailIdx: detailRows, isFirst: true, isLast: true}}
	} else if fixedN > 0 {
		if len(detailRows) == 0 {
			blanks := 0
			if sheet.Pagination.PadBlankRows {
				blanks = fixedN
			}
			vPages = append(vPages, vPageSpec{detailIdx: nil, blankCount: blanks, isFirst: true, isLast: true})
		} else {
			for i := 0; i < len(detailRows); i += fixedN {
				end := i + fixedN
				if end > len(detailRows) {
					end = len(detailRows)
				}
				chunk := detailRows[i:end]
				blanks := 0
				if sheet.Pagination.PadBlankRows && len(chunk) < fixedN {
					blanks = fixedN - len(chunk)
				}
				vPages = append(vPages, vPageSpec{detailIdx: chunk, blankCount: blanks})
			}
			vPages[0].isFirst = true
			vPages[len(vPages)-1].isLast = true
		}
	} else {
		// Auto-height streaming pagination
		if len(detailRows) == 0 {
			vPages = append(vPages, vPageSpec{isFirst: true, isLast: true})
		} else {
			cur := []int{}
			curH := 0.0
			pageIdx := 0
			for _, r := range detailRows {
				avail := usableH - phH - pfH
				if pageIdx == 0 {
					avail -= rhH
				}
				if avail < 10 {
					avail = 10
				}
				if len(cur) > 0 && curH+rowHeights[r] > avail {
					vPages = append(vPages, vPageSpec{detailIdx: cur})
					cur = []int{r}
					curH = rowHeights[r]
					pageIdx++
				} else {
					cur = append(cur, r)
					curH += rowHeights[r]
				}
			}
			if len(cur) > 0 {
				vPages = append(vPages, vPageSpec{detailIdx: cur})
			}
			// Check if reportFooter fits on last page; if not, push an extra footer page
			last := vPages[len(vPages)-1]
			lastUsed := phH + pfH + sumH(last.detailIdx) + rfH
			if len(vPages) == 1 {
				lastUsed += rhH
			}
			if rfH > 0 && lastUsed > usableH && len(last.detailIdx) > 0 {
				vPages = append(vPages, vPageSpec{})
			}
			vPages[0].isFirst = true
			vPages[len(vPages)-1].isLast = true
		}
	}

	// Step 4: Horizontal column slicing for wide reports
	type hSlice struct {
		cols []int // original column indices included on this horizontal slice
	}
	var hSlices []hSlice
	repeatCols := sheet.Pagination.RepeatHorizontalHeaderCols
	if repeatCols < 0 {
		repeatCols = 0
	}
	if repeatCols >= sheet.ColCount {
		repeatCols = 0
	}
	totalW := 0.0
	for _, w := range sheet.ColWidthsMm {
		totalW += w
	}
	if totalW <= usableW+0.5 || sheet.ColCount == 0 {
		cols := make([]int, sheet.ColCount)
		for i := range cols {
			cols[i] = i
		}
		hSlices = []hSlice{{cols: cols}}
	} else {
		prefixCols := make([]int, repeatCols)
		prefixW := 0.0
		for i := 0; i < repeatCols; i++ {
			prefixCols[i] = i
			prefixW += sheet.ColWidthsMm[i]
		}
		cur := append([]int(nil), prefixCols...)
		curW := prefixW
		for c := repeatCols; c < sheet.ColCount; c++ {
			w := sheet.ColWidthsMm[c]
			if len(cur) > repeatCols && curW+w > usableW+0.5 {
				hSlices = append(hSlices, hSlice{cols: cur})
				cur = append(append([]int(nil), prefixCols...), c)
				curW = prefixW + w
			} else {
				cur = append(cur, c)
				curW += w
			}
		}
		if len(cur) > 0 {
			hSlices = append(hSlices, hSlice{cols: cur})
		}
	}

	// Step 5: Compute cumulative page sums for PAGE_SUM / BROUGHT_FORWARD / CARRY_FORWARD
	totalPages := len(vPages) * len(hSlices)
	pageOriginSums := make([]map[string]decimal.Decimal, len(vPages))
	pageOriginCounts := make([]map[string]int64, len(vPages))
	for vpIdx, vp := range vPages {
		sums := map[string]decimal.Decimal{}
		cnts := map[string]int64{}
		for _, r := range vp.detailIdx {
			for _, c := range cellsByRow[r] {
				if c.OriginCoord != "" {
					if d, ok := c.Value.AsDecimal(); ok {
						sums[c.OriginCoord] = sums[c.OriginCoord].Add(d)
					}
					if !c.Value.IsNull() && c.DisplayText != "" {
						cnts[c.OriginCoord]++
					}
				}
			}
		}
		pageOriginSums[vpIdx] = sums
		pageOriginCounts[vpIdx] = cnts
	}

	blankRowH := 7.5
	if sheet.Pagination.BlankRowTemplateRow >= 0 && sheet.Pagination.BlankRowTemplateRow < len(tpl.Grid.Rows) {
		blankRowH = tpl.Grid.Rows[sheet.Pagination.BlankRowTemplateRow].HeightMm
	}

	fontsUsedSet := map[string]bool{}
	var pages []layout.LayoutPage
	pageNum := 0

	for vpIdx, vp := range vPages {
		// Assemble ordered physical rows for this vertical page
		type physRow struct {
			srcRow  int // -1 for padded blank row
			height  float64
			isBlank bool
		}
		var pRows []physRow
		if vp.isFirst {
			for _, r := range reportHeaderRows {
				pRows = append(pRows, physRow{srcRow: r, height: rowHeights[r]})
			}
		}
		for _, r := range pageHeaderRows {
			pRows = append(pRows, physRow{srcRow: r, height: rowHeights[r]})
		}
		for _, r := range vp.detailIdx {
			pRows = append(pRows, physRow{srcRow: r, height: rowHeights[r]})
		}
		for b := 0; b < vp.blankCount; b++ {
			pRows = append(pRows, physRow{srcRow: -1, height: blankRowH, isBlank: true})
		}
		for _, r := range pageFooterRows {
			pRows = append(pRows, physRow{srcRow: r, height: rowHeights[r]})
		}
		if vp.isLast {
			for _, r := range reportFooterRows {
				pRows = append(pRows, physRow{srcRow: r, height: rowHeights[r]})
			}
		}

		// Map srcRow -> physical Y positions on this page
		yPos := make([]float64, len(pRows))
		srcToPhysIdx := map[int]int{}
		curY := ps.Margins.Top + offY
		for i, pr := range pRows {
			yPos[i] = curY
			if !pr.isBlank {
				srcToPhysIdx[pr.srcRow] = i
			}
			curY += pr.height
		}

		for _, hs := range hSlices {
			pageNum++
			// Map original col -> X offset on this horizontal slice
			colToX := map[int]float64{}
			colInSlice := map[int]bool{}
			curX := ps.Margins.Left + offX
			for _, col := range hs.cols {
				colToX[col] = curX
				colInSlice[col] = true
				curX += sheet.ColWidthsMm[col]
			}

			var ops []layout.DrawOp
			emittedOnPage := map[*grid.ExpandedCell]bool{}

			// Build page-scoped deferred evaluator
			evalDeferred := func(c *grid.ExpandedCell) string {
				env := makePageDeferredEnv(pageNum, totalPages, vpIdx, pageOriginSums, pageOriginCounts)
				if c.DeferredIsFormula {
					v, err := expr.Eval(c.DeferredExpr, env)
					if err != nil {
						return "#ERR"
					}
					return expr.FormatValue(v, c.Style.Format)
				}
				s, err := expr.Interpolate(c.DeferredExpr, env)
				if err != nil {
					return c.DeferredExpr
				}
				return s
			}

			for i, pr := range pRows {
				if pr.isBlank {
					for _, bc := range sheet.BlankRowCells {
						if !colInSlice[bc.Col] {
							continue
						}
						x := colToX[bc.Col]
						w := sheet.ColWidthsMm[bc.Col]
						ops = append(ops, emitCellOps(&bc, "", x, yPos[i], w, pr.height, opts.Fonts, fontsUsedSet)...)
					}
					continue
				}

				for _, c := range cellsByRow[pr.srcRow] {
					if emittedOnPage[c] || !colInSlice[c.Col] {
						continue
					}
					emittedOnPage[c] = true

					// Compute clipped width within current hSlice
					w := 0.0
					for cc := c.Col; cc < c.Col+c.ColSpan; cc++ {
						if colInSlice[cc] {
							w += sheet.ColWidthsMm[cc]
						}
					}
					if w <= 0 {
						continue
					}

					// Compute clipped height within current vPage
					h := 0.0
					for rr := c.Row; rr < c.Row+c.RowSpan; rr++ {
						if pi, ok := srcToPhysIdx[rr]; ok {
							h += pRows[pi].height
						}
					}
					if h <= 0 {
						h = pr.height
					}

					txt := c.DisplayText
					if c.DeferredExpr != "" {
						txt = evalDeferred(c)
					}
					ops = append(ops, emitCellOps(c, txt, colToX[c.Col], yPos[i], w, h, opts.Fonts, fontsUsedSet)...)
				}
			}

			// Handle split vertical merged cells carried over from an earlier page
			if len(vp.detailIdx) > 0 {
				firstDetail := vp.detailIdx[0]
				for idx := range sheet.Cells {
					c := &sheet.Cells[idx]
					if c.Row < firstDetail && c.Row+c.RowSpan > firstDetail && !emittedOnPage[c] && colInSlice[c.Col] {
						emittedOnPage[c] = true
						h := 0.0
						startPi := -1
						for rr := firstDetail; rr < c.Row+c.RowSpan; rr++ {
							if pi, ok := srcToPhysIdx[rr]; ok {
								if startPi < 0 {
									startPi = pi
								}
								h += pRows[pi].height
							}
						}
						if startPi >= 0 && h > 0 {
							w := 0.0
							for cc := c.Col; cc < c.Col+c.ColSpan; cc++ {
								if colInSlice[cc] {
									w += sheet.ColWidthsMm[cc]
								}
							}
							ops = append(ops, emitCellOps(c, c.DisplayText, colToX[c.Col], yPos[startPi], w, h, opts.Fonts, fontsUsedSet)...)
						}
					}
				}
			}

			pageH := ps.HeightMm
			if ps.Continuous {
				pageH = layout.Quantize(curY + ps.Margins.Bottom)
				if pageH < 40 {
					pageH = 40
				}
			}

			var wm *layout.WatermarkOp
			if ps.Watermark != nil && ps.Watermark.Enabled && ps.Watermark.Text != "" {
				wm = buildWatermark(ps.Watermark)
			}

			pages = append(pages, layout.LayoutPage{
				PageNumber: pageNum,
				TotalPages: totalPages,
				WidthMm:    layout.Quantize(ps.WidthMm),
				HeightMm:   layout.Quantize(pageH),
				Watermark:  wm,
				Ops:        ops,
			})
		}
	}

	fontsUsed := make([]string, 0, len(fontsUsedSet))
	for f := range fontsUsedSet {
		fontsUsed = append(fontsUsed, f)
	}
	if len(fontsUsed) == 0 {
		fontsUsed = []string{font.DefaultFontFamily}
	}

	return &layout.LayoutDocument{
		SchemaVersion: schema.CurrentSchemaVersion,
		Title:         tpl.Name,
		Pages:         pages,
		FontsUsed:     fontsUsed,
		Stats: layout.RenderStats{
			TotalPages:   len(pages),
			ExpandedRows: sheet.RowCount,
			ExpandedCols: sheet.ColCount,
		},
	}, nil
}

func emitCellOps(c *grid.ExpandedCell, text string, x, y, w, h float64, fonts *font.Registry, fontsUsed map[string]bool) []layout.DrawOp {
	var ops []layout.DrawOp
	x, y, w, h = layout.Quantize(x), layout.Quantize(y), layout.Quantize(w), layout.Quantize(h)
	st := c.Style

	// 1. Background fill
	if st.BgColor != "" {
		ops = append(ops, layout.DrawOp{
			Kind:      layout.OpRect,
			ZIndex:    1,
			X:         x,
			Y:         y,
			W:         w,
			H:         h,
			FillColor: st.BgColor,
		})
	}

	// 2. Borders
	if st.BorderTop != nil && st.BorderTop.Width > 0 {
		ops = append(ops, layout.DrawOp{Kind: layout.OpLine, ZIndex: 5, X: x, Y: y, X2: x + w, Y2: y, StrokeColor: st.BorderTop.Color, StrokeWidth: st.BorderTop.Width, LineStyle: st.BorderTop.Style})
	}
	if st.BorderRight != nil && st.BorderRight.Width > 0 {
		ops = append(ops, layout.DrawOp{Kind: layout.OpLine, ZIndex: 5, X: x + w, Y: y, X2: x + w, Y2: y + h, StrokeColor: st.BorderRight.Color, StrokeWidth: st.BorderRight.Width, LineStyle: st.BorderRight.Style})
	}
	if st.BorderBottom != nil && st.BorderBottom.Width > 0 {
		ops = append(ops, layout.DrawOp{Kind: layout.OpLine, ZIndex: 5, X: x, Y: y + h, X2: x + w, Y2: y + h, StrokeColor: st.BorderBottom.Color, StrokeWidth: st.BorderBottom.Width, LineStyle: st.BorderBottom.Style})
	}
	if st.BorderLeft != nil && st.BorderLeft.Width > 0 {
		ops = append(ops, layout.DrawOp{Kind: layout.OpLine, ZIndex: 5, X: x, Y: y, X2: x, Y2: y + h, StrokeColor: st.BorderLeft.Color, StrokeWidth: st.BorderLeft.Width, LineStyle: st.BorderLeft.Style})
	}

	// 3. Content by kind
	switch c.Kind {
	case schema.CellDiagonal:
		if c.Diagonal != nil && len(c.Diagonal.Titles) >= 2 {
			ops = append(ops, emitDiagonalOps(c.Diagonal, st, x, y, w, h, fonts, fontsUsed)...)
		}
	case schema.CellBarcode:
		if c.Barcode != nil && c.Barcode.Value != "" {
			pad := 1.0
			ops = append(ops, layout.DrawOp{
				Kind:     layout.OpBarcode,
				ZIndex:   10,
				X:        x + pad,
				Y:        y + pad,
				W:        math.Max(2, w-2*pad),
				H:        math.Max(2, h-2*pad),
				Format:   c.Barcode.Format,
				Content:  c.Barcode.Value,
				ShowText: c.Barcode.ShowText,
			})
		}
	case schema.CellQRCode:
		if c.QRCode != nil && c.QRCode.Value != "" {
			side := math.Min(w, h) - 1.6
			if side < 4 {
				side = math.Min(w, h)
			}
			ops = append(ops, layout.DrawOp{
				Kind:    layout.OpQRCode,
				ZIndex:  10,
				X:       layout.Quantize(x + (w-side)/2),
				Y:       layout.Quantize(y + (h-side)/2),
				W:       layout.Quantize(side),
				H:       layout.Quantize(side),
				Content: c.QRCode.Value,
				ECLevel: c.QRCode.ECLevel,
			})
		}
	case schema.CellChart:
		if c.Chart != nil && len(c.ChartPoints) > 0 {
			ops = append(ops, emitChartOps(c.Chart, c.ChartPoints, st, x, y, w, h, fonts, fontsUsed)...)
		}
	case schema.CellImage:
		if c.Image != nil && (c.Image.AssetID != "" || c.Image.DataURI != "") {
			ops = append(ops, layout.DrawOp{
				Kind:    layout.OpImage,
				ZIndex:  10,
				X:       x + st.Padding.Left,
				Y:       y + st.Padding.Top,
				W:       math.Max(1, w-st.Padding.Left-st.Padding.Right),
				H:       math.Max(1, h-st.Padding.Top-st.Padding.Bottom),
				AssetID: c.Image.AssetID,
				DataURI: c.Image.DataURI,
				Fit:     c.Image.Fit,
				Opacity: c.Image.Opacity,
			})
		}
	default:
		if text != "" {
			fontsUsed[st.FontFamily] = true
			ix := x + st.Padding.Left
			iy := y + st.Padding.Top
			iw := math.Max(1, w-st.Padding.Left-st.Padding.Right)
			ih := math.Max(1, h-st.Padding.Top-st.Padding.Bottom)
			lines, effSize, _ := font.WrapText(
				fonts, st.FontFamily, text, st.FontSize, st.LineHeight,
				iw, ih, st.Wrap, st.ShrinkToFit, st.Align, st.Valign,
			)
			ops = append(ops, layout.DrawOp{
				Kind:          layout.OpText,
				ZIndex:        10,
				X:             layout.Quantize(ix),
				Y:             layout.Quantize(iy),
				W:             layout.Quantize(iw),
				H:             layout.Quantize(ih),
				FontFamily:    st.FontFamily,
				FontSizePt:    effSize,
				Bold:          st.Bold,
				Italic:        st.Italic,
				Underline:     st.Underline,
				Strikethrough: st.Strikethrough,
				Color:         st.Color,
				Align:         st.Align,
				Valign:        st.Valign,
				Lines:         lines,
			})
		}
	}

	return ops
}

func emitChartOps(ch *schema.ChartSpec, pts []grid.ChartPoint, st schema.ResolvedStyle, x, y, w, h float64, fonts *font.Registry, fontsUsed map[string]bool) []layout.DrawOp {
	var ops []layout.DrawOp
	fontsUsed[st.FontFamily] = true
	accent := ch.Color
	if accent == "" {
		accent = "#4F46E5"
	}
	padL, padR, padT, padB := 6.0, 4.0, 7.0, 8.0
	if ch.Title != "" {
		tl, _, _ := font.WrapText(fonts, st.FontFamily, ch.Title, 8.5, 1.2, w-8, 5, false, true, "center", "top")
		ops = append(ops, layout.DrawOp{
			Kind: layout.OpText, ZIndex: 10, X: x + 4, Y: y + 1.2, W: w - 8, H: 5,
			FontFamily: st.FontFamily, FontSizePt: 8.5, Bold: true, Color: "#0F172A", Align: "center", Lines: tl,
		})
	} else {
		padT = 4.0
	}

	plotX := x + padL
	plotY := y + padT
	plotW := math.Max(10, w-padL-padR)
	plotH := math.Max(10, h-padT-padB)

	// Axes & horizontal gridlines
	ops = append(ops,
		layout.DrawOp{Kind: layout.OpLine, ZIndex: 6, X: plotX, Y: plotY + plotH, X2: plotX + plotW, Y2: plotY + plotH, StrokeColor: "#64748B", StrokeWidth: 0.25},
		layout.DrawOp{Kind: layout.OpLine, ZIndex: 6, X: plotX, Y: plotY, X2: plotX, Y2: plotY + plotH, StrokeColor: "#CBD5E1", StrokeWidth: 0.2},
		layout.DrawOp{Kind: layout.OpLine, ZIndex: 5, X: plotX, Y: plotY + plotH*0.5, X2: plotX + plotW, Y2: plotY + plotH*0.5, StrokeColor: "#E2E8F0", StrokeWidth: 0.15, LineStyle: "dashed"},
	)

	maxVal := 0.0
	for _, p := range pts {
		if p.Value > maxVal {
			maxVal = p.Value
		}
	}
	if maxVal <= 0 {
		maxVal = 1
	}

	slotW := plotW / float64(len(pts))
	palette := []string{accent, "#0EA5E9", "#10B981", "#F59E0B", "#8B5CF6", "#EC4899"}
	var prevX, prevY float64

	for i, pt := range pts {
		ratio := pt.Value / maxVal
		if ratio < 0 {
			ratio = 0
		}
		barH := ratio * (plotH - 3)
		cx := plotX + (float64(i)+0.5)*slotW
		topY := plotY + plotH - barH

		if ch.Type == "line" {
			if i > 0 {
				ops = append(ops, layout.DrawOp{
					Kind: layout.OpLine, ZIndex: 9,
					X: layout.Quantize(prevX), Y: layout.Quantize(prevY),
					X2: layout.Quantize(cx), Y2: layout.Quantize(topY),
					StrokeColor: accent, StrokeWidth: 0.55,
				})
			}
			ops = append(ops, layout.DrawOp{
				Kind: layout.OpRect, ZIndex: 10,
				X: layout.Quantize(cx - 1.0), Y: layout.Quantize(topY - 1.0), W: 2.0, H: 2.0,
				FillColor: accent, Radius: 1.0,
			})
			prevX, prevY = cx, topY
		} else {
			bw := math.Min(slotW*0.58, 16.0)
			bx := cx - bw/2
			col := palette[i%len(palette)]
			if ch.Color != "" {
				col = ch.Color
			}
			ops = append(ops, layout.DrawOp{
				Kind: layout.OpRect, ZIndex: 8,
				X: layout.Quantize(bx), Y: layout.Quantize(topY), W: layout.Quantize(bw), H: layout.Quantize(barH),
				FillColor: col, Radius: 0.6,
			})
		}

		// Value label above point/bar
		valTxt := formatCompactVal(pt.Value)
		vl, _, _ := font.WrapText(fonts, st.FontFamily, valTxt, 6.5, 1.1, slotW, 3.5, false, true, "center", "bottom")
		ops = append(ops, layout.DrawOp{
			Kind: layout.OpText, ZIndex: 11,
			X: layout.Quantize(plotX + float64(i)*slotW), Y: layout.Quantize(math.Max(plotY-1, topY-3.5)), W: layout.Quantize(slotW), H: 3.5,
			FontFamily: st.FontFamily, FontSizePt: 6.5, Color: "#334155", Align: "center", Lines: vl,
		})

		// X-axis label
		xl, _, _ := font.WrapText(fonts, st.FontFamily, pt.Label, 6.8, 1.1, slotW-0.5, 5.5, false, true, "center", "top")
		ops = append(ops, layout.DrawOp{
			Kind: layout.OpText, ZIndex: 11,
			X: layout.Quantize(plotX + float64(i)*slotW + 0.25), Y: layout.Quantize(plotY + plotH + 1.2), W: layout.Quantize(slotW - 0.5), H: 5.5,
			FontFamily: st.FontFamily, FontSizePt: 6.8, Color: "#475569", Align: "center", Lines: xl,
		})
	}
	return ops
}

func formatCompactVal(v float64) string {
	if math.Abs(v) >= 10000 {
		return fmt.Sprintf("%.1f万", v/10000)
	}
	if v == math.Trunc(v) {
		return fmt.Sprintf("%.0f", v)
	}
	return fmt.Sprintf("%.1f", v)
}

func emitDiagonalOps(diag *schema.DiagonalDef, st schema.ResolvedStyle, x, y, w, h float64, fonts *font.Registry, fontsUsed map[string]bool) []layout.DrawOp {
	var ops []layout.DrawOp
	lineColor := "#334155"
	if st.BorderBottom != nil && st.BorderBottom.Color != "" {
		lineColor = st.BorderBottom.Color
	}
	fontsUsed[st.FontFamily] = true
	fs := math.Max(7.0, st.FontSize-1.0)

	if len(diag.Titles) == 2 {
		ops = append(ops, layout.DrawOp{
			Kind: layout.OpLine, ZIndex: 6,
			X: x, Y: y, X2: x + w, Y2: y + h,
			StrokeColor: lineColor, StrokeWidth: 0.22, LineStyle: "solid",
		})
		// Bottom-left title (row dimension)
		lines0, eff0, _ := font.WrapText(fonts, st.FontFamily, diag.Titles[0], fs, 1.2, w*0.55, h*0.48, false, true, "left", "bottom")
		ops = append(ops, layout.DrawOp{
			Kind: layout.OpText, ZIndex: 10,
			X: layout.Quantize(x + 1.2), Y: layout.Quantize(y + h*0.48), W: layout.Quantize(w * 0.55), H: layout.Quantize(h*0.48 - 0.8),
			FontFamily: st.FontFamily, FontSizePt: eff0, Bold: st.Bold, Color: st.Color, Align: "left", Valign: "bottom", Lines: lines0,
		})
		// Top-right title (col dimension)
		lines1, eff1, _ := font.WrapText(fonts, st.FontFamily, diag.Titles[1], fs, 1.2, w*0.55, h*0.48, false, true, "right", "top")
		ops = append(ops, layout.DrawOp{
			Kind: layout.OpText, ZIndex: 10,
			X: layout.Quantize(x + w*0.45 - 1.2), Y: layout.Quantize(y + 0.8), W: layout.Quantize(w * 0.55), H: layout.Quantize(h * 0.48),
			FontFamily: st.FontFamily, FontSizePt: eff1, Bold: st.Bold, Color: st.Color, Align: "right", Valign: "top", Lines: lines1,
		})
	} else if len(diag.Titles) >= 3 {
		// 3-way Chinese diagonal header: (x,y)->(x+w*0.5, y+h) and (x,y)->(x+w, y+h*0.5)
		ops = append(ops,
			layout.DrawOp{Kind: layout.OpLine, ZIndex: 6, X: x, Y: y, X2: layout.Quantize(x + w*0.5), Y2: y + h, StrokeColor: lineColor, StrokeWidth: 0.22, LineStyle: "solid"},
			layout.DrawOp{Kind: layout.OpLine, ZIndex: 6, X: x, Y: y, X2: x + w, Y2: layout.Quantize(y + h*0.5), StrokeColor: lineColor, StrokeWidth: 0.22, LineStyle: "solid"},
		)
		l0, e0, _ := font.WrapText(fonts, st.FontFamily, diag.Titles[0], fs-0.5, 1.2, w*0.4, h*0.4, false, true, "left", "bottom")
		l1, e1, _ := font.WrapText(fonts, st.FontFamily, diag.Titles[1], fs-0.5, 1.2, w*0.45, h*0.4, false, true, "right", "bottom")
		l2, e2, _ := font.WrapText(fonts, st.FontFamily, diag.Titles[2], fs-0.5, 1.2, w*0.45, h*0.4, false, true, "right", "top")
		ops = append(ops,
			layout.DrawOp{Kind: layout.OpText, ZIndex: 10, X: x + 1, Y: y + h*0.55, W: w * 0.4, H: h*0.45 - 0.6, FontFamily: st.FontFamily, FontSizePt: e0, Bold: st.Bold, Color: st.Color, Lines: l0},
			layout.DrawOp{Kind: layout.OpText, ZIndex: 10, X: x + w*0.5, Y: y + h*0.55, W: w*0.5 - 1, H: h*0.45 - 0.6, FontFamily: st.FontFamily, FontSizePt: e1, Bold: st.Bold, Color: st.Color, Lines: l1},
			layout.DrawOp{Kind: layout.OpText, ZIndex: 10, X: x + w*0.5, Y: y + 0.6, W: w*0.5 - 1, H: h * 0.4, FontFamily: st.FontFamily, FontSizePt: e2, Bold: st.Bold, Color: st.Color, Lines: l2},
		)
	}
	return ops
}

func makePageDeferredEnv(
	pageNum, totalPages, vpIdx int,
	pageSums []map[string]decimal.Decimal,
	pageCounts []map[string]int64,
) *expr.Env {
	return &expr.Env{
		Vars: map[string]expr.Value{
			"__page_num":    expr.IntVal(int64(pageNum)),
			"__total_pages": expr.IntVal(int64(totalPages)),
		},
		ResolveFunc: func(name string, args []expr.Node, eval func(expr.Node) (expr.Value, error)) (expr.Value, bool, error) {
			switch name {
			case "PAGE_SUM":
				if len(args) == 1 {
					if id, ok := args[0].(expr.IdentNode); ok {
						return expr.DecVal(pageSums[vpIdx][strings.ToUpper(id.Name)]), true, nil
					}
				}
			case "PAGE_COUNT":
				if len(args) == 1 {
					if id, ok := args[0].(expr.IdentNode); ok {
						return expr.IntVal(pageCounts[vpIdx][strings.ToUpper(id.Name)]), true, nil
					}
				}
			case "BROUGHT_FORWARD": // 承前页: pages 0..vpIdx-1
				if len(args) == 1 {
					if id, ok := args[0].(expr.IdentNode); ok {
						key := strings.ToUpper(id.Name)
						sum := decimal.Zero
						for i := 0; i < vpIdx; i++ {
							sum = sum.Add(pageSums[i][key])
						}
						return expr.DecVal(sum), true, nil
					}
				}
			case "CARRY_FORWARD": // 过次页: pages 0..vpIdx
				if len(args) == 1 {
					if id, ok := args[0].(expr.IdentNode); ok {
						key := strings.ToUpper(id.Name)
						sum := decimal.Zero
						for i := 0; i <= vpIdx; i++ {
							sum = sum.Add(pageSums[i][key])
						}
						return expr.DecVal(sum), true, nil
					}
				}
			}
			return expr.NullVal(), false, nil
		},
	}
}

func spanWidth(colWidths []float64, col, span int) float64 {
	s := 0.0
	for c := col; c < col+span && c < len(colWidths); c++ {
		s += colWidths[c]
	}
	return s
}

func buildWatermark(wm *schema.Watermark) *layout.WatermarkOp {
	fs := wm.FontSize
	if fs <= 0 {
		fs = 28
	}
	col := wm.Color
	if col == "" {
		col = "#CBD5E1"
	}
	op := wm.Opacity
	if op <= 0 {
		op = 0.25
	}
	ang := wm.Angle
	if ang == 0 {
		ang = -30
	}
	return &layout.WatermarkOp{
		Text:       wm.Text,
		FontFamily: font.DefaultFontFamily,
		FontSizePt: fs,
		Color:      col,
		Opacity:    op,
		Angle:      ang,
	}
}

// Placeholder to keep fmt used if needed later
var _ = fmt.Sprintf
