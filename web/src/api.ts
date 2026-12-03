import type { LayoutDocument, Template, TemplateSummary } from './types';

const API_BASE = '';
const AGENT_BASE = 'http://127.0.0.1:19527';

const LS_TOKEN_KEY = 'inkgrid_saas_token';
const LS_WORKSPACE_KEY = 'inkgrid_saas_workspace';

export const saasSession = {
  getToken: () => localStorage.getItem(LS_TOKEN_KEY) || '',
  setToken: (tok: string) => {
    if (tok) localStorage.setItem(LS_TOKEN_KEY, tok);
    else localStorage.removeItem(LS_TOKEN_KEY);
  },
  getWorkspaceId: () => localStorage.getItem(LS_WORKSPACE_KEY) || '',
  setWorkspaceId: (id: string) => {
    if (id) localStorage.setItem(LS_WORKSPACE_KEY, id);
    else localStorage.removeItem(LS_WORKSPACE_KEY);
  },
  clear: () => {
    localStorage.removeItem(LS_TOKEN_KEY);
    localStorage.removeItem(LS_WORKSPACE_KEY);
  },
};

function tenantHeaders(extra?: HeadersInit): Record<string, string> {
  const out: Record<string, string> = {};
  const tok = saasSession.getToken();
  const ws = saasSession.getWorkspaceId();
  if (tok) out['Authorization'] = `Bearer ${tok}`;
  if (ws) out['X-Workspace-ID'] = ws;
  if (extra && !Array.isArray(extra) && !(extra instanceof Headers)) {
    Object.assign(out, extra);
  }
  return out;
}

async function jsonFetch<T>(url: string, init?: RequestInit): Promise<T> {
  const resp = await fetch(API_BASE + url, {
    ...init,
    headers: { 'Content-Type': 'application/json', ...tenantHeaders(init?.headers) },
  });
  const data = await resp.json().catch(() => ({}));
  if (!resp.ok) {
    throw new Error(data?.error?.message || `HTTP ${resp.status}`);
  }
  return data as T;
}

export interface SaaSPlanSpec {
  tier: 'free' | 'pro' | 'team' | 'enterprise';
  name: string;
  priceMonthlyCny: number;
  monthlyRenderLimit: number;
  maxCustomTemplates: number;
  maxBatchSize: number;
  maxApiKeys: number;
  rpmLimit: number;
  aiMonthlyLimit: number;
  watermarkEnabled: boolean;
  allowPrivateSql: boolean;
  highlights: string[];
}

export interface SaaSWorkspace {
  id: string;
  name: string;
  slug: string;
  plan: 'free' | 'pro' | 'team' | 'enterprise';
  monthlyRenderLimit: number;
  maxCustomTemplates: number;
  maxBatchSize: number;
  maxApiKeys: number;
  rpmLimit: number;
  aiMonthlyLimit: number;
  watermarkEnabled: boolean;
  createdAt: string;
}

export interface SaaSOverview {
  saasMode: boolean;
  authMode: string;
  user: { id: string; email: string; displayName: string } | null;
  workspace: SaaSWorkspace;
  workspaces: SaaSWorkspace[];
  usage: {
    workspaceId: string;
    month: string;
    renderCount: number;
    pagesCount: number;
    aiCalls: number;
    batchJobs: number;
    customTemplates: number;
    activeApiKeys: number;
  };
  plans: SaaSPlanSpec[];
  apiKeys: {
    id: string;
    name: string;
    keyPrefix: string;
    scopes: string;
    status: string;
    lastUsedAt?: string;
    createdAt: string;
  }[];
  recentAudits: {
    id: string;
    templateId: string;
    format: string;
    pages: number;
    durationMs: number;
    status: string;
    createdAt: string;
  }[];
}

export interface ExcelBatchPreview {
  filename: string;
  headers: string[];
  totalRows: number;
  maxBatchSize: number;
  primaryDS: string;
  templateFields: string[];
  autoMapping: Record<string, string>;
  previewRows: Record<string, unknown>[];
}

export const api = {
  health: () => jsonFetch<{ status: string; version: string; fonts: string[] }>('/api/v1/health'),

  listTemplates: async (mode?: string): Promise<TemplateSummary[]> => {
    const q = mode ? `?mode=${encodeURIComponent(mode)}` : '';
    const res = await jsonFetch<{ items: TemplateSummary[] }>(`/api/v1/templates${q}`);
    return res.items || [];
  },

  getTemplate: (id: string) => jsonFetch<TemplateSummary>(`/api/v1/templates/${id}`),

  createTemplate: (tpl: Template) =>
    jsonFetch<TemplateSummary>('/api/v1/templates', { method: 'POST', body: JSON.stringify(tpl) }),

  updateTemplate: (id: string, tpl: Template) =>
    jsonFetch<TemplateSummary>(`/api/v1/templates/${id}`, { method: 'PUT', body: JSON.stringify(tpl) }),

  deleteTemplate: (id: string) => jsonFetch<{ deleted: boolean }>(`/api/v1/templates/${id}`, { method: 'DELETE' }),

  renderInlineIR: (
    template: Template,
    datasets?: Record<string, unknown>,
    printOffset?: { x: number; y: number },
  ) =>
    jsonFetch<LayoutDocument>('/api/v1/render/inline', {
      method: 'POST',
      body: JSON.stringify({ format: 'ir', template, datasets, printOffset }),
    }),

  renderInlineSVG: async (
    template: Template,
    page: number,
    datasets?: Record<string, unknown>,
    printOffset?: { x: number; y: number },
  ): Promise<string> => {
    const resp = await fetch(`${API_BASE}/api/v1/render/inline`, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json', ...tenantHeaders() },
      body: JSON.stringify({ format: 'svg', page, template, datasets, printOffset }),
    });
    if (!resp.ok) {
      const err = await resp.json().catch(() => ({}));
      throw new Error(err?.error?.message || `SVG render failed (${resp.status})`);
    }
    return resp.text();
  },

  renderInlineBinary: async (
    template: Template,
    format: 'pdf' | 'xlsx',
    datasets?: Record<string, unknown>,
    printOffset?: { x: number; y: number },
    printBackground?: boolean,
  ): Promise<Blob> => {
    const resp = await fetch(`${API_BASE}/api/v1/render/inline`, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json', ...tenantHeaders() },
      body: JSON.stringify({ format, template, datasets, printOffset, printBackground }),
    });
    if (!resp.ok) {
      const err = await resp.json().catch(() => ({}));
      throw new Error(err?.error?.message || `${format.toUpperCase()} 导出失败`);
    }
    return resp.blob();
  },

  uploadAsset: async (file: File): Promise<{ id: string; name: string; contentType: string }> => {
    const fd = new FormData();
    fd.append('file', file);
    const resp = await fetch(`${API_BASE}/api/v1/assets`, { method: 'POST', body: fd });
    const data = await resp.json();
    if (!resp.ok) throw new Error(data?.error?.message || '上传失败');
    return data;
  },

  listDatasources: async () => {
    const res = await jsonFetch<{ items: { id: string; name: string; type: string; settings: Record<string, unknown> }[] }>('/api/v1/datasources');
    return res.items || [];
  },

  saveDatasource: (name: string, type: string, settings: Record<string, unknown>) =>
    jsonFetch<{ id: string; name: string; type: string }>('/api/v1/datasources', {
      method: 'POST',
      body: JSON.stringify({ name, type, settings }),
    }),

  testDatasource: (id: string) => jsonFetch<{ ok: boolean }>(`/api/v1/datasources/${id}/test`, { method: 'POST' }),

  deleteDatasource: (id: string) => jsonFetch<{ deleted: boolean }>(`/api/v1/datasources/${id}`, { method: 'DELETE' }),

  introspectDatasource: (id: string) =>
    jsonFetch<{ tables: { name: string; columns: { name: string; type: string }[] }[] }>(`/api/v1/datasources/${id}/introspect`, { method: 'POST' }),

  previewDatasource: (id: string, query: string) =>
    jsonFetch<{ rows: Record<string, unknown>[]; count: number }>(`/api/v1/datasources/${id}/preview`, {
      method: 'POST',
      body: JSON.stringify({ query }),
    }),

  listVersions: async (templateId: string) => {
    const res = await jsonFetch<{ items: { id: string; version: number; createdAt: string }[] }>(`/api/v1/templates/${templateId}/versions`);
    return res.items || [];
  },

  restoreVersion: (templateId: string, version: number) =>
    jsonFetch<TemplateSummary>(`/api/v1/templates/${templateId}/versions/${version}/restore`, { method: 'POST' }),

  generateRedSeal: () => jsonFetch<{ assetId: string; dataUri: string }>('/api/v1/tools/seal', { method: 'POST' }),

  listMarketplace: (params?: { category?: string; mode?: string; tag?: string; q?: string }) => {
    const sp = new URLSearchParams();
    if (params?.category) sp.set('category', params.category);
    if (params?.mode) sp.set('mode', params.mode);
    if (params?.tag) sp.set('tag', params.tag);
    if (params?.q) sp.set('q', params.q);
    return jsonFetch<{
      items: {
        id: string;
        name: string;
        description: string;
        category: string;
        mode: 'grid' | 'form';
        paper: string;
        sizeLabel: string;
        tags: string[];
        featured: boolean;
      }[];
      categories: { name: string; count: number }[];
      total: number;
    }>(`/api/v1/marketplace?${sp.toString()}`);
  },

  installMarketplace: (id: string) => jsonFetch<TemplateSummary>(`/api/v1/marketplace/${id}/install`, { method: 'POST' }),

  renderBatchPDF: async (templateId: string, items: { datasets?: Record<string, unknown> }[]): Promise<{ blob: Blob; pages: number }> => {
    const resp = await fetch(`${API_BASE}/api/v1/templates/${templateId}/render/batch`, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json', ...tenantHeaders() },
      body: JSON.stringify({ items }),
    });
    if (!resp.ok) {
      const err = await resp.json().catch(() => ({}));
      throw new Error(err?.error?.message || '批量合单渲染失败');
    }
    const pages = Number(resp.headers.get('X-InkGrid-Pages') || items.length);
    return { blob: await resp.blob(), pages };
  },

  runAgentSSE: async (
    payload: Record<string, unknown>,
    onEvent: (ev: { type: string; tool?: string; args?: unknown; result?: unknown; text?: string; template?: Template }) => void,
  ): Promise<void> => {
    const resp = await fetch(`${API_BASE}/api/v1/ai/agent`, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json', Accept: 'text/event-stream', ...tenantHeaders() },
      body: JSON.stringify(payload),
    });
    if (!resp.ok || !resp.body) {
      const err = await resp.json().catch(() => ({}));
      throw new Error(err?.error?.message || '智能体启动失败');
    }
    const reader = resp.body.getReader();
    const decoder = new TextDecoder();
    let buf = '';
    while (true) {
      const { value, done } = await reader.read();
      if (done) break;
      buf += decoder.decode(value, { stream: true });
      const blocks = buf.split('\n\n');
      buf = blocks.pop() || '';
      for (const blk of blocks) {
        let dataLine = '';
        for (const line of blk.split('\n')) {
          if (line.startsWith('data:')) dataLine += line.slice(5).trim();
        }
        if (!dataLine) continue;
        try {
          onEvent(JSON.parse(dataLine));
        } catch {
          // ignore malformed chunk
        }
      }
    }
  },

  issueEmbedToken: (templateId: string, scope: 'view' | 'design') =>
    jsonFetch<{ token: string; expiresIn: number }>('/api/v1/embed/token', {
      method: 'POST',
      body: JSON.stringify({ templateId, scope }),
    }),

  aiGenerateSSE: async (
    payload: Record<string, unknown>,
    onStage: (ev: { stage: string; attempt?: number; message: string }) => void,
  ): Promise<{ template: Template; summary: string; attempts: number }> => {
    const resp = await fetch(`${API_BASE}/api/v1/ai/generate`, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json', Accept: 'text/event-stream' },
      body: JSON.stringify(payload),
    });
    if (!resp.ok || !resp.body) {
      const err = await resp.json().catch(() => ({}));
      throw new Error(err?.error?.message || 'AI 生成失败');
    }
    const reader = resp.body.getReader();
    const decoder = new TextDecoder();
    let buf = '';
    let result: { template: Template; summary: string; attempts: number } | null = null;
    let errMsg = '';

    while (true) {
      const { value, done } = await reader.read();
      if (done) break;
      buf += decoder.decode(value, { stream: true });
      const blocks = buf.split('\n\n');
      buf = blocks.pop() || '';
      for (const blk of blocks) {
        let evName = 'message';
        let dataLine = '';
        for (const line of blk.split('\n')) {
          if (line.startsWith('event:')) evName = line.slice(6).trim();
          if (line.startsWith('data:')) dataLine += line.slice(5).trim();
        }
        if (!dataLine) continue;
        const parsed = JSON.parse(dataLine);
        if (evName === 'stage') onStage(parsed);
        if (evName === 'result') result = parsed;
        if (evName === 'error') errMsg = parsed.message || 'AI 生成出错';
      }
    }
    if (errMsg) throw new Error(errMsg);
    if (!result) throw new Error('未收到 AI 生成结果');
    return result;
  },

  // ---- SaaS Cloud Console APIs ----
  saasOverview: () => jsonFetch<SaaSOverview>('/api/v1/saas/overview'),

  authRegister: (payload: { email: string; displayName: string; password: string; workspaceName?: string }) =>
    jsonFetch<{ token: string; user: { id: string; email: string; displayName: string }; workspace: SaaSWorkspace }>('/api/v1/auth/register', {
      method: 'POST',
      body: JSON.stringify(payload),
    }),

  authLogin: (payload: { email: string; password: string }) =>
    jsonFetch<{ token: string; user: { id: string; email: string; displayName: string }; workspace: SaaSWorkspace; workspaces: SaaSWorkspace[] }>('/api/v1/auth/login', {
      method: 'POST',
      body: JSON.stringify(payload),
    }),

  createWorkspace: (name: string, plan: SaaSWorkspace['plan']) =>
    jsonFetch<SaaSWorkspace>('/api/v1/saas/workspaces', {
      method: 'POST',
      body: JSON.stringify({ name, plan }),
    }),

  updateWorkspacePlan: (plan: SaaSWorkspace['plan']) =>
    jsonFetch<SaaSWorkspace>('/api/v1/saas/plan', {
      method: 'POST',
      body: JSON.stringify({ plan }),
    }),

  createAPIKey: (name: string, scopes = 'render,template,ai') =>
    jsonFetch<{ key: SaaSOverview['apiKeys'][0]; rawKey: string }>('/api/v1/saas/api-keys', {
      method: 'POST',
      body: JSON.stringify({ name, scopes }),
    }),

  revokeAPIKey: (id: string) => jsonFetch<{ revoked: boolean }>(`/api/v1/saas/api-keys/${id}`, { method: 'DELETE' }),

  // ---- Excel / CSV One-Click Batch Print APIs ----
  downloadSampleCSV: async (templateId: string, filename: string) => {
    const resp = await fetch(`${API_BASE}/api/v1/templates/${templateId}/sample.csv`, {
      headers: tenantHeaders(),
    });
    if (!resp.ok) throw new Error('下载示例 CSV 失败');
    const blob = await resp.blob();
    const url = URL.createObjectURL(blob);
    const a = document.createElement('a');
    a.href = url;
    a.download = `${filename || 'template'}_示例数据.csv`;
    a.click();
    setTimeout(() => URL.revokeObjectURL(url), 5000);
  },

  previewExcelBatch: async (templateId: string, file: File): Promise<ExcelBatchPreview> => {
    const fd = new FormData();
    fd.append('file', file);
    const resp = await fetch(`${API_BASE}/api/v1/templates/${templateId}/excel-batch/preview`, {
      method: 'POST',
      headers: tenantHeaders(),
      body: fd,
    });
    const data = await resp.json().catch(() => ({}));
    if (!resp.ok) throw new Error(data?.error?.message || '解析表格失败');
    return data as ExcelBatchPreview;
  },

  renderExcelBatchPDF: async (
    templateId: string,
    file: File,
    opts?: { mapping?: Record<string, string>; datasetName?: string; offsetX?: number; offsetY?: number },
  ): Promise<{ blob: Blob; pages: number; rows: number }> => {
    const fd = new FormData();
    fd.append('file', file);
    if (opts?.mapping) fd.append('mapping', JSON.stringify(opts.mapping));
    if (opts?.datasetName) fd.append('datasetName', opts.datasetName);
    if (opts?.offsetX) fd.append('offsetX', String(opts.offsetX));
    if (opts?.offsetY) fd.append('offsetY', String(opts.offsetY));
    const resp = await fetch(`${API_BASE}/api/v1/templates/${templateId}/render/excel-batch`, {
      method: 'POST',
      headers: tenantHeaders(),
      body: fd,
    });
    if (!resp.ok) {
      const err = await resp.json().catch(() => ({}));
      throw new Error(err?.error?.message || 'Excel 批量套打渲染失败');
    }
    const pages = Number(resp.headers.get('X-InkGrid-Pages') || '1');
    const rows = Number(resp.headers.get('X-InkGrid-Rows') || '1');
    return { blob: await resp.blob(), pages, rows };
  },
};

// Local silent print agent client (inkgrid-agent on 127.0.0.1:19527)
export const printAgent = {
  check: async (): Promise<{ online: boolean; version?: string; platform?: string }> => {
    try {
      const ctrl = new AbortController();
      const t = setTimeout(() => ctrl.abort(), 1200);
      const r = await fetch(`${AGENT_BASE}/v1/health`, { signal: ctrl.signal });
      clearTimeout(t);
      if (!r.ok) return { online: false };
      const d = await r.json();
      return { online: true, version: d.version, platform: d.platform };
    } catch {
      return { online: false };
    }
  },
  listPrinters: async (): Promise<{ name: string; isDefault: boolean; calibration: { offsetXMm: number; offsetYMm: number } }[]> => {
    const r = await fetch(`${AGENT_BASE}/v1/printers`);
    const d = await r.json();
    return d.printers || [];
  },
  saveCalibration: async (printer: string, offsetXMm: number, offsetYMm: number) => {
    await fetch(`${AGENT_BASE}/v1/printers/${encodeURIComponent(printer)}/calibration`, {
      method: 'PUT',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ offsetXMm, offsetYMm }),
    });
  },
  silentPrintPDF: async (pdfBlob: Blob, printer: string, copies = 1) => {
    const q = new URLSearchParams({ printer, copies: String(copies) });
    const r = await fetch(`${AGENT_BASE}/v1/print/pdf?${q.toString()}`, {
      method: 'POST',
      headers: { 'Content-Type': 'application/pdf' },
      body: pdfBlob,
    });
    const d = await r.json();
    if (!r.ok) throw new Error(d.error || '静默打印失败');
    return d;
  },
};
