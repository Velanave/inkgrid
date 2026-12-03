package form

import (
	"fmt"
	"math"
	"sort"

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

// RenderForm compiles a millimeter-precision Form (套打/面单/小票) template into LayoutDocument (D03 §3.5).
func RenderForm(tpl *schema.Template, dc *grid.DataContext, opts Options) (*layout.LayoutDocument, error) {
	if tpl == nil || tpl.Form == nil {
		return nil, fmt.Errorf("inkgrid.form.invalid_template: 模板缺少 form 定义")
	}
	if opts.Fonts == nil {
		opts.Fonts = font.Default()
	}
	if dc == nil {
		dc = &grid.DataContext{Params: map[string]expr.Value{}, Datasets: map[string][]map[string]expr.Value{}}
	}
	for _, ds := range tpl.Datasets {
		if _, ok := dc.Datasets[ds.Name]; !ok && len(ds.SampleData) > 0 {
			rows := make([]map[string]expr.Value, len(ds.SampleData))
			for i, r := range ds.SampleData {
				m := make(map[string]expr.Value, len(r))
				for k, v := range r {
					m[k] = expr.FromAny(v)
				}
				rows[i] = m
			}
			dc.Datasets[ds.Name] = rows
		}
	}

	ps := tpl.PageSetup
	offX := ps.PrintOffset.X + opts.PrintOffset.X
	offY := ps.PrintOffset.Y + opts.PrintOffset.Y

	baseVars := make(map[string]expr.Value, len(dc.Params)+len(dc.Datasets))
	for k, v := range dc.Params {
		baseVars[k] = v
	}
	for dsName, rows := range dc.Datasets {
		list := make([]expr.Value, len(rows))
		for i, r := range rows {
			list[i] = expr.MapVal(r)
		}
		baseVars[dsName] = expr.ListVal(list)
	}

	// Sort elements stably by zIndex
	elems := append([]schema.FormElement(nil), tpl.Form.Elements...)
	sort.SliceStable(elems, func(i, j int) bool { return elems[i].ZIndex < elems[j].ZIndex })

	// Determine pagination driven by any paginate table element
	var primaryTable *schema.FormElement
	for i := range elems {
		if elems[i].Kind == "table" && elems[i].OverflowBehavior != "grow" {
			primaryTable = &elems[i]
			break
		}
	}

	totalPages := 1
	maxRows := 0
	var tableRows []map[string]expr.Value
	if primaryTable != nil {
		tableRows = dc.Datasets[primaryTable.Dataset]
		maxRows = primaryTable.MaxRowsPerPage
		if maxRows <= 0 {
			rh := primaryTable.RowHeightMm
			if rh <= 0 {
				rh = 6.5
			}
			hh := 0.0
			if primaryTable.ShowHeader {
				hh = primaryTable.HeaderHeightMm
				if hh <= 0 {
					hh = rh
				}
			}
			maxRows = int(math.Floor((primaryTable.HeightMm - hh) / rh))
			if maxRows < 1 {
				maxRows = 1
			}
		}
		if len(tableRows) > maxRows {
			totalPages = (len(tableRows) + maxRows - 1) / maxRows
		}
	}

	fontsUsedSet := map[string]bool{}
	var pages []layout.LayoutPage

	for p := 0; p < totalPages; p++ {
		pageNum := p + 1
		vars := make(map[string]expr.Value, len(baseVars)+2)
		for k, v := range baseVars {
			vars[k] = v
		}
		vars["__page_num"] = expr.IntVal(int64(pageNum))
		vars["__total_pages"] = expr.IntVal(int64(totalPages))
		env := &expr.Env{Vars: vars}

		// Calculate dynamic grow deltaY for thermal receipts (continuous mode)
		growDeltaY := 0.0
		growTriggerY := math.MaxFloat64
		for _, el := range elems {
			if el.Kind == "table" && el.OverflowBehavior == "grow" {
				rows := dc.Datasets[el.Dataset]
				rh := el.RowHeightMm
				if rh <= 0 {
					rh = 5.5
				}
				hh := 0.0
				if el.ShowHeader {
					hh = el.HeaderHeightMm
					if hh <= 0 {
						hh = rh
					}
				}
				actualH := hh + float64(len(rows))*rh
				if actualH > el.HeightMm {
					growDeltaY = actualH - el.HeightMm
					growTriggerY = el.YMm + el.HeightMm - 0.01
				}
			}
		}

		var ops []layout.DrawOp
		maxBottomY := 0.0

		for _, el := range elems {
			// Skip non-repeating elements on subsequent pages
			if pageNum > 1 && el.RepeatOnEveryPage != nil && !*el.RepeatOnEveryPage && el.Kind != "table" {
				continue
			}
			if el.VisibleWhen != "" {
				v, err := expr.Eval(el.VisibleWhen, env)
				if err != nil || !v.AsBool() {
					continue
				}
			}

			ex := layout.Quantize(el.XMm + offX)
			ey := layout.Quantize(el.YMm + offY)
			if growDeltaY > 0 && el.YMm >= growTriggerY {
				ey = layout.Quantize(ey + growDeltaY)
			}
			ew := layout.Quantize(el.WidthMm)
			eh := layout.Quantize(el.HeightMm)

			switch el.Kind {
			case "text":
				txt, _ := expr.Interpolate(el.Value, env)
				st := schema.ResolveStyle(tpl.Styles, el.StyleRef, el.Style)
				if st.Format != "" {
					txt = expr.FormatValue(expr.FromAny(txt), st.Format)
				}
				fontsUsedSet[st.FontFamily] = true
				lines, effSize, _ := font.WrapText(
					opts.Fonts, st.FontFamily, txt, st.FontSize, st.LineHeight,
					ew, eh, st.Wrap, st.ShrinkToFit, st.Align, st.Valign,
				)
				if st.BgColor != "" {
					ops = append(ops, layout.DrawOp{Kind: layout.OpRect, ZIndex: el.ZIndex, X: ex, Y: ey, W: ew, H: eh, FillColor: st.BgColor})
				}
				ops = append(ops, layout.DrawOp{
					Kind:          layout.OpText,
					ZIndex:        el.ZIndex,
					X:             ex,
					Y:             ey,
					W:             ew,
					H:             eh,
					Rotation:      el.Rotation,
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
				if ey+eh > maxBottomY {
					maxBottomY = ey + eh
				}

			case "line":
				lw := el.LineWidthMm
				if lw <= 0 {
					lw = 0.25
				}
				col := el.StrokeColor
				if col == "" {
					col = "#1E293B"
				}
				ls := el.LineStyle
				if ls == "" {
					ls = "solid"
				}
				x2, y2 := ex+ew, ey+eh
				if math.Abs(eh) < 0.05 {
					y2 = ey
				}
				if math.Abs(ew) < 0.05 {
					x2 = ex
				}
				ops = append(ops, layout.DrawOp{
					Kind: layout.OpLine, ZIndex: el.ZIndex,
					X: ex, Y: ey, X2: layout.Quantize(x2), Y2: layout.Quantize(y2),
					StrokeColor: col, StrokeWidth: lw, LineStyle: ls,
				})
				if math.Max(ey, y2) > maxBottomY {
					maxBottomY = math.Max(ey, y2)
				}

			case "rect":
				col := el.StrokeColor
				if col == "" && el.FillColor == "" {
					col = "#334155"
				}
				lw := el.LineWidthMm
				if lw <= 0 && col != "" {
					lw = 0.25
				}
				ops = append(ops, layout.DrawOp{
					Kind: layout.OpRect, ZIndex: el.ZIndex,
					X: ex, Y: ey, W: ew, H: eh,
					FillColor: el.FillColor, StrokeColor: col, StrokeWidth: lw,
					LineStyle: el.LineStyle, Radius: el.BorderRadiusMm,
				})
				if ey+eh > maxBottomY {
					maxBottomY = ey + eh
				}

			case "barcode":
				content, _ := expr.Interpolate(el.Value, env)
				fmtName := el.BarcodeFormat
				if fmtName == "" {
					fmtName = "code128"
				}
				ops = append(ops, layout.DrawOp{
					Kind: layout.OpBarcode, ZIndex: el.ZIndex,
					X: ex, Y: ey, W: ew, H: eh, Rotation: el.Rotation,
					Format: fmtName, Content: content, ShowText: el.ShowText,
				})
				if ey+eh > maxBottomY {
					maxBottomY = ey + eh
				}

			case "qrcode":
				content, _ := expr.Interpolate(el.Value, env)
				ops = append(ops, layout.DrawOp{
					Kind: layout.OpQRCode, ZIndex: el.ZIndex,
					X: ex, Y: ey, W: ew, H: eh,
					Content: content, ECLevel: el.ECLevel,
				})
				if ey+eh > maxBottomY {
					maxBottomY = ey + eh
				}

			case "image":
				opVal := el.Opacity
				if opVal <= 0 {
					opVal = 1.0
				}
				ops = append(ops, layout.DrawOp{
					Kind: layout.OpImage, ZIndex: el.ZIndex,
					X: ex, Y: ey, W: ew, H: eh,
					AssetID: el.AssetID, DataURI: el.DataURI,
					Opacity: opVal, Fit: el.Fit,
				})
				if ey+eh > maxBottomY {
					maxBottomY = ey + eh
				}

			case "table":
				tOps, bottomY := renderFormTable(&el, tpl, dc, vars, p, maxRows, ex, ey, opts.Fonts, fontsUsedSet)
				ops = append(ops, tOps...)
				if bottomY > maxBottomY {
					maxBottomY = bottomY
				}
			}
		}

		var bg *layout.PageBg
		if tpl.Form.Background != nil && (tpl.Form.Background.AssetID != "" || tpl.Form.Background.DataURI != "") {
			b := tpl.Form.Background
			bw := b.WidthMm
			if bw <= 0 {
				bw = ps.WidthMm
			}
			bh := b.HeightMm
			if bh <= 0 {
				bh = ps.HeightMm
			}
			op := b.Opacity
			if op <= 0 {
				op = 0.45
			}
			bg = &layout.PageBg{
				AssetID:         b.AssetID,
				DataURI:         b.DataURI,
				Opacity:         op,
				PrintBackground: b.PrintBackground,
				XMm:             layout.Quantize(b.OffsetXMm),
				YMm:             layout.Quantize(b.OffsetYMm),
				WidthMm:         layout.Quantize(bw),
				HeightMm:        layout.Quantize(bh),
			}
		}

		pageH := ps.HeightMm
		if ps.Continuous {
			pageH = layout.Quantize(maxBottomY + ps.Margins.Bottom + 4)
			if pageH < 40 {
				pageH = 40
			}
		}

		pages = append(pages, layout.LayoutPage{
			PageNumber: pageNum,
			TotalPages: totalPages,
			WidthMm:    layout.Quantize(ps.WidthMm),
			HeightMm:   layout.Quantize(pageH),
			Background: bg,
			Ops:        ops,
		})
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
			TotalPages: len(pages),
		},
	}, nil
}

func renderFormTable(
	el *schema.FormElement,
	tpl *schema.Template,
	dc *grid.DataContext,
	baseVars map[string]expr.Value,
	pageIdx int,
	maxRows int,
	x, y float64,
	fonts *font.Registry,
	fontsUsed map[string]bool,
) ([]layout.DrawOp, float64) {
	var ops []layout.DrawOp
	rows := dc.Datasets[el.Dataset]
	rh := el.RowHeightMm
	if rh <= 0 {
		rh = 6.5
	}
	curY := y

	if el.ShowHeader {
		hh := el.HeaderHeightMm
		if hh <= 0 {
			hh = rh
		}
		hst := schema.ResolveStyle(tpl.Styles, "", el.HeaderStyle)
		if el.HeaderStyle == nil {
			hst.Bold = true
			hst.Align = "center"
			hst.BgColor = "#F1F5F9"
			hst.BorderBottom = &schema.BorderSide{Width: 0.25, Color: "#334155", Style: "solid"}
		}
		fontsUsed[hst.FontFamily] = true
		curX := x
		for _, col := range el.Columns {
			if hst.BgColor != "" {
				ops = append(ops, layout.DrawOp{Kind: layout.OpRect, ZIndex: el.ZIndex, X: curX, Y: curY, W: col.WidthMm, H: hh, FillColor: hst.BgColor})
			}
			if hst.BorderBottom != nil {
				ops = append(ops, layout.DrawOp{Kind: layout.OpLine, ZIndex: el.ZIndex + 1, X: curX, Y: curY + hh, X2: curX + col.WidthMm, Y2: curY + hh, StrokeColor: hst.BorderBottom.Color, StrokeWidth: hst.BorderBottom.Width, LineStyle: hst.BorderBottom.Style})
			}
			lines, eff, _ := font.WrapText(fonts, hst.FontFamily, col.Title, hst.FontSize, hst.LineHeight, col.WidthMm-1.6, hh-1, false, true, hst.Align, "middle")
			ops = append(ops, layout.DrawOp{
				Kind: layout.OpText, ZIndex: el.ZIndex + 2,
				X: layout.Quantize(curX + 0.8), Y: layout.Quantize(curY + 0.5), W: layout.Quantize(col.WidthMm - 1.6), H: layout.Quantize(hh - 1),
				FontFamily: hst.FontFamily, FontSizePt: eff, Bold: hst.Bold, Color: hst.Color, Align: hst.Align, Valign: "middle", Lines: lines,
			})
			curX += col.WidthMm
		}
		curY += hh
	}

	var slice []map[string]expr.Value
	if el.OverflowBehavior == "grow" || maxRows <= 0 {
		slice = rows
	} else {
		start := pageIdx * maxRows
		if start < len(rows) {
			end := start + maxRows
			if end > len(rows) {
				end = len(rows)
			}
			slice = rows[start:end]
		}
	}

	for ri, r := range slice {
		rowVars := make(map[string]expr.Value, len(baseVars)+len(r)+2)
		for k, v := range baseVars {
			rowVars[k] = v
		}
		for k, v := range r {
			rowVars[k] = v
		}
		rowVars["__row_num"] = expr.IntVal(int64(pageIdx*maxRows + ri + 1))
		rowEnv := &expr.Env{Vars: rowVars}

		curX := x
		for _, col := range el.Columns {
			st := schema.ResolveStyle(tpl.Styles, "", col.Style)
			fontsUsed[st.FontFamily] = true
			txt, _ := expr.Interpolate(col.Value, rowEnv)
			if st.Format != "" {
				txt = expr.FormatValue(expr.FromAny(txt), st.Format)
			}
			if st.BorderBottom != nil && st.BorderBottom.Width > 0 {
				ops = append(ops, layout.DrawOp{Kind: layout.OpLine, ZIndex: el.ZIndex + 1, X: curX, Y: curY + rh, X2: curX + col.WidthMm, Y2: curY + rh, StrokeColor: st.BorderBottom.Color, StrokeWidth: st.BorderBottom.Width, LineStyle: st.BorderBottom.Style})
			}
			lines, eff, _ := font.WrapText(fonts, st.FontFamily, txt, st.FontSize, st.LineHeight, col.WidthMm-1.2, rh-0.6, st.Wrap, st.ShrinkToFit, st.Align, st.Valign)
			ops = append(ops, layout.DrawOp{
				Kind: layout.OpText, ZIndex: el.ZIndex + 2,
				X: layout.Quantize(curX + 0.6), Y: layout.Quantize(curY + 0.3), W: layout.Quantize(col.WidthMm - 1.2), H: layout.Quantize(rh - 0.6),
				FontFamily: st.FontFamily, FontSizePt: eff, Bold: st.Bold, Color: st.Color, Align: st.Align, Valign: st.Valign, Lines: lines,
			})
			curX += col.WidthMm
		}
		curY += rh
	}

	return ops, curY
}
