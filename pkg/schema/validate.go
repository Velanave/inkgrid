package schema

import (
	"fmt"
	"strings"
)

type FieldIssue struct {
	Path    string `json:"path"`
	Message string `json:"message"`
}

type ValidationError struct {
	Code    string       `json:"code"`
	Message string       `json:"message"`
	Issues  []FieldIssue `json:"issues,omitempty"`
}

func (e *ValidationError) Error() string {
	if len(e.Issues) == 0 {
		return fmt.Sprintf("%s: %s", e.Code, e.Message)
	}
	var sb strings.Builder
	sb.WriteString(e.Code)
	sb.WriteString(": ")
	sb.WriteString(e.Message)
	for _, is := range e.Issues {
		sb.WriteString(fmt.Sprintf(" [%s: %s]", is.Path, is.Message))
	}
	return sb.String()
}

// Validate enforces all D01 structural, geometric, and reference invariants.
func Validate(t *Template) error {
	if t == nil {
		return &ValidationError{Code: "inkgrid.schema.validation_failed", Message: "模板不能为空"}
	}
	t.Normalize()
	var issues []FieldIssue

	if t.SchemaVersion != CurrentSchemaVersion {
		issues = append(issues, FieldIssue{
			Path:    "$.schemaVersion",
			Message: fmt.Sprintf("不支持的 schemaVersion %q，当前仅支持 %q", t.SchemaVersion, CurrentSchemaVersion),
		})
	}
	if t.Mode != ModeGrid && t.Mode != ModeForm {
		issues = append(issues, FieldIssue{
			Path:    "$.mode",
			Message: fmt.Sprintf("mode 必须为 grid 或 form，收到 %q", t.Mode),
		})
	}

	// Page setup validation
	ps := t.PageSetup
	if ps.WidthMm < 10 || ps.WidthMm > 2000 {
		issues = append(issues, FieldIssue{Path: "$.pageSetup.widthMm", Message: "纸张宽度必须在 10mm - 2000mm 之间"})
	}
	if ps.HeightMm < 10 || ps.HeightMm > 2000 {
		issues = append(issues, FieldIssue{Path: "$.pageSetup.heightMm", Message: "纸张高度必须在 10mm - 2000mm 之间"})
	}
	if ps.Margins.Left+ps.Margins.Right >= ps.WidthMm {
		issues = append(issues, FieldIssue{Path: "$.pageSetup.margins", Message: "左右边距之和不得超过纸张宽度"})
	}
	if !ps.Continuous && ps.Margins.Top+ps.Margins.Bottom >= ps.HeightMm {
		issues = append(issues, FieldIssue{Path: "$.pageSetup.margins", Message: "上下边距之和不得超过纸张高度"})
	}

	switch t.Mode {
	case ModeGrid:
		if t.Grid == nil {
			issues = append(issues, FieldIssue{Path: "$.grid", Message: "grid 模式下 $.grid 不能为空"})
		} else {
			issues = append(issues, validateGrid(t.Grid)...)
		}
	case ModeForm:
		if t.Form == nil {
			issues = append(issues, FieldIssue{Path: "$.form", Message: "form 模式下 $.form 不能为空"})
		} else {
			issues = append(issues, validateForm(t.Form)...)
		}
	}

	if len(issues) > 0 {
		return &ValidationError{
			Code:    "inkgrid.schema.validation_failed",
			Message: fmt.Sprintf("模板校验发现 %d 处问题", len(issues)),
			Issues:  issues,
		}
	}
	return nil
}

func validateGrid(g *GridDef) []FieldIssue {
	var issues []FieldIssue
	if len(g.Columns) == 0 {
		issues = append(issues, FieldIssue{Path: "$.grid.columns", Message: "至少需要 1 列"})
	}
	if len(g.Rows) == 0 {
		issues = append(issues, FieldIssue{Path: "$.grid.rows", Message: "至少需要 1 行"})
	}
	if len(g.Columns) == 0 || len(g.Rows) == 0 {
		return issues
	}

	occupied := make(map[[2]int]string)
	for i, c := range g.Cells {
		p := fmt.Sprintf("$.grid.cells[%d]", i)
		if c.Row < 0 || c.Col < 0 || c.Row+c.RowSpan > len(g.Rows) || c.Col+c.ColSpan > len(g.Columns) {
			issues = append(issues, FieldIssue{
				Path:    p,
				Message: fmt.Sprintf("单元格 (%d,%d) span(%d,%d) 越界（表大小 %dx%d）", c.Row, c.Col, c.RowSpan, c.ColSpan, len(g.Rows), len(g.Columns)),
			})
			continue
		}
		coord := CoordToA1(c.Row, c.Col)
		for rr := c.Row; rr < c.Row+c.RowSpan; rr++ {
			for cc := c.Col; cc < c.Col+c.ColSpan; cc++ {
				key := [2]int{rr, cc}
				if prev, exists := occupied[key]; exists {
					issues = append(issues, FieldIssue{
						Path:    p,
						Message: fmt.Sprintf("单元格 %s 与 %s 合并区域重叠于 (%d,%d)", coord, prev, rr, cc),
					})
				} else {
					occupied[key] = coord
				}
			}
		}
		if c.LeftParent != "auto" && c.LeftParent != "none" {
			pr, pc, ok := ParseA1(c.LeftParent)
			if !ok || pr >= len(g.Rows) || pc >= len(g.Columns) {
				issues = append(issues, FieldIssue{Path: p + ".leftParent", Message: fmt.Sprintf("无效左父格引用 %q", c.LeftParent)})
			}
		}
		if c.TopParent != "auto" && c.TopParent != "none" {
			pr, pc, ok := ParseA1(c.TopParent)
			if !ok || pr >= len(g.Rows) || pc >= len(g.Columns) {
				issues = append(issues, FieldIssue{Path: p + ".topParent", Message: fmt.Sprintf("无效上父格引用 %q", c.TopParent)})
			}
		}
		if c.Kind == CellDiagonal && (c.Diagonal == nil || len(c.Diagonal.Titles) < 2 || len(c.Diagonal.Titles) > 3) {
			issues = append(issues, FieldIssue{Path: p + ".diagonal", Message: "斜线表头 titles 必须为 2 或 3 项"})
		}
		if c.Kind == CellField && (c.Binding == nil || c.Binding.Dataset == "" || c.Binding.Field == "") {
			issues = append(issues, FieldIssue{Path: p + ".binding", Message: "field 单元格必须指定 dataset 与 field"})
		}
	}
	return issues
}

func validateForm(f *FormDef) []FieldIssue {
	var issues []FieldIssue
	seen := make(map[string]bool)
	for i, el := range f.Elements {
		p := fmt.Sprintf("$.form.elements[%d]", i)
		if el.ID == "" {
			issues = append(issues, FieldIssue{Path: p + ".id", Message: "元素 id 不能为空"})
		} else if seen[el.ID] {
			issues = append(issues, FieldIssue{Path: p + ".id", Message: fmt.Sprintf("重复的元素 id %q", el.ID)})
		} else {
			seen[el.ID] = true
		}
		switch el.Kind {
		case "text", "line", "rect", "barcode", "qrcode", "image", "table":
		default:
			issues = append(issues, FieldIssue{Path: p + ".kind", Message: fmt.Sprintf("不支持的套打元素类型 %q", el.Kind)})
		}
		if el.Kind == "table" && len(el.Columns) == 0 {
			issues = append(issues, FieldIssue{Path: p + ".columns", Message: "内联子表至少需要 1 列"})
		}
	}
	return issues
}
