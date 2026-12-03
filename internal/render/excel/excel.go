package excel

import (
	"bytes"
	"fmt"
	"strings"

	"github.com/xuri/excelize/v2"

	"github.com/inkgrid/inkgrid/internal/expr"
	"github.com/inkgrid/inkgrid/internal/grid"
	"github.com/inkgrid/inkgrid/pkg/schema"
)

// Render converts an ExpandedSheet directly into a native, editable .xlsx workbook (D03 §5.2).
func Render(sheet *grid.ExpandedSheet) ([]byte, error) {
	if sheet == nil {
		return nil, fmt.Errorf("inkgrid.render.empty_sheet: 无可导出表格")
	}
	f := excelize.NewFile()
	defer f.Close()

	sheetName := "报表"
	if sheet.Template != nil && sheet.Template.Name != "" {
		clean := sanitizeSheetName(sheet.Template.Name)
		if clean != "" {
			sheetName = clean
		}
	}
	f.SetSheetName("Sheet1", sheetName)

	// Column widths: mm -> approximate Excel character width (1 char ≈ 2.15mm)
	for c, wMm := range sheet.ColWidthsMm {
		colName, err := excelize.ColumnNumberToName(c + 1)
		if err == nil {
			chW := wMm / 2.05
			if chW < 4 {
				chW = 4
			}
			_ = f.SetColWidth(sheetName, colName, colName, chW)
		}
	}

	// Row heights: mm -> pt
	for r, row := range sheet.Rows {
		hPt := row.HeightMm * (72.0 / 25.4)
		if hPt < 14 {
			hPt = 14
		}
		_ = f.SetRowHeight(sheetName, r+1, hPt)
	}

	// Style cache to stay well under Excel's 64K style table limit (crucial for 10K+ row exports!)
	styleCache := make(map[string]int, 64)
	getStyleID := func(st schema.ResolvedStyle) int {
		key := fmt.Sprintf("%s|%.1f|%v|%v|%s|%s|%s|%s|%v|%s|%v|%v|%v|%v",
			st.FontFamily, st.FontSize, st.Bold, st.Italic, st.Color, st.BgColor,
			st.Align, st.Valign, st.Wrap, st.Format,
			borderKey(st.BorderTop), borderKey(st.BorderRight), borderKey(st.BorderBottom), borderKey(st.BorderLeft),
		)
		if id, ok := styleCache[key]; ok {
			return id
		}
		est := &excelize.Style{
			Font: &excelize.Font{
				Family: st.FontFamily,
				Size:   st.FontSize,
				Bold:   st.Bold,
				Italic: st.Italic,
				Color:  strings.TrimPrefix(st.Color, "#"),
			},
			Alignment: &excelize.Alignment{
				Horizontal: mapAlign(st.Align),
				Vertical:   mapValign(st.Valign),
				WrapText:   st.Wrap,
			},
		}
		if st.BgColor != "" {
			est.Fill = excelize.Fill{
				Type:    "pattern",
				Pattern: 1,
				Color:   []string{strings.TrimPrefix(st.BgColor, "#")},
			}
		}
		var borders []excelize.Border
		addB := func(side string, b *schema.BorderSide) {
			if b != nil && b.Width > 0 {
				styleIdx := 1 // thin
				if b.Style == "dashed" {
					styleIdx = 3
				} else if b.Width >= 0.5 {
					styleIdx = 2 // medium
				}
				borders = append(borders, excelize.Border{
					Type:  side,
					Color: strings.TrimPrefix(b.Color, "#"),
					Style: styleIdx,
				})
			}
		}
		addB("top", st.BorderTop)
		addB("right", st.BorderRight)
		addB("bottom", st.BorderBottom)
		addB("left", st.BorderLeft)
		est.Border = borders
		if st.Format != "" {
			est.CustomNumFmt = &st.Format
		}
		id, err := f.NewStyle(est)
		if err != nil {
			return 0
		}
		styleCache[key] = id
		return id
	}

	for _, c := range sheet.Cells {
		startRef, err := excelize.CoordinatesToCellName(c.Col+1, c.Row+1)
		if err != nil {
			continue
		}
		// Write typed numeric value when Decimal so users can keep calculating in Excel!
		switch c.Kind {
		case schema.CellDiagonal:
			if c.Diagonal != nil {
				_ = f.SetCellValue(sheetName, startRef, strings.Join(c.Diagonal.Titles, " / "))
			}
		default:
			if c.Value.Kind == expr.KindDecimal {
				f64, _ := c.Value.Dec.Float64()
				_ = f.SetCellValue(sheetName, startRef, f64)
			} else if c.DisplayText != "" {
				_ = f.SetCellValue(sheetName, startRef, c.DisplayText)
			}
		}

		sid := getStyleID(c.Style)
		if c.RowSpan > 1 || c.ColSpan > 1 {
			endRef, err := excelize.CoordinatesToCellName(c.Col+c.ColSpan, c.Row+c.RowSpan)
			if err == nil {
				_ = f.MergeCell(sheetName, startRef, endRef)
				if sid > 0 {
					_ = f.SetCellStyle(sheetName, startRef, endRef, sid)
				}
			}
		} else if sid > 0 {
			_ = f.SetCellStyle(sheetName, startRef, startRef, sid)
		}
	}

	// Set PrintTitles for pageHeader rows
	firstPH, lastPH := -1, -1
	for r, row := range sheet.Rows {
		if row.Band == schema.BandPageHeader {
			if firstPH < 0 {
				firstPH = r + 1
			}
			lastPH = r + 1
		}
	}
	if firstPH > 0 {
		_ = f.SetDefinedName(&excelize.DefinedName{
			Name:     "_xlnm.Print_Titles",
			RefersTo: fmt.Sprintf("'%s'!$%d:$%d", sheetName, firstPH, lastPH),
			Scope:    sheetName,
		})
	}

	var buf bytes.Buffer
	if err := f.Write(&buf); err != nil {
		return nil, fmt.Errorf("inkgrid.render.excel_write_failed: %w", err)
	}
	return buf.Bytes(), nil
}

func borderKey(b *schema.BorderSide) string {
	if b == nil {
		return ""
	}
	return fmt.Sprintf("%.2f:%s:%s", b.Width, b.Color, b.Style)
}

func mapAlign(a string) string {
	switch a {
	case "center", "right":
		return a
	default:
		return "left"
	}
}

func mapValign(v string) string {
	switch v {
	case "top":
		return "top"
	case "bottom":
		return "bottom"
	default:
		return "center"
	}
}

func sanitizeSheetName(name string) string {
	repl := strings.NewReplacer(":", "", "\\", "", "/", "", "?", "", "*", "", "[", "", "]", "")
	s := strings.TrimSpace(repl.Replace(name))
	r := []rune(s)
	if len(r) > 28 {
		s = string(r[:28])
	}
	return s
}
