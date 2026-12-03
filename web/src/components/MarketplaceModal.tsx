import React, { useEffect, useState } from 'react';
import {
  Check,
  ExternalLink,
  FileSpreadsheet,
  LayoutGrid,
  Loader2,
  Plus,
  Search,
  Sparkles,
  Store,
  X,
} from 'lucide-react';
import { api } from '../api';

interface MarketItem {
  id: string;
  name: string;
  description: string;
  category: string;
  mode: 'grid' | 'form';
  paper: string;
  sizeLabel: string;
  tags: string[];
  featured: boolean;
}

interface Props {
  open: boolean;
  onClose: () => void;
  onInstalled: (templateId: string) => void;
}

const HOT_TAGS = ['补空行', '电子红章', '矢量图表', '套打', '条码', '二维码', '斜线表头', '条件高亮', '水印', '人民币大写'];

export const MarketplaceModal: React.FC<Props> = ({ open, onClose, onInstalled }) => {
  const [items, setItems] = useState<MarketItem[]>([]);
  const [categories, setCategories] = useState<{ name: string; count: number }[]>([]);
  const [total, setTotal] = useState(0);
  const [category, setCategory] = useState('全部');
  const [mode, setMode] = useState<'all' | 'grid' | 'form'>('all');
  const [tag, setTag] = useState('');
  const [query, setQuery] = useState('');
  const [loading, setLoading] = useState(false);
  const [installingId, setInstallingId] = useState<string | null>(null);
  const [installedIds, setInstalledIds] = useState<Set<string>>(new Set());

  useEffect(() => {
    if (!open) return;
    let active = true;
    setLoading(true);
    api
      .listMarketplace({
        category: category === '全部' ? undefined : category,
        mode: mode === 'all' ? undefined : mode,
        tag: tag || undefined,
        q: query.trim() || undefined,
      })
      .then((res) => {
        if (!active) return;
        setItems(res.items || []);
        setCategories(res.categories || []);
        setTotal(res.total || 0);
      })
      .finally(() => active && setLoading(false));
    return () => {
      active = false;
    };
  }, [open, category, mode, tag, query]);

  if (!open) return null;

  const handleInstall = async (id: string) => {
    setInstallingId(id);
    try {
      const rec = await api.installMarketplace(id);
      setInstalledIds((prev) => new Set(prev).add(id));
      onInstalled(rec.id);
      onClose();
    } finally {
      setInstallingId(null);
    }
  };

  return (
    <div className="fixed inset-0 z-50 bg-slate-900/50 backdrop-blur-[2px] flex items-center justify-center p-4">
      <div className="bg-slate-50 w-[1240px] max-w-full h-[90vh] rounded-2xl shadow-2xl border border-slate-200 flex flex-col overflow-hidden">
        {/* Marketplace Hero Header */}
        <div className="bg-white border-b border-slate-200 px-6 py-4 flex flex-wrap items-center justify-between gap-4">
          <div className="flex items-center gap-3">
            <div className="w-10 h-10 rounded-xl bg-gradient-to-br from-indigo-600 to-violet-600 text-white flex items-center justify-center shadow-sm">
              <Store className="w-5 h-5" />
            </div>
            <div>
              <div className="flex items-center gap-2">
                <h2 className="text-base font-bold text-slate-900">墨格行业模板市场</h2>
                <span className="px-2 py-0.5 text-[11px] font-semibold rounded-full bg-indigo-50 text-indigo-700 border border-indigo-200">
                  {total} 套开源可商用
                </span>
              </div>
              <p className="text-xs text-slate-500 mt-0.5">
                覆盖财务、进销存、物流标签、MES 制造、医疗 HIS、人力行政、红头公文等 10 大行业 · 每张缩略图均由纯 Go 引擎实时矢量渲染
              </p>
            </div>
          </div>

          <div className="flex items-center gap-2.5">
            <div className="relative w-72">
              <Search className="w-4 h-4 text-slate-400 absolute left-3 top-1/2 -translate-y-1/2" />
              <input
                value={query}
                onChange={(e) => setQuery(e.target.value)}
                placeholder="搜索发票、送货单、红头公文、BOM..."
                className="w-full pl-9 pr-3 py-2 text-xs rounded-lg border border-slate-200 bg-slate-50 focus:bg-white focus:outline-none focus:ring-2 focus:ring-indigo-500"
              />
            </div>
            <div className="flex bg-slate-100 p-0.5 rounded-lg text-xs font-medium">
              {([
                ['all', '全部'],
                ['grid', '中式报表'],
                ['form', '毫米套打'],
              ] as const).map(([k, lbl]) => (
                <button
                  key={k}
                  onClick={() => setMode(k)}
                  className={`px-2.5 py-1.5 rounded-md ${mode === k ? 'bg-white text-indigo-700 shadow-2xs' : 'text-slate-600'}`}
                >
                  {lbl}
                </button>
              ))}
            </div>
            <button onClick={onClose} className="p-2 rounded-lg text-slate-400 hover:bg-slate-100 hover:text-slate-700">
              <X className="w-5 h-5" />
            </button>
          </div>
        </div>

        {/* Category & Tag Filters */}
        <div className="bg-white/90 border-b border-slate-200 px-6 py-2.5 space-y-2">
          <div className="flex flex-wrap items-center gap-1.5">
            <button
              onClick={() => setCategory('全部')}
              className={`px-3 py-1 rounded-full text-xs font-medium transition-colors ${
                category === '全部' ? 'bg-slate-900 text-white' : 'bg-slate-100 text-slate-600 hover:bg-slate-200'
              }`}
            >
              全部行业 ({total})
            </button>
            {categories.map((c) => (
              <button
                key={c.name}
                onClick={() => setCategory(c.name)}
                className={`px-3 py-1 rounded-full text-xs font-medium transition-colors ${
                  category === c.name ? 'bg-indigo-600 text-white' : 'bg-slate-100 text-slate-600 hover:bg-slate-200'
                }`}
              >
                {c.name} ({c.count})
              </button>
            ))}
          </div>
          <div className="flex flex-wrap items-center gap-1.5 text-[11px]">
            <span className="text-slate-400 mr-1">特性筛选：</span>
            {HOT_TAGS.map((tg) => (
              <button
                key={tg}
                onClick={() => setTag((cur) => (cur === tg ? '' : tg))}
                className={`px-2 py-0.5 rounded border transition-colors ${
                  tag === tg ? 'bg-amber-50 border-amber-400 text-amber-800 font-semibold' : 'bg-white border-slate-200 text-slate-500 hover:border-indigo-300'
                }`}
              >
                #{tg}
              </button>
            ))}
            {tag && (
              <button onClick={() => setTag('')} className="text-indigo-600 hover:underline ml-1">
                清除标签
              </button>
            )}
          </div>
        </div>

        {/* Template Grid with Real Vector SVG Thumbnails */}
        <div className="flex-1 overflow-y-auto p-6">
          {loading && items.length === 0 ? (
            <div className="flex items-center justify-center py-24 text-slate-400 gap-2 text-sm">
              <Loader2 className="w-5 h-5 animate-spin" /> 正在加载模板市场...
            </div>
          ) : items.length === 0 ? (
            <div className="text-center py-24 text-slate-400 text-sm">
              未找到匹配模板，试试切换分类或使用 AI 智能体一句话生成专属模板！
            </div>
          ) : (
            <div className="grid grid-cols-1 sm:grid-cols-2 lg:grid-cols-3 xl:grid-cols-4 gap-4">
              {items.map((it) => (
                <div
                  key={it.id}
                  className="group bg-white rounded-xl border border-slate-200 hover:border-indigo-400 hover:shadow-lg transition-all flex flex-col overflow-hidden"
                >
                  {/* Real Live Pure-Go Vector SVG Thumbnail */}
                  <div className="relative h-44 bg-slate-100/90 border-b border-slate-100 p-3 flex items-center justify-center overflow-hidden">
                    <img
                      src={`/api/v1/marketplace/${it.id}/preview.svg`}
                      alt={it.name}
                      loading="lazy"
                      className="max-h-full max-w-full object-contain bg-white shadow-sm border border-slate-200/80 group-hover:scale-[1.03] transition-transform"
                    />
                    <span
                      className={`absolute top-2 left-2 text-[10px] font-semibold px-2 py-0.5 rounded-full shadow-2xs flex items-center gap-1 ${
                        it.mode === 'grid'
                          ? 'bg-indigo-600/90 text-white'
                          : 'bg-amber-600/90 text-white'
                      }`}
                    >
                      {it.mode === 'grid' ? <FileSpreadsheet className="w-2.5 h-2.5" /> : <LayoutGrid className="w-2.5 h-2.5" />}
                      {it.mode === 'grid' ? '网格报表' : '毫米套打'}
                    </span>
                    {it.featured && (
                      <span className="absolute top-2 right-2 text-[10px] font-semibold px-1.5 py-0.5 rounded bg-rose-500 text-white flex items-center gap-0.5">
                        <Sparkles className="w-2.5 h-2.5" /> 精选
                      </span>
                    )}
                  </div>

                  {/* Card Body */}
                  <div className="p-3.5 flex-1 flex flex-col">
                    <div className="flex items-center justify-between gap-1 text-[10px] text-slate-400 mb-1">
                      <span className="font-medium text-indigo-600">{it.category}</span>
                      <span className="font-mono">{it.sizeLabel}</span>
                    </div>
                    <h3 className="text-xs font-bold text-slate-900 line-clamp-1">{it.name}</h3>
                    <p className="text-[11px] text-slate-500 line-clamp-2 mt-1 leading-relaxed flex-1">
                      {it.description}
                    </p>
                    <div className="flex flex-wrap gap-1 mt-2">
                      {it.tags.slice(0, 3).map((tg) => (
                        <span key={tg} className="text-[10px] px-1.5 py-0.5 rounded bg-slate-100 text-slate-600">
                          {tg}
                        </span>
                      ))}
                    </div>

                    <div className="mt-3 pt-2.5 border-t border-slate-100 flex items-center gap-1.5">
                      <a
                        href={`/api/v1/marketplace/${it.id}/preview.pdf`}
                        target="_blank"
                        rel="noreferrer"
                        className="flex-1 py-1.5 rounded-lg border border-slate-200 hover:bg-slate-50 text-slate-700 text-[11px] font-medium flex items-center justify-center gap-1"
                      >
                        <ExternalLink className="w-3 h-3" /> 预览 PDF
                      </a>
                      <button
                        disabled={installingId === it.id}
                        onClick={() => handleInstall(it.id)}
                        className="flex-1 py-1.5 rounded-lg bg-indigo-600 hover:bg-indigo-700 text-white text-[11px] font-semibold flex items-center justify-center gap-1 disabled:opacity-50"
                      >
                        {installingId === it.id ? (
                          <Loader2 className="w-3 h-3 animate-spin" />
                        ) : installedIds.has(it.id) ? (
                          <Check className="w-3 h-3" />
                        ) : (
                          <Plus className="w-3 h-3" />
                        )}
                        一键使用
                      </button>
                    </div>
                  </div>
                </div>
              ))}
            </div>
          )}
        </div>
      </div>
    </div>
  );
};
