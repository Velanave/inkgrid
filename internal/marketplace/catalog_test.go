package marketplace

import (
	"bytes"
	"testing"

	"github.com/inkgrid/inkgrid/pkg/engine"
	"github.com/inkgrid/inkgrid/pkg/schema"
)

func TestAll39MarketplaceTemplatesValidateAndRenderPDF(t *testing.T) {
	items := All()
	if len(items) < 35 {
		t.Fatalf("expected >= 35 marketplace templates, got %d", len(items))
	}
	for _, it := range items {
		if err := schema.Validate(it.Template); err != nil {
			t.Fatalf("marketplace template %s (%s) failed Validate: %v", it.ID, it.Name, err)
		}
		pdfBytes, doc, err := engine.RenderPDF(engine.RenderInput{Template: it.Template})
		if err != nil {
			t.Fatalf("marketplace template %s (%s) failed RenderPDF: %v", it.ID, it.Name, err)
		}
		if !bytes.HasPrefix(pdfBytes, []byte("%PDF-")) || len(doc.Pages) == 0 {
			t.Fatalf("marketplace template %s produced invalid PDF", it.ID)
		}
		if it.Mode == schema.ModeGrid {
			if _, err := engine.RenderExcel(engine.RenderInput{Template: it.Template}); err != nil {
				t.Fatalf("marketplace grid template %s failed RenderExcel: %v", it.ID, err)
			}
		}
	}
	t.Logf("ALL %d marketplace templates validated & rendered to Vector PDF (+ Excel for grid)!", len(items))
}
