package server

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"strings"
	"time"

	"github.com/inkgrid/inkgrid/internal/ai"
	"github.com/inkgrid/inkgrid/internal/datasource"
	"github.com/inkgrid/inkgrid/internal/font"
	"github.com/inkgrid/inkgrid/internal/marketplace"
	"github.com/inkgrid/inkgrid/internal/seed"
	"github.com/inkgrid/inkgrid/internal/store"
	"github.com/inkgrid/inkgrid/pkg/engine"
	"github.com/inkgrid/inkgrid/pkg/plugin"
	"github.com/inkgrid/inkgrid/pkg/schema"
)

const Version = "0.1.0"

type Server struct {
	Store       *store.Store
	Datasources *datasource.Manager
	Fonts       *font.Registry
	WebFS       fs.FS // optional embedded frontend SPA
	Exporters   map[string]plugin.Exporter
	Hooks       []plugin.RenderHook
	SaaSMode    bool // when true (--saas / INKGRID_SAAS_MODE=true), enforce multi-tenant auth & cloud sandbox
	limiter     *rpmLimiter
	mux         *http.ServeMux
}

func New(st *store.Store, webFS fs.FS) *Server {
	s := &Server{
		Store:       st,
		Datasources: datasource.NewManager(),
		Fonts:       font.Default(),
		WebFS:       webFS,
		Exporters:   make(map[string]plugin.Exporter),
		limiter:     newRPMLimiter(),
		mux:         http.NewServeMux(),
	}
	s.routes()
	return s
}

func (s *Server) Handler() http.Handler {
	return withCORS(s.withSaaS(s.mux))
}

func (s *Server) routes() {
	s.mux.HandleFunc("GET /api/v1/health", s.handleHealth)
	s.mux.HandleFunc("GET /api/v1/fonts/{name}", s.handleFont)

	// Templates
	s.mux.HandleFunc("GET /api/v1/templates", s.handleListTemplates)
	s.mux.HandleFunc("POST /api/v1/templates", s.handleCreateTemplate)
	s.mux.HandleFunc("GET /api/v1/templates/{id}", s.handleGetTemplate)
	s.mux.HandleFunc("PUT /api/v1/templates/{id}", s.handleUpdateTemplate)
	s.mux.HandleFunc("DELETE /api/v1/templates/{id}", s.handleDeleteTemplate)
	s.mux.HandleFunc("GET /api/v1/templates/{id}/versions", s.handleListVersions)
	s.mux.HandleFunc("POST /api/v1/templates/{id}/versions/{ver}/restore", s.handleRestoreVersion)

	// Rendering (Template / Inline Stateless / Batch Merge / Excel-CSV Batch)
	s.mux.HandleFunc("POST /api/v1/templates/{id}/render", s.handleRenderTemplate)
	s.mux.HandleFunc("POST /api/v1/templates/{id}/render/batch", s.handleRenderBatch)
	s.mux.HandleFunc("GET /api/v1/templates/{id}/sample.csv", s.handleTemplateSampleCSV)
	s.mux.HandleFunc("POST /api/v1/templates/{id}/excel-batch/preview", s.handleExcelBatchPreview)
	s.mux.HandleFunc("POST /api/v1/templates/{id}/render/excel-batch", s.handleRenderExcelBatch)
	s.mux.HandleFunc("POST /api/v1/render/inline", s.handleRenderInline)

	// SaaS Multi-Tenant Auth, Workspaces, Plans, API Keys & Usage Metering
	s.mux.HandleFunc("POST /api/v1/auth/register", s.handleAuthRegister)
	s.mux.HandleFunc("POST /api/v1/auth/login", s.handleAuthLogin)
	s.mux.HandleFunc("GET /api/v1/saas/plans", s.handleSaaSPlans)
	s.mux.HandleFunc("GET /api/v1/saas/overview", s.handleSaaSOverview)
	s.mux.HandleFunc("POST /api/v1/saas/workspaces", s.handleCreateWorkspace)
	s.mux.HandleFunc("POST /api/v1/saas/plan", s.handleUpdateWorkspacePlan)
	s.mux.HandleFunc("GET /api/v1/saas/api-keys", s.handleListAPIKeys)
	s.mux.HandleFunc("POST /api/v1/saas/api-keys", s.handleCreateAPIKey)
	s.mux.HandleFunc("DELETE /api/v1/saas/api-keys/{id}", s.handleRevokeAPIKey)

	// Datasources
	s.mux.HandleFunc("GET /api/v1/datasources", s.handleListDatasources)
	s.mux.HandleFunc("POST /api/v1/datasources", s.handleSaveDatasource)
	s.mux.HandleFunc("PUT /api/v1/datasources/{id}", s.handleSaveDatasource)
	s.mux.HandleFunc("DELETE /api/v1/datasources/{id}", s.handleDeleteDatasource)
	s.mux.HandleFunc("POST /api/v1/datasources/{id}/test", s.handleTestDatasource)
	s.mux.HandleFunc("POST /api/v1/datasources/{id}/introspect", s.handleIntrospectDatasource)
	s.mux.HandleFunc("POST /api/v1/datasources/{id}/preview", s.handlePreviewDatasource)

	// Assets (background scans, logos, red seals, custom fonts)
	s.mux.HandleFunc("GET /api/v1/assets", s.handleListAssets)
	s.mux.HandleFunc("POST /api/v1/assets", s.handleUploadAsset)
	s.mux.HandleFunc("GET /api/v1/assets/{id}", s.handleGetAsset)

	// AI Copilot & Multi-Step Agent
	s.mux.HandleFunc("POST /api/v1/ai/generate", s.handleAIGenerate)
	s.mux.HandleFunc("POST /api/v1/ai/formula", s.handleAIFormula)
	s.mux.HandleFunc("POST /api/v1/ai/agent", s.handleAIAgent)

	// Template Marketplace (39+ industry templates + cached live SVG thumbnails)
	s.mux.HandleFunc("GET /api/v1/marketplace", s.handleListMarketplace)
	s.mux.HandleFunc("GET /api/v1/marketplace/{id}/preview.svg", s.handleMarketplacePreviewSVG)
	s.mux.HandleFunc("GET /api/v1/marketplace/{id}/preview.pdf", s.handleMarketplacePreviewPDF)
	s.mux.HandleFunc("POST /api/v1/marketplace/{id}/install", s.handleMarketplaceInstall)

	// Utilities (Transparent Red Seal Generator)
	s.mux.HandleFunc("POST /api/v1/tools/seal", s.handleGenerateSeal)

	// Embed Short-Lived Token
	s.mux.HandleFunc("POST /api/v1/embed/token", s.handleIssueEmbedToken)

	// Static SPA fallback
	if s.WebFS != nil {
		fileServer := http.FileServer(http.FS(s.WebFS))
		s.mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
			if strings.HasPrefix(r.URL.Path, "/api/") {
				writeError(w, http.StatusNotFound, "inkgrid.http.not_found", "API 路径不存在", nil)
				return
			}
			p := strings.TrimPrefix(r.URL.Path, "/")
			if p == "" {
				p = "index.html"
			}
			if _, err := fs.Stat(s.WebFS, p); err == nil {
				fileServer.ServeHTTP(w, r)
				return
			}
			// SPA fallback to index.html
			if idx, err := fs.ReadFile(s.WebFS, "index.html"); err == nil {
				w.Header().Set("Content-Type", "text/html; charset=utf-8")
				_, _ = w.Write(idx)
				return
			}
			http.NotFound(w, r)
		})
	}
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"status":   "ok",
		"product":  "InkGrid",
		"version":  Version,
		"saasMode": s.SaaSMode,
		"fonts":    s.Fonts.List(),
		"modes":    []string{"grid", "form"},
		"formats":  []string{"ir", "pdf", "xlsx", "svg"},
	})
}

func (s *Server) handleFont(w http.ResponseWriter, r *http.Request) {
	name := strings.TrimSuffix(r.PathValue("name"), ".ttf")
	fe := s.Fonts.Get(name)
	if fe == nil || len(fe.Data) == 0 {
		writeError(w, http.StatusNotFound, "inkgrid.render.font_not_found", "字体不存在", nil)
		return
	}
	w.Header().Set("Content-Type", "font/ttf")
	w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	_, _ = w.Write(fe.Data)
}

func (s *Server) handleListTemplates(w http.ResponseWriter, r *http.Request) {
	mode := r.URL.Query().Get("mode")
	list, err := s.Store.ListTemplatesForWorkspace(s.currentWorkspaceID(r.Context()), mode)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "inkgrid.store.query_failed", err.Error(), nil)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": list})
}

func (s *Server) handleCreateTemplate(w http.ResponseWriter, r *http.Request) {
	if err := s.checkTemplateQuota(r.Context()); err != nil {
		writeError(w, http.StatusPaymentRequired, "inkgrid.saas.template_quota_exceeded", err.Error(), nil)
		return
	}
	raw, err := io.ReadAll(io.LimitReader(r.Body, 10<<20))
	if err != nil {
		writeError(w, http.StatusBadRequest, "inkgrid.http.bad_request", err.Error(), nil)
		return
	}
	tpl, err := schema.Parse(raw)
	if err != nil {
		writeSchemaErr(w, err)
		return
	}
	if err := schema.Validate(tpl); err != nil {
		writeSchemaErr(w, err)
		return
	}
	rec, err := s.Store.SaveTemplateForWorkspace(s.currentWorkspaceID(r.Context()), "", tpl, false)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "inkgrid.store.save_failed", err.Error(), nil)
		return
	}
	writeJSON(w, http.StatusCreated, rec)
}

func (s *Server) handleGetTemplate(w http.ResponseWriter, r *http.Request) {
	rec, err := s.Store.GetTemplateForWorkspace(s.currentWorkspaceID(r.Context()), r.PathValue("id"))
	if err != nil {
		writeError(w, http.StatusNotFound, "inkgrid.store.not_found", "模板不存在", nil)
		return
	}
	writeJSON(w, http.StatusOK, rec)
}

func (s *Server) handleUpdateTemplate(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	raw, err := io.ReadAll(io.LimitReader(r.Body, 10<<20))
	if err != nil {
		writeError(w, http.StatusBadRequest, "inkgrid.http.bad_request", err.Error(), nil)
		return
	}
	tpl, err := schema.Parse(raw)
	if err != nil {
		writeSchemaErr(w, err)
		return
	}
	if err := schema.Validate(tpl); err != nil {
		writeSchemaErr(w, err)
		return
	}
	rec, err := s.Store.SaveTemplateForWorkspace(s.currentWorkspaceID(r.Context()), id, tpl, false)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "inkgrid.store.save_failed", err.Error(), nil)
		return
	}
	writeJSON(w, http.StatusOK, rec)
}

func (s *Server) handleDeleteTemplate(w http.ResponseWriter, r *http.Request) {
	if err := s.Store.DeleteTemplateForWorkspace(s.currentWorkspaceID(r.Context()), r.PathValue("id")); err != nil {
		writeError(w, http.StatusInternalServerError, "inkgrid.store.delete_failed", err.Error(), nil)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"deleted": true})
}

func (s *Server) handleListVersions(w http.ResponseWriter, r *http.Request) {
	list, err := s.Store.ListTemplateVersions(r.PathValue("id"))
	if err != nil {
		writeError(w, http.StatusInternalServerError, "inkgrid.store.query_failed", err.Error(), nil)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": list})
}

func (s *Server) handleRestoreVersion(w http.ResponseWriter, r *http.Request) {
	var ver int
	_, _ = fmt.Sscanf(r.PathValue("ver"), "%d", &ver)
	rec, err := s.Store.RestoreTemplateVersion(r.PathValue("id"), ver)
	if err != nil {
		writeError(w, http.StatusBadRequest, "inkgrid.store.restore_failed", err.Error(), nil)
		return
	}
	writeJSON(w, http.StatusOK, rec)
}

func (s *Server) handleListMarketplace(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	items, cats := marketplace.List(q.Get("category"), q.Get("mode"), q.Get("tag"), q.Get("q"))
	writeJSON(w, http.StatusOK, map[string]any{
		"items":      items,
		"categories": cats,
		"total":      len(marketplace.All()),
	})
}

func (s *Server) handleMarketplacePreviewSVG(w http.ResponseWriter, r *http.Request) {
	svgStr, err := marketplace.PreviewSVG(r.PathValue("id"))
	if err != nil || svgStr == "" {
		writeError(w, http.StatusNotFound, "inkgrid.marketplace.not_found", "市场模板不存在", nil)
		return
	}
	w.Header().Set("Content-Type", "image/svg+xml; charset=utf-8")
	w.Header().Set("Cache-Control", "public, max-age=3600")
	_, _ = w.Write([]byte(svgStr))
}

func (s *Server) handleMarketplacePreviewPDF(w http.ResponseWriter, r *http.Request) {
	it, ok := marketplace.Get(r.PathValue("id"))
	if !ok {
		writeError(w, http.StatusNotFound, "inkgrid.marketplace.not_found", "市场模板不存在", nil)
		return
	}
	pdfBytes, _, err := engine.RenderPDF(engine.RenderInput{
		Template:     it.Template,
		ResolveAsset: s.Store.GetAsset,
		Fonts:        s.Fonts,
	})
	if err != nil {
		writeEngineErr(w, err)
		return
	}
	w.Header().Set("Content-Type", "application/pdf")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`inline; filename="%s.pdf"`, sanitizeFilename(it.Name)))
	_, _ = w.Write(pdfBytes)
}

func (s *Server) handleMarketplaceInstall(w http.ResponseWriter, r *http.Request) {
	if err := s.checkTemplateQuota(r.Context()); err != nil {
		writeError(w, http.StatusPaymentRequired, "inkgrid.saas.template_quota_exceeded", err.Error(), nil)
		return
	}
	it, ok := marketplace.Get(r.PathValue("id"))
	if !ok {
		writeError(w, http.StatusNotFound, "inkgrid.marketplace.not_found", "市场模板不存在", nil)
		return
	}
	rec, err := s.Store.SaveTemplateForWorkspace(s.currentWorkspaceID(r.Context()), "", it.Template, false)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "inkgrid.store.save_failed", err.Error(), nil)
		return
	}
	writeJSON(w, http.StatusCreated, rec)
}

func (s *Server) handleGenerateSeal(w http.ResponseWriter, r *http.Request) {
	raw, dataURI := seed.GenerateRedSealPNG(240)
	rec, err := s.Store.PutAsset("", "electronic-red-seal.png", "image/png", raw)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "inkgrid.store.save_failed", err.Error(), nil)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"assetId": rec.ID, "dataUri": dataURI})
}

func (s *Server) handleAIAgent(w http.ResponseWriter, r *http.Request) {
	if err := s.checkAIQuota(r.Context()); err != nil {
		writeError(w, http.StatusPaymentRequired, "inkgrid.saas.ai_quota_exceeded", err.Error(), nil)
		return
	}
	var req ai.AgentRequest
	if err := decodeJSONNumber(r.Body, &req); err != nil {
		writeError(w, http.StatusBadRequest, "inkgrid.http.invalid_json", err.Error(), nil)
		return
	}
	s.Store.IncrementUsage(s.currentWorkspaceID(r.Context()), 0, 0, 1, 0)
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	flusher, _ := w.(http.Flusher)

	ai.RunAgent(r.Context(), ai.AgentDeps{Store: s.Store, Datasources: s.Datasources}, req, func(ev ai.AgentEvent) {
		b, _ := json.Marshal(ev)
		fmt.Fprintf(w, "event: %s\ndata: %s\n\n", ev.Type, string(b))
		if flusher != nil {
			flusher.Flush()
		}
	})
}

type renderPayload struct {
	Format          string                      `json:"format"` // ir | pdf | xlsx | svg
	Page            int                         `json:"page,omitempty"`
	Params          map[string]any              `json:"params,omitempty"`
	Datasets        map[string]any              `json:"datasets,omitempty"` // accepts []object or single object!
	PrintOffset     schema.OffsetMm             `json:"printOffset,omitempty"`
	PrintBackground *bool                       `json:"printBackground,omitempty"`
	Template        *schema.Template            `json:"template,omitempty"` // for /render/inline
}

func (s *Server) handleRenderTemplate(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	rec, err := s.Store.GetTemplateForWorkspace(s.currentWorkspaceID(r.Context()), id)
	if err != nil {
		writeError(w, http.StatusNotFound, "inkgrid.store.not_found", "模板不存在", nil)
		return
	}
	tpl, err := schema.Parse(rec.Definition)
	if err != nil {
		writeSchemaErr(w, err)
		return
	}
	var p renderPayload
	if err := decodeJSONNumber(r.Body, &p); err != nil && err != io.EOF {
		writeError(w, http.StatusBadRequest, "inkgrid.http.invalid_json", err.Error(), nil)
		return
	}
	s.executeRender(w, r.Context(), id, tpl, p)
}

func (s *Server) handleRenderInline(w http.ResponseWriter, r *http.Request) {
	var p renderPayload
	if err := decodeJSONNumber(r.Body, &p); err != nil {
		writeError(w, http.StatusBadRequest, "inkgrid.http.invalid_json", err.Error(), nil)
		return
	}
	if p.Template == nil {
		writeError(w, http.StatusBadRequest, "inkgrid.schema.validation_failed", "inline 渲染必须在请求体提供 template", nil)
		return
	}
	p.Template.Normalize()
	if err := schema.Validate(p.Template); err != nil {
		writeSchemaErr(w, err)
		return
	}
	s.executeRender(w, r.Context(), "inline", p.Template, p)
}

func (s *Server) executeRender(w http.ResponseWriter, ctx context.Context, tplID string, tpl *schema.Template, p renderPayload) {
	format := strings.ToLower(strings.TrimSpace(p.Format))
	if format == "" {
		format = "ir"
	}
	wsID := s.currentWorkspaceID(ctx)
	// Enforce monthly quota on billable output formats (pdf / xlsx / svg)
	isMetered := format != "ir"
	if isMetered {
		if err := s.checkRenderQuota(ctx, 1); err != nil {
			writeError(w, http.StatusPaymentRequired, "inkgrid.saas.quota_exceeded", err.Error(), nil)
			return
		}
	}

	// Merge Push JSON datasets + Pull DataSource queries
	dsData, err := s.resolveDatasets(ctx, tpl, p.Params, p.Datasets)
	if err != nil {
		writeError(w, http.StatusBadRequest, "inkgrid.datasource.query_failed", err.Error(), nil)
		return
	}

	effectiveTpl := applySaaSPlanWatermark(ctx, tpl)
	in := engine.RenderInput{
		Template:        effectiveTpl,
		Params:          p.Params,
		Datasets:        dsData,
		PrintOffset:     p.PrintOffset,
		PrintBackground: p.PrintBackground,
		ResolveAsset:    s.Store.GetAsset,
		Fonts:           s.Fonts,
	}

	start := time.Now()
	switch format {
	case "ir":
		out, err := engine.RenderLayout(in)
		s.Store.RecordAuditForWorkspace(wsID, tplID, "ir", pageCount(out), time.Since(start).Milliseconds(), err)
		if err != nil {
			writeEngineErr(w, err)
			return
		}
		writeJSON(w, http.StatusOK, out.Document)

	case "pdf":
		pdfBytes, doc, err := engine.RenderPDF(in)
		pages := 0
		if doc != nil {
			pages = len(doc.Pages)
		}
		s.Store.RecordAuditForWorkspace(wsID, tplID, "pdf", pages, time.Since(start).Milliseconds(), err)
		if err != nil {
			writeEngineErr(w, err)
			return
		}
		s.Store.IncrementUsage(wsID, 1, pages, 0, 0)
		w.Header().Set("Content-Type", "application/pdf")
		w.Header().Set("Content-Disposition", fmt.Sprintf(`inline; filename="%s.pdf"`, sanitizeFilename(tpl.Name)))
		_, _ = w.Write(pdfBytes)

	case "xlsx", "excel":
		xlsxBytes, err := engine.RenderExcel(in)
		s.Store.RecordAuditForWorkspace(wsID, tplID, "xlsx", 1, time.Since(start).Milliseconds(), err)
		if err != nil {
			writeEngineErr(w, err)
			return
		}
		s.Store.IncrementUsage(wsID, 1, 1, 0, 0)
		w.Header().Set("Content-Type", "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet")
		w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s.xlsx"`, sanitizeFilename(tpl.Name)))
		_, _ = w.Write(xlsxBytes)

	case "svg":
		svgStr, err := engine.RenderSVG(in, p.Page)
		s.Store.RecordAuditForWorkspace(wsID, tplID, "svg", 1, time.Since(start).Milliseconds(), err)
		if err != nil {
			writeEngineErr(w, err)
			return
		}
		s.Store.IncrementUsage(wsID, 1, 1, 0, 0)
		w.Header().Set("Content-Type", "image/svg+xml; charset=utf-8")
		_, _ = w.Write([]byte(svgStr))

	default:
		if exp, ok := s.Exporters[format]; ok {
			out, err := engine.RenderLayout(in)
			if err != nil {
				writeEngineErr(w, err)
				return
			}
			b, err := exp.Export(ctx, out.Document, plugin.ExportOptions{})
			if err != nil {
				writeEngineErr(w, err)
				return
			}
			w.Header().Set("Content-Type", exp.ContentType())
			_, _ = w.Write(b)
			return
		}
		writeError(w, http.StatusBadRequest, "inkgrid.render.unsupported_format", "不支持的输出格式: "+format, nil)
	}
}

func (s *Server) handleRenderBatch(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	ws := tenantFromCtx(ctx).Workspace
	id := r.PathValue("id")
	rec, err := s.Store.GetTemplateForWorkspace(ws.ID, id)
	if err != nil {
		writeError(w, http.StatusNotFound, "inkgrid.store.not_found", "模板不存在", nil)
		return
	}
	tpl, err := schema.Parse(rec.Definition)
	if err != nil {
		writeSchemaErr(w, err)
		return
	}
	var req struct {
		Items       []renderPayload `json:"items"`
		PrintOffset schema.OffsetMm `json:"printOffset,omitempty"`
	}
	if err := decodeJSONNumber(r.Body, &req); err != nil {
		writeError(w, http.StatusBadRequest, "inkgrid.http.invalid_json", err.Error(), nil)
		return
	}
	if len(req.Items) == 0 {
		writeError(w, http.StatusBadRequest, "inkgrid.render.empty_batch", "批量合单渲染 items 不能为空", nil)
		return
	}
	if ws.MaxBatchSize > 0 && len(req.Items) > ws.MaxBatchSize {
		writeError(w, http.StatusPaymentRequired, "inkgrid.saas.batch_limit_exceeded",
			fmt.Sprintf("当前套餐单次批量合单上限为 %d 份，请升级套餐", ws.MaxBatchSize), nil)
		return
	}
	if err := s.checkRenderQuota(ctx, len(req.Items)); err != nil {
		writeError(w, http.StatusPaymentRequired, "inkgrid.saas.quota_exceeded", err.Error(), nil)
		return
	}
	inputs := make([]engine.RenderInput, 0, len(req.Items))
	for _, it := range req.Items {
		ds, err := s.resolveDatasets(ctx, tpl, it.Params, it.Datasets)
		if err != nil {
			writeError(w, http.StatusBadRequest, "inkgrid.datasource.query_failed", err.Error(), nil)
			return
		}
		off := it.PrintOffset
		if off.X == 0 && off.Y == 0 {
			off = req.PrintOffset
		}
		inputs = append(inputs, engine.RenderInput{
			Params:      it.Params,
			Datasets:    ds,
			PrintOffset: off,
		})
	}
	effectiveTpl := applySaaSPlanWatermark(ctx, tpl)
	start := time.Now()
	pdfBytes, pages, err := engine.RenderBatchPDF(effectiveTpl, inputs, s.Store.GetAsset, s.Fonts)
	s.Store.RecordAuditForWorkspace(ws.ID, id, "pdf_batch", pages, time.Since(start).Milliseconds(), err)
	if err != nil {
		writeEngineErr(w, err)
		return
	}
	s.Store.IncrementUsage(ws.ID, len(req.Items), pages, 0, 1)
	w.Header().Set("Content-Type", "application/pdf")
	w.Header().Set("X-InkGrid-Pages", fmt.Sprintf("%d", pages))
	_, _ = w.Write(pdfBytes)
}

func (s *Server) resolveDatasets(ctx context.Context, tpl *schema.Template, params map[string]any, pushRaw map[string]any) (map[string][]map[string]any, error) {
	out := make(map[string][]map[string]any)
	// 1. Accept any Push JSON datasets (supports both array of objects and single object!)
	for name, val := range pushRaw {
		switch x := val.(type) {
		case []any:
			rows := make([]map[string]any, 0, len(x))
			for _, item := range x {
				if m, ok := item.(map[string]any); ok {
					rows = append(rows, m)
				}
			}
			out[name] = rows
		case map[string]any:
			out[name] = []map[string]any{x}
		}
	}
	// 2. Execute Pull queries for datasets not overridden by Push JSON
	for _, ds := range tpl.Datasets {
		if _, already := out[ds.Name]; already {
			continue
		}
		if ds.Type == "push" || ds.DatasourceID == "" {
			continue
		}
		dsRec, err := s.Store.GetDatasource(ds.DatasourceID, false)
		if err != nil {
			// Fall back to sampleData if datasource not found in local preview
			continue
		}
		rows, err := s.Datasources.Query(ctx, datasource.Config{
			ID: dsRec.ID, Name: dsRec.Name, Type: dsRec.Type, Settings: dsRec.Settings,
		}, ds.Query, ds.JSONPath, params, datasource.DefaultMaxRows)
		if err != nil {
			return nil, fmt.Errorf("数据集 %s 查询失败: %w", ds.Name, err)
		}
		out[ds.Name] = rows
	}
	return out, nil
}

// Datasource Endpoints
func (s *Server) handleListDatasources(w http.ResponseWriter, r *http.Request) {
	list, err := s.Store.ListDatasourcesForWorkspace(s.currentWorkspaceID(r.Context()), true)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "inkgrid.store.query_failed", err.Error(), nil)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": list})
}

func (s *Server) handleSaveDatasource(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Name     string         `json:"name"`
		Type     string         `json:"type"`
		Settings map[string]any `json:"settings"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "inkgrid.http.invalid_json", err.Error(), nil)
		return
	}
	// Cloud SaaS sandbox: block local SQLite file paths on non-enterprise public cloud tenants
	if s.SaaSMode && strings.EqualFold(req.Type, "sqlite") && tenantFromCtx(r.Context()).Workspace.Plan != store.PlanEnterprise {
		writeError(w, http.StatusForbidden, "inkgrid.saas.sandbox_blocked", "公有云沙箱禁用本地 SQLite 文件数据源，请使用 Push JSON API、Excel 批量套打或升级私有化企业版", nil)
		return
	}
	rec, err := s.Store.SaveDatasourceForWorkspace(s.currentWorkspaceID(r.Context()), r.PathValue("id"), req.Name, req.Type, req.Settings)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "inkgrid.store.save_failed", err.Error(), nil)
		return
	}
	writeJSON(w, http.StatusOK, rec)
}

func (s *Server) handleDeleteDatasource(w http.ResponseWriter, r *http.Request) {
	if err := s.Store.DeleteDatasourceForWorkspace(s.currentWorkspaceID(r.Context()), r.PathValue("id")); err != nil {
		writeError(w, http.StatusInternalServerError, "inkgrid.store.delete_failed", err.Error(), nil)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"deleted": true})
}

func (s *Server) handleTestDatasource(w http.ResponseWriter, r *http.Request) {
	rec, err := s.Store.GetDatasource(r.PathValue("id"), false)
	if err != nil {
		writeError(w, http.StatusNotFound, "inkgrid.store.not_found", "数据源不存在", nil)
		return
	}
	if err := s.Datasources.Test(r.Context(), datasource.Config{ID: rec.ID, Name: rec.Name, Type: rec.Type, Settings: rec.Settings}); err != nil {
		writeError(w, http.StatusBadRequest, "inkgrid.datasource.connection_failed", err.Error(), nil)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleIntrospectDatasource(w http.ResponseWriter, r *http.Request) {
	rec, err := s.Store.GetDatasource(r.PathValue("id"), false)
	if err != nil {
		writeError(w, http.StatusNotFound, "inkgrid.store.not_found", "数据源不存在", nil)
		return
	}
	info, err := s.Datasources.Introspect(r.Context(), datasource.Config{ID: rec.ID, Name: rec.Name, Type: rec.Type, Settings: rec.Settings})
	if err != nil {
		writeError(w, http.StatusBadRequest, "inkgrid.datasource.query_failed", err.Error(), nil)
		return
	}
	writeJSON(w, http.StatusOK, info)
}

func (s *Server) handlePreviewDatasource(w http.ResponseWriter, r *http.Request) {
	rec, err := s.Store.GetDatasource(r.PathValue("id"), false)
	if err != nil {
		writeError(w, http.StatusNotFound, "inkgrid.store.not_found", "数据源不存在", nil)
		return
	}
	var req struct {
		Query    string         `json:"query"`
		JSONPath string         `json:"jsonPath"`
		Params   map[string]any `json:"params"`
	}
	_ = decodeJSONNumber(r.Body, &req)
	rows, err := s.Datasources.Query(r.Context(), datasource.Config{ID: rec.ID, Name: rec.Name, Type: rec.Type, Settings: rec.Settings}, req.Query, req.JSONPath, req.Params, 20)
	if err != nil {
		writeError(w, http.StatusBadRequest, "inkgrid.datasource.query_failed", err.Error(), nil)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"rows": rows, "count": len(rows)})
}

// Assets
func (s *Server) handleListAssets(w http.ResponseWriter, r *http.Request) {
	list, err := s.Store.ListAssets()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "inkgrid.store.query_failed", err.Error(), nil)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": list})
}

func (s *Server) handleUploadAsset(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseMultipartForm(16 << 20); err != nil {
		writeError(w, http.StatusBadRequest, "inkgrid.http.bad_request", "请使用 multipart/form-data 上传 file 字段", nil)
		return
	}
	file, hdr, err := r.FormFile("file")
	if err != nil {
		writeError(w, http.StatusBadRequest, "inkgrid.http.bad_request", "缺少 file 文件字段", nil)
		return
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, 16<<20))
	if err != nil {
		writeError(w, http.StatusBadRequest, "inkgrid.http.bad_request", err.Error(), nil)
		return
	}
	ct := hdr.Header.Get("Content-Type")
	if ct == "" {
		ct = http.DetectContentType(data)
	}
	rec, err := s.Store.PutAsset("", hdr.Filename, ct, data)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "inkgrid.store.save_failed", err.Error(), nil)
		return
	}
	// If user uploaded a custom TTF font, register it immediately into the font registry!
	if strings.HasSuffix(strings.ToLower(hdr.Filename), ".ttf") {
		fam := strings.TrimSuffix(hdr.Filename, ".ttf")
		_ = s.Fonts.RegisterBytes(fam, data, "")
	}
	writeJSON(w, http.StatusCreated, rec)
}

func (s *Server) handleGetAsset(w http.ResponseWriter, r *http.Request) {
	data, ct, err := s.Store.GetAsset(r.PathValue("id"))
	if err != nil {
		writeError(w, http.StatusNotFound, "inkgrid.render.asset_not_found", "资产不存在", nil)
		return
	}
	w.Header().Set("Content-Type", ct)
	w.Header().Set("Cache-Control", "public, max-age=86400")
	_, _ = w.Write(data)
}

// AI Copilot Endpoints (SSE + JSON)
func (s *Server) handleAIGenerate(w http.ResponseWriter, r *http.Request) {
	var req ai.GenerateRequest
	if err := decodeJSONNumber(r.Body, &req); err != nil {
		writeError(w, http.StatusBadRequest, "inkgrid.http.invalid_json", err.Error(), nil)
		return
	}

	wantsSSE := strings.Contains(r.Header.Get("Accept"), "text/event-stream")
	if !wantsSSE {
		res, err := ai.Generate(r.Context(), req, nil)
		if err != nil {
			writeError(w, http.StatusBadRequest, "inkgrid.ai.generate_failed", err.Error(), nil)
			return
		}
		writeJSON(w, http.StatusOK, res)
		return
	}

	flusher, ok := w.(http.Flusher)
	if !ok {
		res, err := ai.Generate(r.Context(), req, nil)
		if err != nil {
			writeError(w, http.StatusBadRequest, "inkgrid.ai.generate_failed", err.Error(), nil)
			return
		}
		writeJSON(w, http.StatusOK, res)
		return
	}

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")

	sendSSE := func(event string, payload any) {
		b, _ := json.Marshal(payload)
		fmt.Fprintf(w, "event: %s\ndata: %s\n\n", event, string(b))
		flusher.Flush()
	}

	res, err := ai.Generate(r.Context(), req, func(ev ai.ProgressEvent) {
		sendSSE("stage", ev)
	})
	if err != nil {
		sendSSE("error", map[string]any{"message": err.Error()})
		return
	}
	sendSSE("result", res)
}

func (s *Server) handleAIFormula(w http.ResponseWriter, r *http.Request) {
	var req ai.FormulaRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "inkgrid.http.invalid_json", err.Error(), nil)
		return
	}
	res, err := ai.GenerateFormula(r.Context(), req)
	if err != nil {
		writeError(w, http.StatusBadRequest, "inkgrid.ai.formula_failed", err.Error(), nil)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

// Short-lived HMAC-SHA256 Embed Token
func (s *Server) handleIssueEmbedToken(w http.ResponseWriter, r *http.Request) {
	var req struct {
		TemplateID string `json:"templateId"`
		Scope      string `json:"scope"` // view | design
		TTLSeconds int    `json:"ttlSeconds"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "inkgrid.http.invalid_json", err.Error(), nil)
		return
	}
	if req.Scope == "" {
		req.Scope = "view"
	}
	if req.TTLSeconds <= 0 || req.TTLSeconds > 86400 {
		req.TTLSeconds = 1800
	}
	claims := map[string]any{
		"tid":   req.TemplateID,
		"scope": req.Scope,
		"exp":   time.Now().Add(time.Duration(req.TTLSeconds) * time.Second).Unix(),
	}
	rawClaims, _ := json.Marshal(claims)
	payload := base64.RawURLEncoding.EncodeToString(rawClaims)
	mac := hmac.New(sha256.New, s.Store.SecretKey())
	mac.Write([]byte(payload))
	sig := base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
	writeJSON(w, http.StatusOK, map[string]any{
		"token":     "ig_embed_" + payload + "." + sig,
		"expiresIn": req.TTLSeconds,
	})
}

// Helpers
func withCORS(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, DELETE, OPTIONS")
		w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Authorization, X-InkGrid-Token, X-API-Key, X-Workspace-ID")
		w.Header().Set("Access-Control-Expose-Headers", "X-InkGrid-Pages, X-InkGrid-Rows, X-InkGrid-Workspace, X-InkGrid-Plan, X-RateLimit-Limit, X-RateLimit-Remaining")
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func decodeJSONNumber(r io.Reader, dst any) error {
	dec := json.NewDecoder(io.LimitReader(r, 20<<20))
	dec.UseNumber()
	return dec.Decode(dst)
}

func writeJSON(w http.ResponseWriter, status int, data any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(data)
}

func writeError(w http.ResponseWriter, status int, code, msg string, details any) {
	writeJSON(w, status, map[string]any{
		"error": map[string]any{
			"code":    code,
			"message": msg,
			"details": details,
		},
	})
}

func writeSchemaErr(w http.ResponseWriter, err error) {
	if ve, ok := err.(*schema.ValidationError); ok {
		writeError(w, http.StatusBadRequest, ve.Code, ve.Message, ve.Issues)
		return
	}
	writeError(w, http.StatusBadRequest, "inkgrid.schema.validation_failed", err.Error(), nil)
}

func writeEngineErr(w http.ResponseWriter, err error) {
	code := "inkgrid.render.failed"
	msg := err.Error()
	if idx := strings.Index(msg, ":"); idx > 0 && strings.HasPrefix(msg, "inkgrid.") {
		code = msg[:idx]
		msg = strings.TrimSpace(msg[idx+1:])
	}
	writeError(w, http.StatusBadRequest, code, msg, nil)
}

func pageCount(out *engine.RenderOutput) int {
	if out == nil || out.Document == nil {
		return 0
	}
	return len(out.Document.Pages)
}

func sanitizeFilename(name string) string {
	s := strings.Map(func(r rune) rune {
		if r == '"' || r == '/' || r == '\\' || r == '\r' || r == '\n' {
			return '_'
		}
		return r
	}, name)
	if s == "" {
		return "report"
	}
	return s
}
