import React, { useEffect, useState } from 'react';
import {
  Activity,
  Building2,
  Check,
  Cloud,
  Copy,
  CreditCard,
  KeyRound,
  LogIn,
  LogOut,
  Plus,
  ShieldCheck,
  Sparkles,
  Trash2,
  UserPlus,
  X,
} from 'lucide-react';
import { api, saasSession, type SaaSOverview, type SaaSWorkspace } from '../api';

interface Props {
  open: boolean;
  onClose: () => void;
  activeTemplateId: string;
  onWorkspaceChanged: (ws: SaaSWorkspace) => void;
}

const PLAN_BADGE: Record<string, string> = {
  free: 'bg-slate-100 text-slate-700 border-slate-300',
  pro: 'bg-indigo-50 text-indigo-700 border-indigo-300',
  team: 'bg-violet-50 text-violet-700 border-violet-300',
  enterprise: 'bg-amber-50 text-amber-800 border-amber-300',
};

export const SaaSConsoleModal: React.FC<Props> = ({ open, onClose, activeTemplateId, onWorkspaceChanged }) => {
  const [tab, setTab] = useState<'overview' | 'apikeys' | 'plans' | 'account'>('overview');
  const [overview, setOverview] = useState<SaaSOverview | null>(null);
  const [loading, setLoading] = useState(false);
  const [err, setErr] = useState<string | null>(null);
  const [notice, setNotice] = useState<string | null>(null);

  // New Workspace form
  const [newWsName, setNewWsName] = useState('');
  const [newWsPlan, setNewWsPlan] = useState<SaaSWorkspace['plan']>('free');

  // New API Key form
  const [newKeyName, setNewKeyName] = useState('ERP 生产环境密钥');
  const [revealedKey, setRevealedKey] = useState<string | null>(null);
  const [copiedKey, setCopiedKey] = useState(false);
  const [codeLang, setCodeLang] = useState<'curl' | 'node' | 'go'>('curl');

  // Auth form
  const [authMode, setAuthMode] = useState<'register' | 'login'>('register');
  const [email, setEmail] = useState('');
  const [displayName, setDisplayName] = useState('');
  const [password, setPassword] = useState('');
  const [wsNameReg, setWsNameReg] = useState('');

  const load = async () => {
    setLoading(true);
    setErr(null);
    try {
      const ov = await api.saasOverview();
      setOverview(ov);
    } catch (e) {
      setErr((e as Error).message);
    } finally {
      setLoading(false);
    }
  };

  useEffect(() => {
    if (open) {
      load();
      setRevealedKey(null);
    }
  }, [open]);

  if (!open) return null;

  const toast = (msg: string) => {
    setNotice(msg);
    setTimeout(() => setNotice(null), 3500);
  };

  const handleSwitchWorkspace = async (wsId: string) => {
    saasSession.setWorkspaceId(wsId);
    const ov = await api.saasOverview();
    setOverview(ov);
    onWorkspaceChanged(ov.workspace);
    toast(`已切换至工作空间「${ov.workspace.name}」`);
  };

  const handleCreateWorkspace = async () => {
    if (!newWsName.trim()) return;
    setErr(null);
    try {
      const ws = await api.createWorkspace(newWsName.trim(), newWsPlan);
      setNewWsName('');
      saasSession.setWorkspaceId(ws.id);
      const ov = await api.saasOverview();
      setOverview(ov);
      onWorkspaceChanged(ws);
      toast(`已创建并进入工作空间「${ws.name}」`);
    } catch (e) {
      setErr((e as Error).message);
    }
  };

  const handleChangePlan = async (plan: SaaSWorkspace['plan']) => {
    setErr(null);
    try {
      const ws = await api.updateWorkspacePlan(plan);
      const ov = await api.saasOverview();
      setOverview(ov);
      onWorkspaceChanged(ws);
      toast(`当前工作空间已切换至 ${plan.toUpperCase()} 套餐${plan === 'free' ? '（预览/PDF 将展示免费版轻度水印）' : '（已去除水印并解锁高配额）'}`);
    } catch (e) {
      setErr((e as Error).message);
    }
  };

  const handleCreateKey = async () => {
    setErr(null);
    try {
      const res = await api.createAPIKey(newKeyName.trim() || '生产 API 密钥');
      setRevealedKey(res.rawKey);
      setCopiedKey(false);
      await load();
      toast('已签发新 API Key，请立即妥善保存（仅完整展示一次）');
    } catch (e) {
      setErr((e as Error).message);
    }
  };

  const handleRevokeKey = async (id: string) => {
    setErr(null);
    try {
      await api.revokeAPIKey(id);
      await load();
      toast('已吊销该 API Key');
    } catch (e) {
      setErr((e as Error).message);
    }
  };

  const handleAuthSubmit = async (e: React.FormEvent) => {
    e.preventDefault();
    setErr(null);
    try {
      if (authMode === 'register') {
        const res = await api.authRegister({ email, displayName, password, workspaceName: wsNameReg });
        saasSession.setToken(res.token);
        saasSession.setWorkspaceId(res.workspace.id);
        const ov = await api.saasOverview();
        setOverview(ov);
        onWorkspaceChanged(res.workspace);
        setTab('overview');
        toast(`欢迎 ${res.user.displayName}！已为您创建独立云工作空间「${res.workspace.name}」`);
      } else {
        const res = await api.authLogin({ email, password });
        saasSession.setToken(res.token);
        if (res.workspace) saasSession.setWorkspaceId(res.workspace.id);
        const ov = await api.saasOverview();
        setOverview(ov);
        if (res.workspace) onWorkspaceChanged(res.workspace);
        setTab('overview');
        toast(`登录成功，欢迎回来 ${res.user.displayName}`);
      }
    } catch (ex) {
      setErr((ex as Error).message);
    }
  };

  const handleLogout = async () => {
    saasSession.clear();
    const ov = await api.saasOverview();
    setOverview(ov);
    onWorkspaceChanged(ov.workspace);
    toast('已退出账号，切换回本地默认工作空间');
  };

  const origin = window.location.origin;
  const sampleKey = revealedKey || 'ig_live_请先在上方签发密钥';
  const tplId = activeTemplateId || 'tpl_xxx';
  const snippets: Record<'curl' | 'node' | 'go', string> = {
    curl: `curl -X POST "${origin}/api/v1/templates/${tplId}/render" \\
  -H "X-API-Key: ${sampleKey}" \\
  -H "Content-Type: application/json" \\
  -d '{"format":"pdf","datasets":{"order":[{"orderNo":"SO-2026-001"}]}}' \\
  --output output.pdf`,
    node: `const res = await fetch("${origin}/api/v1/templates/${tplId}/render", {
  method: "POST",
  headers: {
    "X-API-Key": "${sampleKey}",
    "Content-Type": "application/json",
  },
  body: JSON.stringify({ format: "pdf", datasets: { order: [{ orderNo: "SO-2026-001" }] } }),
});
const pdfBuffer = Buffer.from(await res.arrayBuffer());`,
    go: `req, _ := http.NewRequest("POST", "${origin}/api/v1/templates/${tplId}/render",
  strings.NewReader(\`{"format":"pdf"}\`))
req.Header.Set("X-API-Key", "${sampleKey}")
req.Header.Set("Content-Type", "application/json")
resp, err := http.DefaultClient.Do(req)`,
  };

  const copyText = (txt: string) => {
    navigator.clipboard?.writeText(txt);
    setCopiedKey(true);
    setTimeout(() => setCopiedKey(false), 1800);
  };

  const pct = (used: number, max: number) => (max <= 0 ? 0 : Math.min(100, Math.round((used / max) * 100)));

  return (
    <div className="fixed inset-0 z-50 bg-slate-900/50 backdrop-blur-xs flex items-center justify-center p-4">
      <div className="bg-white rounded-2xl shadow-2xl border border-slate-200 w-full max-w-5xl max-h-[88vh] flex flex-col overflow-hidden">
        {/* Header */}
        <div className="px-5 py-3.5 border-b border-slate-200 flex items-center justify-between bg-gradient-to-r from-slate-900 via-indigo-950 to-slate-900 text-white">
          <div className="flex items-center gap-2.5">
            <div className="w-8 h-8 rounded-lg bg-indigo-500/30 border border-indigo-400/40 flex items-center justify-center">
              <Cloud className="w-4 h-4 text-indigo-200" />
            </div>
            <div>
              <div className="font-bold text-sm flex items-center gap-2">
                墨格云 InkGrid Cloud · 多租户 SaaS 控制台
                {overview && (
                  <span className="text-[10px] px-2 py-0.5 rounded-full bg-indigo-500/30 border border-indigo-400/40 text-indigo-100 uppercase">
                    {overview.workspace.plan}
                  </span>
                )}
              </div>
              <div className="text-[11px] text-slate-300">
                无状态纯 Go 矢量云渲染 · 数据阅后即焚不落盘 · 独立租户隔离与按量计量
              </div>
            </div>
          </div>
          <button onClick={onClose} className="p-1.5 rounded-lg hover:bg-white/10 text-slate-300 hover:text-white">
            <X className="w-4 h-4" />
          </button>
        </div>

        {/* Navigation Tabs */}
        <div className="px-5 pt-2 bg-slate-50 border-b border-slate-200 flex items-center justify-between">
          <div className="flex items-center gap-1 text-xs font-semibold">
            {([
              ['overview', '工作空间与用量', Activity],
              ['apikeys', 'API 密钥与接入', KeyRound],
              ['plans', '套餐与配额订阅', CreditCard],
              ['account', overview?.user ? `账号 (${overview.user.displayName})` : '租户注册 / 登录', LogIn],
            ] as const).map(([id, label, Icon]) => (
              <button
                key={id}
                onClick={() => setTab(id)}
                className={`px-3.5 py-2 rounded-t-lg flex items-center gap-1.5 border-b-2 transition-colors ${
                  tab === id
                    ? 'bg-white text-indigo-700 border-indigo-600'
                    : 'text-slate-500 border-transparent hover:text-slate-800'
                }`}
              >
                <Icon className="w-3.5 h-3.5" /> {label}
              </button>
            ))}
          </div>
          {overview && (
            <div className="text-[11px] text-slate-500 pb-1.5 flex items-center gap-2">
              <ShieldCheck className="w-3.5 h-3.5 text-emerald-600" />
              <span>{overview.saasMode ? '生产 SaaS 强隔离模式' : '双模运行（支持本地多租户验证）'}</span>
            </div>
          )}
        </div>

        {/* Alerts */}
        {(err || notice) && (
          <div className="px-5 pt-3">
            {err && <div className="p-2.5 rounded-lg bg-rose-50 border border-rose-200 text-rose-700 text-xs">{err}</div>}
            {notice && <div className="p-2.5 rounded-lg bg-emerald-50 border border-emerald-200 text-emerald-700 text-xs">{notice}</div>}
          </div>
        )}

        {/* Body */}
        <div className="flex-1 overflow-y-auto p-5">
          {loading && !overview && <div className="text-center py-12 text-xs text-slate-400">正在加载云控制台数据...</div>}

          {overview && tab === 'overview' && (
            <div className="space-y-5">
              {/* Workspace Switcher & Creator */}
              <div className="grid grid-cols-1 md:grid-cols-2 gap-4">
                <div className="rounded-xl border border-slate-200 p-4 bg-slate-50/50 space-y-2.5">
                  <div className="text-xs font-semibold text-slate-700 flex items-center gap-1.5">
                    <Building2 className="w-4 h-4 text-indigo-600" /> 当前租户工作空间（数据严格隔离）
                  </div>
                  <select
                    value={overview.workspace.id}
                    onChange={(e) => handleSwitchWorkspace(e.target.value)}
                    className="w-full rounded-lg border border-slate-300 bg-white px-3 py-2 text-xs font-semibold text-slate-800"
                  >
                    {overview.workspaces.map((w) => (
                      <option key={w.id} value={w.id}>
                        {w.name} ({w.plan.toUpperCase()} · {w.id})
                      </option>
                    ))}
                  </select>
                  <div className="flex items-center justify-between text-[11px] text-slate-500">
                    <span>速率上限：<b>{overview.workspace.rpmLimit} RPM</b></span>
                    <span>
                      水印状态：
                      {overview.workspace.watermarkEnabled ? (
                        <b className="text-amber-600">免费版角标水印</b>
                      ) : (
                        <b className="text-emerald-600">已去除水印</b>
                      )}
                    </span>
                  </div>
                </div>

                <div className="rounded-xl border border-slate-200 p-4 bg-white space-y-2.5">
                  <div className="text-xs font-semibold text-slate-700 flex items-center gap-1.5">
                    <Plus className="w-4 h-4 text-indigo-600" /> 新建隔离租户工作空间
                  </div>
                  <div className="flex gap-2">
                    <input
                      value={newWsName}
                      onChange={(e) => setNewWsName(e.target.value)}
                      placeholder="例如：华东外贸部 / 客户A专属空间"
                      className="flex-1 rounded-lg border border-slate-300 px-3 py-1.5 text-xs"
                    />
                    <select
                      value={newWsPlan}
                      onChange={(e) => setNewWsPlan(e.target.value as SaaSWorkspace['plan'])}
                      className="rounded-lg border border-slate-300 px-2 py-1.5 text-xs bg-white"
                    >
                      <option value="free">Free</option>
                      <option value="pro">Pro</option>
                      <option value="team">Team</option>
                    </select>
                    <button
                      onClick={handleCreateWorkspace}
                      className="px-3 py-1.5 rounded-lg bg-indigo-600 hover:bg-indigo-700 text-white text-xs font-semibold shrink-0"
                    >
                      创建
                    </button>
                  </div>
                  <div className="text-[11px] text-slate-400">
                    不同工作空间的自定义模板、API Key、数据源与计费额度完全隔离，互不可见。
                  </div>
                </div>
              </div>

              {/* Usage Metering Cards */}
              <div className="grid grid-cols-2 md:grid-cols-4 gap-3">
                {[
                  {
                    label: `本月渲染次数 (${overview.usage.month})`,
                    used: overview.usage.renderCount,
                    max: overview.workspace.monthlyRenderLimit,
                    sub: `累计 ${overview.usage.pagesCount} 页 · ${overview.usage.batchJobs} 次批量`,
                  },
                  {
                    label: '自定义模板配额',
                    used: overview.usage.customTemplates,
                    max: overview.workspace.maxCustomTemplates,
                    sub: '内置 39+ 模板不占配额',
                  },
                  {
                    label: 'AI 智能体建模板',
                    used: overview.usage.aiCalls,
                    max: overview.workspace.aiMonthlyLimit,
                    sub: '支持 BYOK 自带模型 Key',
                  },
                  {
                    label: '有效 API Keys',
                    used: overview.usage.activeApiKeys,
                    max: overview.workspace.maxApiKeys,
                    sub: `单批套打上限 ${overview.workspace.maxBatchSize} 份`,
                  },
                ].map((m) => (
                  <div key={m.label} className="rounded-xl border border-slate-200 p-3.5 bg-white">
                    <div className="text-[11px] text-slate-500">{m.label}</div>
                    <div className="mt-1 flex items-baseline gap-1">
                      <span className="text-lg font-bold text-slate-900">{m.used.toLocaleString()}</span>
                      <span className="text-[11px] text-slate-400">/ {m.max.toLocaleString()}</span>
                    </div>
                    <div className="mt-2 h-1.5 rounded-full bg-slate-100 overflow-hidden">
                      <div
                        className="h-full rounded-full bg-indigo-600 transition-all"
                        style={{ width: `${pct(m.used, m.max)}%` }}
                      />
                    </div>
                    <div className="mt-1.5 text-[10px] text-slate-400">{m.sub}</div>
                  </div>
                ))}
              </div>

              {/* Recent Render Audits */}
              <div className="rounded-xl border border-slate-200 overflow-hidden">
                <div className="px-4 py-2.5 bg-slate-50 border-b border-slate-200 text-xs font-semibold text-slate-700 flex items-center justify-between">
                  <span>近期渲染审计与计费流水（最近 15 条）</span>
                  <span className="text-[11px] text-slate-400">单页纯 Go 渲染典型耗时 10~30ms</span>
                </div>
                <div className="overflow-x-auto">
                  <table className="w-full text-xs">
                    <thead className="bg-slate-50/70 text-[11px] text-slate-500">
                      <tr>
                        <th className="text-left px-3 py-2">时间</th>
                        <th className="text-left px-3 py-2">模板 ID</th>
                        <th className="text-left px-3 py-2">输出格式</th>
                        <th className="text-right px-3 py-2">页数</th>
                        <th className="text-right px-3 py-2">耗时</th>
                        <th className="text-left px-3 py-2">状态</th>
                      </tr>
                    </thead>
                    <tbody className="divide-y divide-slate-100">
                      {overview.recentAudits.length === 0 ? (
                        <tr>
                          <td colSpan={6} className="px-3 py-6 text-center text-slate-400">
                            暂无渲染流水，导出一次 PDF 或运行 Excel 批量套打即可在此实时查看计量日志
                          </td>
                        </tr>
                      ) : (
                        overview.recentAudits.map((a) => (
                          <tr key={a.id} className="hover:bg-slate-50">
                            <td className="px-3 py-2 font-mono text-[11px] text-slate-500">{a.createdAt.slice(0, 19).replace('T', ' ')}</td>
                            <td className="px-3 py-2 font-mono text-[11px] text-slate-700">{a.templateId}</td>
                            <td className="px-3 py-2">
                              <span className="px-1.5 py-0.5 rounded bg-slate-100 text-slate-700 font-mono text-[10px] uppercase">{a.format}</span>
                            </td>
                            <td className="px-3 py-2 text-right font-mono">{a.pages}</td>
                            <td className="px-3 py-2 text-right font-mono text-emerald-700">{a.durationMs}ms</td>
                            <td className="px-3 py-2">
                              <span className={`px-1.5 py-0.5 rounded text-[10px] font-medium ${a.status === 'ok' ? 'bg-emerald-50 text-emerald-700' : 'bg-rose-50 text-rose-700'}`}>
                                {a.status}
                              </span>
                            </td>
                          </tr>
                        ))
                      )}
                    </tbody>
                  </table>
                </div>
              </div>
            </div>
          )}

          {overview && tab === 'apikeys' && (
            <div className="space-y-4">
              {/* Create Key Bar */}
              <div className="rounded-xl border border-slate-200 p-4 bg-slate-50/60 flex flex-wrap items-center gap-2.5">
                <input
                  value={newKeyName}
                  onChange={(e) => setNewKeyName(e.target.value)}
                  placeholder="密钥名称（如：ERP 生产环境 / 外贸小程序）"
                  className="flex-1 min-w-[200px] rounded-lg border border-slate-300 bg-white px-3 py-2 text-xs"
                />
                <button
                  onClick={handleCreateKey}
                  className="px-4 py-2 rounded-lg bg-indigo-600 hover:bg-indigo-700 text-white text-xs font-semibold flex items-center gap-1.5"
                >
                  <KeyRound className="w-3.5 h-3.5" /> 签发新 API Key
                </button>
              </div>

              {revealedKey && (
                <div className="rounded-xl border-2 border-amber-300 bg-amber-50 p-4 space-y-2">
                  <div className="text-xs font-bold text-amber-900">
                    请立即复制并保存该明文密钥（数据库仅存 SHA-256 哈希，关闭后无法再次查看）：
                  </div>
                  <div className="flex items-center gap-2">
                    <code className="flex-1 px-3 py-2 rounded-lg bg-white border border-amber-200 font-mono text-xs text-slate-900 select-all">
                      {revealedKey}
                    </code>
                    <button
                      onClick={() => copyText(revealedKey)}
                      className="px-3 py-2 rounded-lg bg-amber-600 hover:bg-amber-700 text-white text-xs font-semibold flex items-center gap-1"
                    >
                      {copiedKey ? <Check className="w-3.5 h-3.5" /> : <Copy className="w-3.5 h-3.5" />}
                      {copiedKey ? '已复制' : '复制'}
                    </button>
                  </div>
                </div>
              )}

              {/* Active Keys Table */}
              <div className="rounded-xl border border-slate-200 overflow-hidden">
                <table className="w-full text-xs">
                  <thead className="bg-slate-50 text-[11px] text-slate-500">
                    <tr>
                      <th className="text-left px-3 py-2">名称</th>
                      <th className="text-left px-3 py-2">密钥前缀</th>
                      <th className="text-left px-3 py-2">权限范围</th>
                      <th className="text-left px-3 py-2">状态</th>
                      <th className="text-left px-3 py-2">最近调用</th>
                      <th className="text-right px-3 py-2">操作</th>
                    </tr>
                  </thead>
                  <tbody className="divide-y divide-slate-100">
                    {overview.apiKeys.length === 0 ? (
                      <tr>
                        <td colSpan={6} className="px-3 py-6 text-center text-slate-400">
                          尚未签发 API Key，点击上方按钮即可生成 `ig_live_xxx` 密钥接入业务系统
                        </td>
                      </tr>
                    ) : (
                      overview.apiKeys.map((k) => (
                        <tr key={k.id}>
                          <td className="px-3 py-2.5 font-medium text-slate-800">{k.name}</td>
                          <td className="px-3 py-2.5 font-mono text-slate-600">{k.keyPrefix}</td>
                          <td className="px-3 py-2.5 font-mono text-[11px] text-slate-500">{k.scopes}</td>
                          <td className="px-3 py-2.5">
                            <span className={`px-2 py-0.5 rounded-full text-[10px] font-semibold ${k.status === 'active' ? 'bg-emerald-50 text-emerald-700' : 'bg-slate-100 text-slate-400 line-through'}`}>
                              {k.status === 'active' ? '生效中' : '已吊销'}
                            </span>
                          </td>
                          <td className="px-3 py-2.5 text-[11px] text-slate-400">{k.lastUsedAt ? k.lastUsedAt.slice(0, 19).replace('T', ' ') : '尚未使用'}</td>
                          <td className="px-3 py-2.5 text-right">
                            {k.status === 'active' && (
                              <button onClick={() => handleRevokeKey(k.id)} className="text-rose-600 hover:underline inline-flex items-center gap-1">
                                <Trash2 className="w-3 h-3" /> 吊销
                              </button>
                            )}
                          </td>
                        </tr>
                      ))
                    )}
                  </tbody>
                </table>
              </div>

              {/* Instant Developer Integration Snippets */}
              <div className="rounded-xl border border-slate-200 overflow-hidden bg-slate-950 text-slate-100">
                <div className="px-4 py-2 bg-slate-900 border-b border-slate-800 flex items-center justify-between text-xs">
                  <div className="flex items-center gap-1.5">
                    {(['curl', 'node', 'go'] as const).map((lang) => (
                      <button
                        key={lang}
                        onClick={() => setCodeLang(lang)}
                        className={`px-2.5 py-1 rounded text-[11px] font-mono ${codeLang === lang ? 'bg-indigo-600 text-white' : 'text-slate-400 hover:text-white'}`}
                      >
                        {lang === 'curl' ? 'cURL' : lang === 'node' ? 'Node.js' : 'Go'}
                      </button>
                    ))}
                  </div>
                  <button
                    onClick={() => copyText(snippets[codeLang])}
                    className="px-2.5 py-1 rounded bg-slate-800 hover:bg-slate-700 text-slate-200 text-[11px] flex items-center gap-1"
                  >
                    <Copy className="w-3 h-3" /> 复制调用代码
                  </button>
                </div>
                <pre className="p-4 text-[11px] font-mono overflow-x-auto leading-relaxed text-emerald-300">
                  {snippets[codeLang]}
                </pre>
              </div>
            </div>
          )}

          {overview && tab === 'plans' && (
            <div className="space-y-4">
              <div className="text-xs text-slate-600 flex items-center justify-between">
                <span>选择套餐可立即生效并体验对应配额、批量套打上限及「免费版水印 vs 专业版无水印」效果：</span>
                <span className={`px-2 py-0.5 rounded-full border text-[11px] font-semibold ${PLAN_BADGE[overview.workspace.plan]}`}>
                  当前：{overview.workspace.plan.toUpperCase()}
                </span>
              </div>
              <div className="grid grid-cols-1 md:grid-cols-4 gap-3.5">
                {overview.plans.map((p) => {
                  const isCurrent = overview.workspace.plan === p.tier;
                  return (
                    <div
                      key={p.tier}
                      className={`rounded-2xl border p-4 flex flex-col justify-between transition-all ${
                        isCurrent
                          ? 'border-indigo-500 ring-2 ring-indigo-500/20 bg-indigo-50/20'
                          : 'border-slate-200 bg-white hover:border-slate-300'
                      }`}
                    >
                      <div>
                        <div className="flex items-center justify-between">
                          <span className="font-bold text-sm text-slate-900">{p.name}</span>
                          {p.tier === 'pro' && (
                            <span className="text-[10px] px-1.5 py-0.5 rounded-full bg-indigo-600 text-white font-semibold">推荐</span>
                          )}
                        </div>
                        <div className="mt-2.5 flex items-baseline gap-1">
                          <span className="text-2xl font-extrabold text-slate-900">
                            {p.priceMonthlyCny === 0 ? '¥0' : `¥${p.priceMonthlyCny}`}
                          </span>
                          <span className="text-xs text-slate-400">/月</span>
                        </div>
                        <ul className="mt-3.5 space-y-2 text-[11px] text-slate-600">
                          {p.highlights.map((h) => (
                            <li key={h} className="flex items-start gap-1.5">
                              <Check className="w-3.5 h-3.5 text-emerald-600 shrink-0 mt-0.5" />
                              <span>{h}</span>
                            </li>
                          ))}
                        </ul>
                      </div>
                      <button
                        disabled={isCurrent}
                        onClick={() => handleChangePlan(p.tier)}
                        className={`mt-5 w-full py-2 rounded-xl text-xs font-semibold flex items-center justify-center gap-1 ${
                          isCurrent
                            ? 'bg-slate-100 text-slate-400 cursor-default'
                            : 'bg-slate-900 hover:bg-indigo-600 text-white'
                        }`}
                      >
                        {isCurrent ? '当前生效套餐' : <><Sparkles className="w-3.5 h-3.5" /> 切换体验此套餐</>}
                      </button>
                    </div>
                  );
                })}
              </div>
            </div>
          )}

          {overview && tab === 'account' && (
            <div className="max-w-md mx-auto py-2">
              {overview.user ? (
                <div className="rounded-2xl border border-slate-200 p-6 text-center space-y-4">
                  <div className="w-12 h-12 rounded-full bg-indigo-100 text-indigo-700 font-bold text-lg flex items-center justify-center mx-auto">
                    {overview.user.displayName.slice(0, 1).toUpperCase()}
                  </div>
                  <div>
                    <div className="font-bold text-slate-900">{overview.user.displayName}</div>
                    <div className="text-xs text-slate-500 mt-0.5">{overview.user.email}</div>
                  </div>
                  <div className="text-xs text-slate-500 bg-slate-50 rounded-lg p-3">
                    当前所在工作空间：<b>{overview.workspace.name}</b>（{overview.workspace.plan.toUpperCase()}）
                  </div>
                  <button
                    onClick={handleLogout}
                    className="w-full py-2 rounded-lg border border-rose-200 text-rose-600 hover:bg-rose-50 text-xs font-semibold flex items-center justify-center gap-1.5"
                  >
                    <LogOut className="w-3.5 h-3.5" /> 退出登录
                  </button>
                </div>
              ) : (
                <form onSubmit={handleAuthSubmit} className="rounded-2xl border border-slate-200 p-6 space-y-3.5">
                  <div className="flex rounded-lg bg-slate-100 p-1 text-xs font-semibold">
                    <button
                      type="button"
                      onClick={() => setAuthMode('register')}
                      className={`flex-1 py-1.5 rounded-md flex items-center justify-center gap-1 ${authMode === 'register' ? 'bg-white text-indigo-700 shadow-2xs' : 'text-slate-500'}`}
                    >
                      <UserPlus className="w-3.5 h-3.5" /> 注册新租户（送 500 次/月）
                    </button>
                    <button
                      type="button"
                      onClick={() => setAuthMode('login')}
                      className={`flex-1 py-1.5 rounded-md flex items-center justify-center gap-1 ${authMode === 'login' ? 'bg-white text-indigo-700 shadow-2xs' : 'text-slate-500'}`}
                    >
                      <LogIn className="w-3.5 h-3.5" /> 已有账号登录
                    </button>
                  </div>
                  <div>
                    <label className="block text-[11px] font-medium text-slate-600 mb-1">工作邮箱</label>
                    <input
                      type="email"
                      required
                      value={email}
                      onChange={(e) => setEmail(e.target.value)}
                      placeholder="founder@company.com"
                      className="w-full rounded-lg border border-slate-300 px-3 py-2 text-xs"
                    />
                  </div>
                  {authMode === 'register' && (
                    <>
                      <div>
                        <label className="block text-[11px] font-medium text-slate-600 mb-1">姓名 / 昵称</label>
                        <input
                          value={displayName}
                          onChange={(e) => setDisplayName(e.target.value)}
                          placeholder="张总"
                          className="w-full rounded-lg border border-slate-300 px-3 py-2 text-xs"
                        />
                      </div>
                      <div>
                        <label className="block text-[11px] font-medium text-slate-600 mb-1">团队 / 公司工作空间名</label>
                        <input
                          value={wsNameReg}
                          onChange={(e) => setWsNameReg(e.target.value)}
                          placeholder="例如：星辰外贸有限公司"
                          className="w-full rounded-lg border border-slate-300 px-3 py-2 text-xs"
                        />
                      </div>
                    </>
                  )}
                  <div>
                    <label className="block text-[11px] font-medium text-slate-600 mb-1">密码（至少 6 位）</label>
                    <input
                      type="password"
                      required
                      minLength={6}
                      value={password}
                      onChange={(e) => setPassword(e.target.value)}
                      placeholder="••••••"
                      className="w-full rounded-lg border border-slate-300 px-3 py-2 text-xs"
                    />
                  </div>
                  <button
                    type="submit"
                    className="w-full py-2.5 rounded-lg bg-indigo-600 hover:bg-indigo-700 text-white text-xs font-semibold"
                  >
                    {authMode === 'register' ? '立即注册并创建独立工作空间' : '登录墨格云'}
                  </button>
                </form>
              )}
            </div>
          )}
        </div>
      </div>
    </div>
  );
};
