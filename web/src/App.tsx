import React, { useEffect, useState } from 'react';
import {
  Bot,
  Cloud,
  Code,
  Database,
  Download,
  Eye,
  FileSpreadsheet,
  FolderOpen,
  History,
  LayoutGrid,
  Pencil,
  Plus,
  Printer,
  Redo2,
  Save,
  Search,
  Store,
  Trash2,
  Undo2,
  Upload,
  ZoomIn,
  ZoomOut,
} from 'lucide-react';
import { api, printAgent, type SaaSWorkspace } from './api';
import { AIAgentDrawer } from './components/AIAgentDrawer';
import { DatasourceModal } from './components/DatasourceModal';
import { EmbedModal } from './components/EmbedModal';
import { ExcelBatchModal } from './components/ExcelBatchModal';
import { FormDesigner } from './components/FormDesigner';
import { GridDesigner } from './components/GridDesigner';
import { LayoutPreview } from './components/LayoutPreview';
import { MarketplaceModal } from './components/MarketplaceModal';
import { SaaSConsoleModal } from './components/SaaSConsoleModal';
import type { Template, TemplateSummary } from './types';

function makeBlankGridTemplate(): Template {
  return {
    schemaVersion: '1.0',
    mode: 'grid',
    name: '新建中式报表',
    description: '自定义中国式网格报表',
    pageSetup: { paper: 'A4', widthMm: 210, heightMm: 297, orientation: 'portrait', margins: { top: 10, right: 10, bottom: 10, left: 10 } },
    datasets: [
      {
        name: 'items',
        type: 'push',
        sampleData: [
          { name: '示例物料 A', qty: 10, price: '98.50' },
          { name: '示例物料 B', qty: 5, price: '240.00' },
        ],
      },
    ],
    styles: {
      title: { fontSize: 15, bold: true, align: 'center', valign: 'middle' },
      th: { fontSize: 9.5, bold: true, align: 'center', valign: 'middle', bgColor: '#F1F5F9', border: { all: { width: 0.25, color: '#334155', style: 'solid' } } },
      td: { fontSize: 9, align: 'left', valign: 'middle', border: { all: { width: 0.2, color: '#475569', style: 'solid' } } },
      money: { extends: 'td', align: 'right', format: '#,##0.00' },
    },
    grid: {
      columns: [{ widthMm: 16 }, { widthMm: 74 }, { widthMm: 28 }, { widthMm: 34 }, { widthMm: 38 }],
      rows: [
        { heightMm: 12, band: 'reportHeader' },
        { heightMm: 9, band: 'pageHeader' },
        { heightMm: 8, band: 'detail' },
        { heightMm: 9, band: 'reportFooter' },
      ],
      cells: [
        { row: 0, col: 0, colSpan: 5, kind: 'text', value: '新建业务明细报表', styleRef: 'title' },
        { row: 1, col: 0, kind: 'text', value: '序号', styleRef: 'th' },
        { row: 1, col: 1, kind: 'text', value: '名称', styleRef: 'th' },
        { row: 1, col: 2, kind: 'text', value: '数量', styleRef: 'th' },
        { row: 1, col: 3, kind: 'text', value: '单价', styleRef: 'th' },
        { row: 1, col: 4, kind: 'text', value: '金额', styleRef: 'th' },
        { row: 2, col: 0, kind: 'formula', formula: '=ROW_NUM()', leftParent: 'B3', styleRef: 'td' },
        { row: 2, col: 1, kind: 'field', binding: { dataset: 'items', field: 'name', mode: 'list' }, expand: 'down', styleRef: 'td' },
        { row: 2, col: 2, kind: 'field', binding: { dataset: 'items', field: 'qty', mode: 'list' }, leftParent: 'B3', styleRef: 'money' },
        { row: 2, col: 3, kind: 'field', binding: { dataset: 'items', field: 'price', mode: 'list' }, leftParent: 'B3', styleRef: 'money' },
        { row: 2, col: 4, kind: 'formula', formula: '=C3 * D3', leftParent: 'B3', styleRef: 'money' },
        { row: 3, col: 0, colSpan: 4, kind: 'formula', formula: '="合计人民币（大写）：" + RMB(SUM(E3))', styleRef: 'th' },
        { row: 3, col: 4, kind: 'formula', formula: '=SUM(E3)', styleRef: 'money' },
      ],
    },
  };
}

function makeBlankFormTemplate(): Template {
  return {
    schemaVersion: '1.0',
    mode: 'form',
    name: '新建毫米级套打单据',
    description: '自定义物理毫米坐标套打/标签模板',
    pageSetup: { paper: 'LABEL_100_150', widthMm: 100, heightMm: 150, margins: { top: 0, right: 0, bottom: 0, left: 0 } },
    datasets: [{ name: 'doc', type: 'push', sampleData: [{ title: '仓储物料标签', code: 'IG20261203001' }] }],
    form: {
      elements: [
        { id: 'el_frame', kind: 'rect', xMm: 4, yMm: 4, widthMm: 92, heightMm: 142, lineWidthMm: 0.4, strokeColor: '#0f172a', zIndex: 1 },
        { id: 'el_title', kind: 'text', xMm: 8, yMm: 10, widthMm: 84, heightMm: 10, value: '${doc.title}', style: { fontSize: 14, bold: true, align: 'center' } },
        { id: 'el_bc', kind: 'barcode', xMm: 10, yMm: 26, widthMm: 80, heightMm: 20, barcodeFormat: 'code128', value: '${doc.code}', showText: true },
        { id: 'el_qr', kind: 'qrcode', xMm: 35, yMm: 56, widthMm: 30, heightMm: 30, value: 'https://inkgrid.dev/${doc.code}' },
      ],
    },
  };
}

export default function App() {
  const [templates, setTemplates] = useState<TemplateSummary[]>([]);
  const [filterMode, setFilterMode] = useState<'all' | 'grid' | 'form'>('all');
  const [sidebarQuery, setSidebarQuery] = useState('');
  const [sidebarOpen, setSidebarOpen] = useState(true);
  const [activeId, setActiveId] = useState<string>('');
  const [tpl, setTpl] = useState<Template | null>(null);
  const [history, setHistory] = useState<Template[]>([]);
  const [future, setFuture] = useState<Template[]>([]);
  const [viewMode, setViewMode] = useState<'design' | 'preview' | 'json'>('preview');
  const [jsonDraft, setJsonDraft] = useState('');
  const [jsonErr, setJsonErr] = useState<string | null>(null);
  const [zoom, setZoom] = useState(100);
  const [saving, setSaving] = useState(false);
  const [dirty, setDirty] = useState(false);
  const [agentOpen, setAgentOpen] = useState(false);
  const [marketOpen, setMarketOpen] = useState(false);
  const [dsOpen, setDsOpen] = useState(false);
  const [embedOpen, setEmbedOpen] = useState(false);
  const [saasOpen, setSaasOpen] = useState(false);
  const [excelBatchOpen, setExcelBatchOpen] = useState(false);
  const [workspace, setWorkspace] = useState<SaaSWorkspace | null>(null);
  const [versionsOpen, setVersionsOpen] = useState(false);
  const [versions, setVersions] = useState<{ id: string; version: number; createdAt: string }[]>([]);
  const [agentOnline, setAgentOnline] = useState(false);
  const [serverVer, setServerVer] = useState('0.1.0');
  const [statusMsg, setStatusMsg] = useState<string | null>(null);

  const flash = (msg: string) => {
    setStatusMsg(msg);
    setTimeout(() => setStatusMsg(null), 3000);
  };

  const loadList = async (selectId?: string) => {
    const list = await api.listTemplates();
    setTemplates(list);
    const target = selectId || activeId || list[0]?.id;
    if (target) await openTemplate(target);
  };

  const openTemplate = async (id: string) => {
    const rec = await api.getTemplate(id);
    if (rec.definition) {
      setActiveId(rec.id);
      setTpl(rec.definition);
      setJsonDraft(JSON.stringify(rec.definition, null, 2));
      setHistory([]);
      setFuture([]);
      setDirty(false);
    }
  };

  useEffect(() => {
    api.health().then((h) => setServerVer(h.version)).catch(() => {});
    api.saasOverview().then((ov) => setWorkspace(ov.workspace)).catch(() => {});
    loadList();
    printAgent.check().then((st) => setAgentOnline(st.online));
  }, []);

  const updateTemplate = (next: Template, opts?: { skipHistory?: boolean }) => {
    if (tpl && !opts?.skipHistory) {
      setHistory((h) => [...h.slice(-49), tpl]);
      setFuture([]);
    }
    setTpl(next);
    setJsonDraft(JSON.stringify(next, null, 2));
    setDirty(true);
  };

  const pushHistorySnapshot = (snapshot: Template) => {
    setHistory((h) => [...h.slice(-49), snapshot]);
    setFuture([]);
  };

  const undo = () => {
    if (history.length === 0 || !tpl) return;
    const prev = history[history.length - 1];
    setFuture((f) => [tpl, ...f]);
    setHistory((h) => h.slice(0, -1));
    setTpl(prev);
    setJsonDraft(JSON.stringify(prev, null, 2));
    setDirty(true);
    flash('已撤销上一步操作 (Ctrl+Z)');
  };

  const redo = () => {
    if (future.length === 0 || !tpl) return;
    const next = future[0];
    setHistory((h) => [...h, tpl]);
    setFuture((f) => f.slice(1));
    setTpl(next);
    setJsonDraft(JSON.stringify(next, null, 2));
    setDirty(true);
    flash('已重做 (Ctrl+Shift+Z)');
  };

  // Global keyboard shortcuts: Ctrl+Z (Undo), Ctrl+Shift+Z / Ctrl+Y (Redo), Ctrl+S (Save)
  useEffect(() => {
    const onKeyDown = (e: KeyboardEvent) => {
      const mod = e.ctrlKey || e.metaKey;
      if (!mod) return;
      const key = e.key.toLowerCase();
      if (key === 's') {
        e.preventDefault();
        handleSave();
        return;
      }
      const activeEl = document.activeElement as HTMLElement | null;
      const isTextInput =
        activeEl &&
        (activeEl.tagName === 'INPUT' || activeEl.tagName === 'TEXTAREA' || activeEl.isContentEditable);
      if (isTextInput) return;

      if (key === 'z' && !e.shiftKey) {
        e.preventDefault();
        undo();
      } else if ((key === 'z' && e.shiftKey) || key === 'y') {
        e.preventDefault();
        redo();
      }
    };
    window.addEventListener('keydown', onKeyDown);
    return () => window.removeEventListener('keydown', onKeyDown);
  }, [history, future, tpl, activeId, saving]);

  const handleSave = async () => {
    if (!tpl) return;
    setSaving(true);
    try {
      const rec = activeId
        ? await api.updateTemplate(activeId, tpl)
        : await api.createTemplate(tpl);
      setActiveId(rec.id);
      setDirty(false);
      flash(`已保存「${rec.name}」v${rec.version}`);
      const list = await api.listTemplates();
      setTemplates(list);
    } catch (e) {
      flash(`保存失败：${(e as Error).message}`);
    } finally {
      setSaving(false);
    }
  };

  const handleCreateNew = async (mode: 'grid' | 'form') => {
    const fresh = mode === 'grid' ? makeBlankGridTemplate() : makeBlankFormTemplate();
    const rec = await api.createTemplate(fresh);
    await loadList(rec.id);
    setViewMode('design');
  };

  const handleDelete = async (id: string, e: React.MouseEvent) => {
    e.stopPropagation();
    await api.deleteTemplate(id);
    const list = await api.listTemplates();
    setTemplates(list);
    if (id === activeId && list[0]) {
      await openTemplate(list[0].id);
    }
  };

  const handleExportJSON = () => {
    if (!tpl) return;
    const blob = new Blob([JSON.stringify(tpl, null, 2)], { type: 'application/json' });
    const url = URL.createObjectURL(blob);
    const a = document.createElement('a');
    a.href = url;
    a.download = `${tpl.name || 'template'}.ig.json`;
    a.click();
    setTimeout(() => URL.revokeObjectURL(url), 5000);
    flash('已导出 .ig.json 模板源码（可直接提交 Git）');
  };

  const handleImportJSON = (file: File) => {
    const reader = new FileReader();
    reader.onload = async () => {
      try {
        const parsed = JSON.parse(String(reader.result || '')) as Template;
        const rec = await api.createTemplate(parsed);
        await loadList(rec.id);
        setViewMode('preview');
        flash(`已导入模板「${rec.name}」`);
      } catch (e) {
        flash(`导入失败：${(e as Error).message}`);
      }
    };
    reader.readAsText(file);
  };

  const openVersions = async () => {
    if (!activeId) return;
    const list = await api.listVersions(activeId);
    setVersions(list);
    setVersionsOpen((v) => !v);
  };

  const filteredTemplates = templates.filter((t) => {
    if (filterMode !== 'all' && t.mode !== filterMode) return false;
    if (sidebarQuery.trim()) {
      const q = sidebarQuery.trim().toLowerCase();
      return (t.name + ' ' + t.description + ' ' + t.paper).toLowerCase().includes(q);
    }
    return true;
  });

  return (
    <div className="h-screen w-screen flex flex-col overflow-hidden bg-slate-50">
      {/* Top Studio Header */}
      <header className="h-12 shrink-0 bg-white border-b border-slate-200 px-3 flex items-center justify-between gap-2 z-20">
        <div className="flex items-center gap-2 min-w-0">
          <button
            onClick={() => setSidebarOpen((v) => !v)}
            className="p-1.5 rounded-md hover:bg-slate-100 text-slate-600"
            title="切换工作台模板列表"
          >
            <FolderOpen className="w-4 h-4" />
          </button>
          <div className="flex items-center gap-1.5 select-none">
            <div className="w-7 h-7 rounded-lg bg-gradient-to-br from-indigo-600 to-violet-600 text-white font-bold text-xs flex items-center justify-center shadow-xs">
              墨
            </div>
            <span className="font-bold text-slate-900 tracking-tight text-sm hidden xl:inline">
              InkGrid
            </span>
          </div>

          <div className="h-5 w-px bg-slate-200 mx-0.5" />

          {tpl && (
            <div className="flex items-center gap-1.5 min-w-0">
              <input
                value={tpl.name}
                onChange={(e) => updateTemplate({ ...tpl, name: e.target.value })}
                className="text-xs font-semibold text-slate-800 bg-transparent hover:bg-slate-100 focus:bg-white focus:ring-2 focus:ring-indigo-500 rounded px-2 py-1 truncate max-w-[180px] outline-none"
              />
              <span className={`text-[10px] font-semibold px-1.5 py-0.5 rounded-full shrink-0 ${tpl.mode === 'grid' ? 'bg-indigo-50 text-indigo-700 border border-indigo-200' : 'bg-amber-50 text-amber-700 border border-amber-200'}`}>
                {tpl.mode === 'grid' ? '网格' : '套打'}
              </span>
            </div>
          )}
        </div>

        {/* Center Mode Switcher */}
        <div className="flex items-center bg-slate-100 p-0.5 rounded-lg text-xs font-medium shrink-0">
          <button
            onClick={() => { setViewMode('design'); setSidebarOpen(false); }}
            className={`px-2.5 py-1 rounded-md flex items-center gap-1 transition-all ${viewMode === 'design' ? 'bg-white text-indigo-700 shadow-xs' : 'text-slate-600 hover:text-slate-900'}`}
          >
            <Pencil className="w-3.5 h-3.5" /> 设计
          </button>
          <button
            onClick={() => { setViewMode('preview'); setSidebarOpen(true); }}
            className={`px-2.5 py-1 rounded-md flex items-center gap-1 transition-all ${viewMode === 'preview' ? 'bg-white text-indigo-700 shadow-xs' : 'text-slate-600 hover:text-slate-900'}`}
          >
            <Eye className="w-3.5 h-3.5" /> 预览/导出
          </button>
          <button
            onClick={() => { setJsonErr(null); setViewMode('json'); }}
            className={`px-2.5 py-1 rounded-md flex items-center gap-1 transition-all ${viewMode === 'json' ? 'bg-white text-indigo-700 shadow-xs' : 'text-slate-600 hover:text-slate-900'}`}
          >
            <Code className="w-3.5 h-3.5" /> JSON
          </button>
        </div>

        {/* Right Enterprise Actions */}
        <div className="flex items-center gap-1.5 shrink-0">
          <button
            onClick={() => setExcelBatchOpen(true)}
            disabled={!activeId}
            className="px-2.5 py-1.5 rounded-lg bg-emerald-50 hover:bg-emerald-100 border border-emerald-300 text-emerald-900 text-xs font-semibold flex items-center gap-1.5 disabled:opacity-40"
            title="上传 Excel / CSV 一键批量套打合并 PDF"
          >
            <FileSpreadsheet className="w-3.5 h-3.5 text-emerald-600" /> 批量套打
          </button>

          <button
            onClick={() => setMarketOpen(true)}
            className="px-2.5 py-1.5 rounded-lg bg-amber-50 hover:bg-amber-100 border border-amber-300 text-amber-900 text-xs font-semibold flex items-center gap-1.5"
          >
            <Store className="w-3.5 h-3.5 text-amber-600" /> 模板市场 <span className="text-[10px] bg-amber-600 text-white px-1.5 rounded-full">39</span>
          </button>

          <button
            onClick={() => setAgentOpen(true)}
            className="px-2.5 py-1.5 rounded-lg bg-gradient-to-r from-indigo-600 to-violet-600 hover:from-indigo-700 hover:to-violet-700 text-white text-xs font-semibold flex items-center gap-1.5 shadow-xs"
          >
            <Bot className="w-3.5 h-3.5" /> AI 智能体
          </button>

          <button
            onClick={() => setSaasOpen(true)}
            className="px-2.5 py-1.5 rounded-lg bg-slate-900 hover:bg-indigo-700 text-white text-xs font-semibold flex items-center gap-1.5 shadow-xs"
            title="多租户工作空间、API 密钥、用量配额与套餐订阅"
          >
            <Cloud className="w-3.5 h-3.5 text-indigo-300" />
            <span>云工作台</span>
            {workspace && (
              <span className="text-[9px] uppercase px-1.5 py-0.2 rounded bg-white/15 text-indigo-100">
                {workspace.plan}
              </span>
            )}
          </button>

          <button
            onClick={() => setDsOpen(true)}
            className="px-2 py-1.5 rounded-lg border border-slate-200 hover:bg-slate-50 text-slate-700 text-xs font-medium flex items-center gap-1"
            title="管理 SQLite / MySQL / PostgreSQL / HTTP 数据源与只读 SQL 沙箱"
          >
            <Database className="w-3.5 h-3.5 text-indigo-600" /> 数据源
          </button>

          <button
            onClick={() => setEmbedOpen(true)}
            className="px-2 py-1.5 rounded-lg border border-slate-200 hover:bg-slate-50 text-slate-700 text-xs font-medium"
          >
            SDK
          </button>

          <div className="relative">
            <button onClick={openVersions} title="历史版本与一键回滚" className="p-1.5 rounded hover:bg-slate-100 text-slate-600">
              <History className="w-4 h-4" />
            </button>
            {versionsOpen && (
              <div className="absolute right-0 top-9 w-56 bg-white rounded-xl shadow-xl border border-slate-200 p-2 z-50 text-xs">
                <div className="px-2 py-1 font-semibold text-slate-700 border-b border-slate-100 mb-1">历史版本（点击回滚）</div>
                <div className="max-h-52 overflow-y-auto space-y-0.5">
                  {versions.map((v) => (
                    <button
                      key={v.id}
                      onClick={async () => {
                        const rec = await api.restoreVersion(activeId, v.version);
                        if (rec.definition) {
                          setTpl(rec.definition);
                          setJsonDraft(JSON.stringify(rec.definition, null, 2));
                          setDirty(false);
                        }
                        setVersionsOpen(false);
                        flash(`已回滚至历史版本 v${v.version}`);
                      }}
                      className="w-full text-left px-2 py-1.5 rounded hover:bg-indigo-50 flex items-center justify-between"
                    >
                      <span className="font-mono font-semibold text-indigo-700">v{v.version}</span>
                      <span className="text-[10px] text-slate-400">{v.createdAt.slice(0, 16).replace('T', ' ')}</span>
                    </button>
                  ))}
                </div>
              </div>
            )}
          </div>

          <button onClick={undo} disabled={history.length === 0} title="撤销 (Ctrl+Z)" className="p-1.5 rounded hover:bg-slate-100 disabled:opacity-30 text-slate-600">
            <Undo2 className="w-3.5 h-3.5" />
          </button>
          <button onClick={redo} disabled={future.length === 0} title="重做 (Ctrl+Shift+Z)" className="p-1.5 rounded hover:bg-slate-100 disabled:opacity-30 text-slate-600">
            <Redo2 className="w-3.5 h-3.5" />
          </button>

          <button
            onClick={handleSave}
            disabled={saving}
            className={`px-2.5 py-1.5 rounded-lg text-xs font-semibold flex items-center gap-1 ${dirty ? 'bg-slate-900 text-white hover:bg-slate-800' : 'border border-slate-200 text-slate-700 hover:bg-slate-50'}`}
          >
            <Save className="w-3.5 h-3.5" /> {dirty ? '保存*' : '已保存'}
          </button>
        </div>
      </header>

      {/* Main Body */}
      <div className="flex flex-1 min-h-0 overflow-hidden">
        {/* Template Library Sidebar */}
        {sidebarOpen && (
          <aside className="w-64 shrink-0 border-r border-slate-200 bg-white flex flex-col">
            <div className="p-2.5 border-b border-slate-100 space-y-2">
              <div className="grid grid-cols-2 gap-1.5">
                <button
                  onClick={() => handleCreateNew('grid')}
                  className="flex items-center justify-center gap-1 py-1.5 rounded-md bg-indigo-50 text-indigo-700 hover:bg-indigo-100 text-xs font-medium"
                >
                  <Plus className="w-3.5 h-3.5" /> 网格报表
                </button>
                <button
                  onClick={() => handleCreateNew('form')}
                  className="flex items-center justify-center gap-1 py-1.5 rounded-md bg-amber-50 text-amber-800 hover:bg-amber-100 text-xs font-medium"
                >
                  <Plus className="w-3.5 h-3.5" /> 单据套打
                </button>
              </div>
              <div className="relative">
                <Search className="w-3.5 h-3.5 text-slate-400 absolute left-2.5 top-1/2 -translate-y-1/2" />
                <input
                  value={sidebarQuery}
                  onChange={(e) => setSidebarQuery(e.target.value)}
                  placeholder={`筛选工作台模板 (${templates.length})...`}
                  className="w-full pl-8 pr-2 py-1 text-xs rounded-md border border-slate-200 bg-slate-50 focus:bg-white focus:outline-none"
                />
              </div>
              <div className="flex bg-slate-100 p-0.5 rounded-md text-[11px]">
                {([
                  ['all', '全部'],
                  ['grid', '中式报表'],
                  ['form', '精准套打'],
                ] as const).map(([k, lbl]) => (
                  <button
                    key={k}
                    onClick={() => setFilterMode(k)}
                    className={`flex-1 py-1 rounded font-medium ${filterMode === k ? 'bg-white text-slate-900 shadow-2xs' : 'text-slate-500'}`}
                  >
                    {lbl}
                  </button>
                ))}
              </div>
            </div>

            <div className="flex-1 overflow-y-auto p-2 space-y-1">
              {filteredTemplates.map((item) => {
                const isAct = item.id === activeId;
                return (
                  <div
                    key={item.id}
                    onClick={() => openTemplate(item.id)}
                    className={`group rounded-lg p-2.5 cursor-pointer border transition-colors ${
                      isAct
                        ? 'bg-indigo-50/80 border-indigo-200'
                        : 'bg-white border-transparent hover:bg-slate-50 hover:border-slate-200'
                    }`}
                  >
                    <div className="flex items-start justify-between gap-1">
                      <div className="flex items-center gap-1.5 min-w-0">
                        {item.mode === 'grid' ? (
                          <FileSpreadsheet className="w-3.5 h-3.5 text-indigo-600 shrink-0" />
                        ) : (
                          <LayoutGrid className="w-3.5 h-3.5 text-amber-600 shrink-0" />
                        )}
                        <span className={`text-xs font-semibold truncate ${isAct ? 'text-indigo-900' : 'text-slate-800'}`}>
                          {item.name}
                        </span>
                      </div>
                      {!item.isBuiltin && (
                        <button
                          onClick={(e) => handleDelete(item.id, e)}
                          className="opacity-0 group-hover:opacity-100 text-slate-400 hover:text-rose-600"
                        >
                          <Trash2 className="w-3 h-3" />
                        </button>
                      )}
                    </div>
                    <p className="text-[11px] text-slate-500 line-clamp-2 mt-1 leading-snug">
                      {item.description || '自定义模板'}
                    </p>
                    <div className="mt-1.5 flex items-center gap-1.5 text-[10px]">
                      <span className="px-1.5 py-0.5 rounded bg-slate-100 text-slate-600 font-mono">{item.paper}</span>
                      {item.isBuiltin && <span className="px-1.5 py-0.5 rounded bg-emerald-50 text-emerald-700">官方样板</span>}
                    </div>
                  </div>
                );
              })}
            </div>

            {/* Bottom Import/Export + Explore Marketplace CTA */}
            <div className="p-2 border-t border-slate-100 space-y-1.5 bg-slate-50/70">
              <button
                onClick={() => setMarketOpen(true)}
                className="w-full py-1.5 rounded-lg bg-gradient-to-r from-amber-500 to-orange-500 hover:from-amber-600 hover:to-orange-600 text-white text-xs font-semibold flex items-center justify-center gap-1.5 shadow-2xs"
              >
                <Store className="w-3.5 h-3.5" /> 浏览 39 套行业模板市场
              </button>
              <div className="grid grid-cols-2 gap-1 text-[11px]">
                <label className="flex items-center justify-center gap-1 py-1 rounded border border-slate-200 bg-white hover:bg-slate-50 cursor-pointer text-slate-600">
                  <Upload className="w-3 h-3" /> 导入 JSON
                  <input type="file" accept=".json" className="hidden" onChange={(e) => e.target.files?.[0] && handleImportJSON(e.target.files[0])} />
                </label>
                <button onClick={handleExportJSON} className="flex items-center justify-center gap-1 py-1 rounded border border-slate-200 bg-white hover:bg-slate-50 text-slate-600">
                  <Download className="w-3 h-3" /> 导出 JSON
                </button>
              </div>
            </div>
          </aside>
        )}

        {/* Active Workspace View */}
        {tpl ? (
          viewMode === 'design' ? (
            tpl.mode === 'grid' ? (
              <GridDesigner template={tpl} onChange={updateTemplate} zoom={zoom} />
            ) : (
              <FormDesigner template={tpl} onChange={updateTemplate} onSnapshot={pushHistorySnapshot} zoom={zoom} />
            )
          ) : viewMode === 'preview' ? (
            <LayoutPreview templateId={activeId} template={tpl} zoom={zoom} agentOnline={agentOnline} />
          ) : (
            <div className="flex-1 flex flex-col bg-slate-950 p-4 overflow-hidden">
              <div className="flex items-center justify-between mb-2 text-xs">
                <span className="text-slate-400 font-mono">确定性 Git 友好模板源码 (.ig.json · Schema v1.0)</span>
                <button
                  onClick={() => {
                    try {
                      const parsed = JSON.parse(jsonDraft);
                      updateTemplate(parsed);
                      setJsonErr(null);
                      setViewMode('preview');
                    } catch (e) {
                      setJsonErr((e as Error).message);
                    }
                  }}
                  className="px-3 py-1 rounded bg-indigo-600 text-white font-medium hover:bg-indigo-500"
                >
                  应用 JSON 并预览
                </button>
              </div>
              {jsonErr && <div className="mb-2 text-xs text-rose-400 font-mono">JSON 语法错误：{jsonErr}</div>}
              <textarea
                value={jsonDraft}
                onChange={(e) => setJsonDraft(e.target.value)}
                spellCheck={false}
                className="flex-1 bg-slate-900 text-emerald-300 font-mono text-xs p-4 rounded-lg border border-slate-800 focus:outline-none resize-none"
              />
            </div>
          )
        ) : (
          <div className="flex-1 flex items-center justify-center text-slate-400 text-sm">正在加载墨格模板库...</div>
        )}
      </div>

      {/* Bottom Status Bar */}
      <footer className="h-7 shrink-0 bg-white border-t border-slate-200 px-3 flex items-center justify-between text-[11px] text-slate-500">
        <div className="flex items-center gap-3">
          <span>墨格 InkGrid v{serverVer} · Apache-2.0 (No-SaaS) 开源单二进制引擎 · 39 套行业模板市场 · AI 智能体</span>
          {statusMsg && <span className="text-indigo-600 font-medium">{statusMsg}</span>}
        </div>
        <div className="flex items-center gap-4">
          <div className="flex items-center gap-1.5" title="启动 bin/inkgrid-agent.exe 即可开启跨平台零水印静默直打（替代 Lodop）">
            <Printer className="w-3 h-3" />
            <span className={`w-2 h-2 rounded-full ${agentOnline ? 'bg-emerald-500' : 'bg-slate-300'}`} />
            <span>{agentOnline ? '静默打印代理在线' : '浏览器矢量打印模式'}</span>
          </div>
          <div className="flex items-center gap-1">
            <button onClick={() => setZoom((z) => Math.max(50, z - 10))} className="p-0.5 hover:bg-slate-100 rounded"><ZoomOut className="w-3.5 h-3.5" /></button>
            <span className="font-mono w-10 text-center">{zoom}%</span>
            <button onClick={() => setZoom((z) => Math.min(200, z + 10))} className="p-0.5 hover:bg-slate-100 rounded"><ZoomIn className="w-3.5 h-3.5" /></button>
          </div>
        </div>
      </footer>

      <MarketplaceModal
        open={marketOpen}
        onClose={() => setMarketOpen(false)}
        onInstalled={async (newId) => {
          await loadList(newId);
          setViewMode('preview');
          flash('已从模板市场一键安装到工作台，可立即编辑或导出！');
        }}
      />

      <AIAgentDrawer
        open={agentOpen}
        onClose={() => setAgentOpen(false)}
        currentTemplate={tpl}
        onApplyTemplate={async (nextTpl) => {
          if (tpl && nextTpl.name === tpl.name) {
            updateTemplate(nextTpl);
            setViewMode('preview');
            flash('智能体修改已应用到当前画布（支持 Ctrl+Z 撤销）');
          } else {
            const rec = await api.createTemplate(nextTpl);
            await loadList(rec.id);
            setViewMode('preview');
            flash(`智能体已新建并打开「${rec.name}」`);
          }
        }}
      />

      <DatasourceModal open={dsOpen} onClose={() => setDsOpen(false)} />

      <EmbedModal
        open={embedOpen}
        onClose={() => setEmbedOpen(false)}
        templateId={activeId}
        templateName={tpl?.name || ''}
      />

      <SaaSConsoleModal
        open={saasOpen}
        onClose={() => setSaasOpen(false)}
        activeTemplateId={activeId}
        onWorkspaceChanged={async (ws) => {
          setWorkspace(ws);
          await loadList();
          flash(`已切换租户工作空间「${ws.name}」(${ws.plan.toUpperCase()})`);
        }}
      />

      <ExcelBatchModal
        open={excelBatchOpen}
        onClose={() => setExcelBatchOpen(false)}
        templateId={activeId}
        templateName={tpl?.name || ''}
      />
    </div>
  );
}
