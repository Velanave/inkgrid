package server

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/inkgrid/inkgrid/internal/store"
	"github.com/inkgrid/inkgrid/pkg/schema"
)

type tenantCtxKey struct{}

type TenantContext struct {
	Workspace *store.WorkspaceRecord
	User      *store.UserRecord
	APIKey    *store.APIKeyRecord
	AuthMode  string // "apikey" | "session" | "workspace_header" | "default"
}

func tenantFromCtx(ctx context.Context) *TenantContext {
	if tc, ok := ctx.Value(tenantCtxKey{}).(*TenantContext); ok && tc != nil && tc.Workspace != nil {
		return tc
	}
	return &TenantContext{
		Workspace: &store.WorkspaceRecord{
			ID:                 store.DefaultWorkspaceID,
			Name:               "默认工作空间",
			Plan:               store.PlanPro,
			MonthlyRenderLimit: 20000,
			MaxCustomTemplates: 100,
			MaxBatchSize:       500,
			MaxAPIKeys:         10,
			RPMLimit:           300,
			AIMonthlyLimit:     300,
		},
		AuthMode: "default",
	}
}

func (s *Server) currentWorkspaceID(ctx context.Context) string {
	return tenantFromCtx(ctx).Workspace.ID
}

// Per-workspace sliding minute rate limiter (pure stdlib, zero external deps).
type rpmLimiter struct {
	mu      sync.Mutex
	buckets map[string]*rpmBucket
}

type rpmBucket struct {
	windowStart time.Time
	count       int
}

func newRPMLimiter() *rpmLimiter {
	return &rpmLimiter{buckets: make(map[string]*rpmBucket)}
}

func (l *rpmLimiter) allow(workspaceID string, limit int) (allowed bool, remaining int, resetSec int) {
	if limit <= 0 {
		return true, 9999, 60
	}
	now := time.Now()
	l.mu.Lock()
	defer l.mu.Unlock()
	b, ok := l.buckets[workspaceID]
	if !ok || now.Sub(b.windowStart) >= time.Minute {
		b = &rpmBucket{windowStart: now, count: 0}
		l.buckets[workspaceID] = b
	}
	if b.count >= limit {
		rem := int(time.Until(b.windowStart.Add(time.Minute)).Seconds())
		if rem < 1 {
			rem = 1
		}
		return false, 0, rem
	}
	b.count++
	remSec := int(time.Until(b.windowStart.Add(time.Minute)).Seconds())
	if remSec < 1 {
		remSec = 1
	}
	return true, limit - b.count, remSec
}

func isPublicSaaSPath(method, path string) bool {
	if !strings.HasPrefix(path, "/api/") {
		return true
	}
	if method == http.MethodOptions {
		return true
	}
	switch {
	case path == "/api/v1/health":
		return true
	case strings.HasPrefix(path, "/api/v1/fonts/"):
		return true
	case strings.HasPrefix(path, "/api/v1/auth/"):
		return true
	case strings.HasPrefix(path, "/api/v1/marketplace") && method == http.MethodGet:
		return true
	case path == "/api/v1/saas/plans" && method == http.MethodGet:
		return true
	}
	return false
}

func isMeteredRatePath(path string) bool {
	return strings.Contains(path, "/render") || strings.HasPrefix(path, "/api/v1/ai/")
}

func (s *Server) withSaaS(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.URL.Path, "/api/") || r.Method == http.MethodOptions {
			next.ServeHTTP(w, r)
			return
		}

		tc := &TenantContext{AuthMode: "default"}
		apiKeyRaw := strings.TrimSpace(r.Header.Get("X-API-Key"))
		authHdr := strings.TrimSpace(r.Header.Get("Authorization"))
		bearer := ""
		if strings.HasPrefix(strings.ToLower(authHdr), "bearer ") {
			bearer = strings.TrimSpace(authHdr[7:])
		}
		if apiKeyRaw == "" && strings.HasPrefix(bearer, "ig_live_") {
			apiKeyRaw = bearer
			bearer = ""
		}

		// 1. Authenticate via API Key
		if apiKeyRaw != "" {
			keyRec, ws, err := s.Store.VerifyAPIKey(apiKeyRaw)
			if err != nil {
				writeError(w, http.StatusUnauthorized, "inkgrid.auth.invalid_api_key", err.Error(), nil)
				return
			}
			tc.APIKey = keyRec
			tc.Workspace = ws
			tc.AuthMode = "apikey"
		} else if bearer != "" {
			// 2. Authenticate via Session Token
			claims, err := s.Store.VerifySessionToken(bearer)
			if err != nil {
				if s.SaaSMode && !isPublicSaaSPath(r.Method, r.URL.Path) {
					writeError(w, http.StatusUnauthorized, "inkgrid.auth.invalid_session", "登录态已过期，请重新登录", nil)
					return
				}
			} else {
				if u, err := s.Store.GetUser(claims.UserID); err == nil {
					tc.User = u
				}
				targetWS := strings.TrimSpace(r.Header.Get("X-Workspace-ID"))
				if targetWS == "" {
					targetWS = claims.WorkspaceID
				}
				if tc.User != nil && !s.Store.IsWorkspaceMember(targetWS, tc.User.ID) {
					targetWS = claims.WorkspaceID
				}
				if ws, err := s.Store.GetWorkspace(targetWS); err == nil {
					tc.Workspace = ws
					tc.AuthMode = "session"
				}
			}
		}

		// 3. Fallback / CE local workspace switcher via X-Workspace-ID
		if tc.Workspace == nil {
			if s.SaaSMode && !isPublicSaaSPath(r.Method, r.URL.Path) {
				writeError(w, http.StatusUnauthorized, "inkgrid.auth.unauthorized", "墨格云 SaaS 模式需要登录或提供 X-API-Key", nil)
				return
			}
			wsID := strings.TrimSpace(r.Header.Get("X-Workspace-ID"))
			if wsID == "" {
				wsID = store.DefaultWorkspaceID
			}
			ws, err := s.Store.GetWorkspace(wsID)
			if err != nil {
				ws, _ = s.Store.GetWorkspace(store.DefaultWorkspaceID)
			}
			tc.Workspace = ws
			if wsID != store.DefaultWorkspaceID {
				tc.AuthMode = "workspace_header"
			}
		}

		if tc.Workspace != nil {
			w.Header().Set("X-InkGrid-Workspace", tc.Workspace.ID)
			w.Header().Set("X-InkGrid-Plan", string(tc.Workspace.Plan))

			// Apply per-workspace RPM limiter on compute-intensive endpoints
			if isMeteredRatePath(r.URL.Path) && s.limiter != nil {
				ok, rem, resetSec := s.limiter.allow(tc.Workspace.ID, tc.Workspace.RPMLimit)
				w.Header().Set("X-RateLimit-Limit", fmt.Sprintf("%d", tc.Workspace.RPMLimit))
				w.Header().Set("X-RateLimit-Remaining", fmt.Sprintf("%d", rem))
				if !ok {
					w.Header().Set("Retry-After", fmt.Sprintf("%d", resetSec))
					writeError(w, http.StatusTooManyRequests, "inkgrid.saas.rate_limited",
						fmt.Sprintf("已触发当前套餐速率上限（%d 次/分钟），请 %d 秒后重试或升级套餐", tc.Workspace.RPMLimit, resetSec), nil)
					return
				}
			}
		}

		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), tenantCtxKey{}, tc)))
	})
}

func (s *Server) checkRenderQuota(ctx context.Context, units int) error {
	ws := tenantFromCtx(ctx).Workspace
	if ws == nil || ws.MonthlyRenderLimit <= 0 {
		return nil
	}
	usage, err := s.Store.GetUsageSummary(ws.ID)
	if err != nil {
		return nil
	}
	if usage.RenderCount+units > ws.MonthlyRenderLimit {
		return fmt.Errorf("本月渲染配额已用尽（%d/%d），请在「云工作台」升级至 Pro/Team 套餐", usage.RenderCount, ws.MonthlyRenderLimit)
	}
	return nil
}

func (s *Server) checkAIQuota(ctx context.Context) error {
	ws := tenantFromCtx(ctx).Workspace
	if ws == nil || ws.AIMonthlyLimit <= 0 {
		return nil
	}
	usage, err := s.Store.GetUsageSummary(ws.ID)
	if err != nil {
		return nil
	}
	if usage.AICalls >= ws.AIMonthlyLimit {
		return fmt.Errorf("本月 AI 建模板额度已用尽（%d/%d），请升级套餐或配置自有模型 Key", usage.AICalls, ws.AIMonthlyLimit)
	}
	return nil
}

func (s *Server) checkTemplateQuota(ctx context.Context) error {
	ws := tenantFromCtx(ctx).Workspace
	if ws == nil || ws.MaxCustomTemplates <= 0 {
		return nil
	}
	usage, err := s.Store.GetUsageSummary(ws.ID)
	if err != nil {
		return nil
	}
	if usage.CustomTemplates >= ws.MaxCustomTemplates {
		return fmt.Errorf("当前套餐（%s）最多保存 %d 套自定义模板，请升级套餐或删除旧模板", ws.Plan, ws.MaxCustomTemplates)
	}
	return nil
}

// applySaaSPlanWatermark overlays a subtle non-intrusive Free-plan watermark without mutating the stored template.
func applySaaSPlanWatermark(ctx context.Context, tpl *schema.Template) *schema.Template {
	ws := tenantFromCtx(ctx).Workspace
	if ws == nil || !ws.WatermarkEnabled || tpl == nil {
		return tpl
	}
	if tpl.PageSetup.Watermark != nil && tpl.PageSetup.Watermark.Enabled && strings.TrimSpace(tpl.PageSetup.Watermark.Text) != "" {
		return tpl
	}
	cp := *tpl
	cp.PageSetup.Watermark = &schema.Watermark{
		Enabled:  true,
		Text:     "InkGrid Cloud Free · 升级 Pro 去水印",
		Color:    "#94a3b8",
		Opacity:  0.14,
		FontSize: 18,
		Angle:    -28,
	}
	return &cp
}

// ---- SaaS & Auth HTTP Handlers ----

func (s *Server) handleSaaSPlans(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"saasMode": s.SaaSMode,
		"plans":    store.AllPlanSpecs(),
	})
}

func (s *Server) handleAuthRegister(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Email         string `json:"email"`
		DisplayName   string `json:"displayName"`
		Password      string `json:"password"`
		WorkspaceName string `json:"workspaceName"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "inkgrid.http.invalid_json", err.Error(), nil)
		return
	}
	user, ws, tok, err := s.Store.RegisterUser(req.Email, req.DisplayName, req.Password, req.WorkspaceName)
	if err != nil {
		writeError(w, http.StatusBadRequest, "inkgrid.auth.register_failed", err.Error(), nil)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{
		"token":     tok,
		"user":      user,
		"workspace": ws,
	})
}

func (s *Server) handleAuthLogin(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Email    string `json:"email"`
		Password string `json:"password"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "inkgrid.http.invalid_json", err.Error(), nil)
		return
	}
	user, workspaces, tok, err := s.Store.AuthenticateUser(req.Email, req.Password)
	if err != nil {
		writeError(w, http.StatusUnauthorized, "inkgrid.auth.login_failed", err.Error(), nil)
		return
	}
	var currentWS *store.WorkspaceRecord
	if len(workspaces) > 0 {
		currentWS = &workspaces[0]
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"token":      tok,
		"user":       user,
		"workspace":  currentWS,
		"workspaces": workspaces,
	})
}

func (s *Server) handleSaaSOverview(w http.ResponseWriter, r *http.Request) {
	tc := tenantFromCtx(r.Context())
	wsID := tc.Workspace.ID
	userID := ""
	if tc.User != nil {
		userID = tc.User.ID
	}
	workspaces, _ := s.Store.ListWorkspaces(userID)
	usage, _ := s.Store.GetUsageSummary(wsID)
	keys, _ := s.Store.ListAPIKeys(wsID)
	audits, _ := s.Store.ListRenderAudits(wsID, 15)

	writeJSON(w, http.StatusOK, map[string]any{
		"saasMode":     s.SaaSMode,
		"authMode":     tc.AuthMode,
		"user":         tc.User,
		"workspace":    tc.Workspace,
		"workspaces":   workspaces,
		"usage":        usage,
		"plans":        store.AllPlanSpecs(),
		"apiKeys":      keys,
		"recentAudits": audits,
	})
}

func (s *Server) handleCreateWorkspace(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Name string         `json:"name"`
		Plan store.PlanTier `json:"plan"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "inkgrid.http.invalid_json", err.Error(), nil)
		return
	}
	tc := tenantFromCtx(r.Context())
	ownerID := ""
	if tc.User != nil {
		ownerID = tc.User.ID
	}
	if req.Plan == "" {
		req.Plan = store.PlanFree
	}
	ws, err := s.Store.CreateWorkspace(req.Name, req.Plan, ownerID)
	if err != nil {
		writeError(w, http.StatusBadRequest, "inkgrid.saas.workspace_create_failed", err.Error(), nil)
		return
	}
	writeJSON(w, http.StatusCreated, ws)
}

func (s *Server) handleUpdateWorkspacePlan(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Plan store.PlanTier `json:"plan"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "inkgrid.http.invalid_json", err.Error(), nil)
		return
	}
	switch req.Plan {
	case store.PlanFree, store.PlanPro, store.PlanTeam, store.PlanEnterprise:
	default:
		writeError(w, http.StatusBadRequest, "inkgrid.saas.invalid_plan", "不支持的套餐等级", nil)
		return
	}
	ws, err := s.Store.UpdateWorkspacePlan(s.currentWorkspaceID(r.Context()), req.Plan)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "inkgrid.saas.plan_update_failed", err.Error(), nil)
		return
	}
	writeJSON(w, http.StatusOK, ws)
}

func (s *Server) handleListAPIKeys(w http.ResponseWriter, r *http.Request) {
	keys, err := s.Store.ListAPIKeys(s.currentWorkspaceID(r.Context()))
	if err != nil {
		writeError(w, http.StatusInternalServerError, "inkgrid.store.query_failed", err.Error(), nil)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": keys})
}

func (s *Server) handleCreateAPIKey(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Name   string `json:"name"`
		Scopes string `json:"scopes"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "inkgrid.http.invalid_json", err.Error(), nil)
		return
	}
	rec, rawKey, err := s.Store.CreateAPIKey(s.currentWorkspaceID(r.Context()), req.Name, req.Scopes)
	if err != nil {
		writeError(w, http.StatusBadRequest, "inkgrid.saas.apikey_create_failed", err.Error(), nil)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{
		"key":    rec,
		"rawKey": rawKey, // Shown only once!
	})
}

func (s *Server) handleRevokeAPIKey(w http.ResponseWriter, r *http.Request) {
	if err := s.Store.RevokeAPIKey(s.currentWorkspaceID(r.Context()), r.PathValue("id")); err != nil {
		writeError(w, http.StatusInternalServerError, "inkgrid.store.delete_failed", err.Error(), nil)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"revoked": true})
}
