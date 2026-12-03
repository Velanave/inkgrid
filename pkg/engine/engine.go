package engine

import (
	"fmt"
	"time"

	"github.com/inkgrid/inkgrid/internal/font"
	"github.com/inkgrid/inkgrid/internal/form"
	"github.com/inkgrid/inkgrid/internal/grid"
	"github.com/inkgrid/inkgrid/internal/paginator"
	"github.com/inkgrid/inkgrid/internal/render/excel"
	"github.com/inkgrid/inkgrid/internal/render/pdf"
	"github.com/inkgrid/inkgrid/internal/render/svg"
	"github.com/inkgrid/inkgrid/pkg/layout"
	"github.com/inkgrid/inkgrid/pkg/schema"
)

type RenderInput struct {
	Template        *schema.Template
	Params          map[string]any
	Datasets        map[string][]map[string]any
	PrintOffset     schema.OffsetMm
	PrintBackground *bool
	ResolveAsset    pdf.AssetResolver
	Fonts           *font.Registry
}

type RenderOutput struct {
	Document *layout.LayoutDocument
	Sheet    *grid.ExpandedSheet // populated in grid mode
}

// RenderLayout executes the full stateless pipeline -> LayoutDocument IR (R2).
func RenderLayout(in RenderInput) (*RenderOutput, error) {
	start := time.Now()
	if in.Template == nil {
		return nil, fmt.Errorf("inkgrid.schema.validation_failed: 模板不能为空")
	}
	if err := schema.Validate(in.Template); err != nil {
		return nil, err
	}
	fonts := in.Fonts
	if fonts == nil {
		fonts = font.Default()
	}
	dc := grid.NewDataContext(in.Params, in.Datasets)

	switch in.Template.Mode {
	case schema.ModeGrid:
		sheet, err := grid.Expand(in.Template, dc)
		if err != nil {
			return nil, err
		}
		doc, err := paginator.PaginateGrid(sheet, paginator.Options{
			PrintOffset: in.PrintOffset,
			Fonts:       fonts,
		})
		if err != nil {
			return nil, err
		}
		doc.Stats.DurationMs = time.Since(start).Milliseconds()
		return &RenderOutput{Document: doc, Sheet: sheet}, nil

	case schema.ModeForm:
		doc, err := form.RenderForm(in.Template, dc, form.Options{
			PrintOffset: in.PrintOffset,
			Fonts:       fonts,
		})
		if err != nil {
			return nil, err
		}
		doc.Stats.DurationMs = time.Since(start).Milliseconds()
		return &RenderOutput{Document: doc}, nil

	default:
		return nil, fmt.Errorf("inkgrid.schema.validation_failed: 不支持的模板模式 %q", in.Template.Mode)
	}
}

// RenderPDF renders a single template+data directly into a Pure-Go vector PDF.
func RenderPDF(in RenderInput) ([]byte, *layout.LayoutDocument, error) {
	out, err := RenderLayout(in)
	if err != nil {
		return nil, nil, err
	}
	b, err := pdf.Render(out.Document, pdf.Options{
		Fonts:           in.Fonts,
		ResolveAsset:    in.ResolveAsset,
		PrintBackground: in.PrintBackground,
	})
	return b, out.Document, err
}

// RenderBatchPDF renders multiple business records into a single merged vector PDF sharing one CJK font subset.
func RenderBatchPDF(tpl *schema.Template, items []RenderInput, resolveAsset pdf.AssetResolver, fonts *font.Registry) ([]byte, int, error) {
	docs := make([]*layout.LayoutDocument, 0, len(items))
	totalPages := 0
	for _, it := range items {
		it.Template = tpl
		it.ResolveAsset = resolveAsset
		it.Fonts = fonts
		out, err := RenderLayout(it)
		if err != nil {
			return nil, 0, err
		}
		docs = append(docs, out.Document)
		totalPages += len(out.Document.Pages)
	}
	b, err := pdf.RenderBatch(docs, pdf.Options{
		Fonts:        fonts,
		ResolveAsset: resolveAsset,
	})
	return b, totalPages, err
}

// RenderExcel exports a Grid template directly into a native .xlsx workbook.
func RenderExcel(in RenderInput) ([]byte, error) {
	out, err := RenderLayout(in)
	if err != nil {
		return nil, err
	}
	if out.Sheet == nil {
		return nil, fmt.Errorf("inkgrid.render.unsupported_format: 套打(form)模式请导出 PDF 或 SVG，Excel 导出仅适用于网格(grid)报表")
	}
	return excel.Render(out.Sheet)
}

// RenderSVG renders page 1 (or specified 1-indexed page) to standalone vector SVG.
func RenderSVG(in RenderInput, pageNum int) (string, error) {
	out, err := RenderLayout(in)
	if err != nil {
		return "", err
	}
	if len(out.Document.Pages) == 0 {
		return "", fmt.Errorf("inkgrid.render.empty_document: 无页面输出")
	}
	idx := pageNum - 1
	if idx < 0 || idx >= len(out.Document.Pages) {
		idx = 0
	}
	return svg.RenderPage(&out.Document.Pages[idx]), nil
}
