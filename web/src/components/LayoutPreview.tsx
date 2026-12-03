import React, { useEffect, useState } from 'react';
import {
  ChevronLeft,
  ChevronRight,
  Code2,
  Download,
  FileSpreadsheet,
  Layers,
  Printer,
  RefreshCw,
  SlidersHorizontal,
} from 'lucide-react';
import { api, printAgent } from '../api';
import type { LayoutDocument, Template } from '../types';

interface Props {
  templateId: string;
  template: Template;
  zoom: number;
  agentOnline: boolean;
}

export const LayoutPreview: React.FC<Props> = ({ templateId, template, zoom, agentOnline }) => {
  const [doc, setDoc] = useState<LayoutDocument | null>(null);
  const [svgMarkup, setSvgMarkup] = useState<string>('');
  const [page, setPage] = useState(1);
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [offsetX, setOffsetX] = useState(0);
  const [offsetY, setOffsetY] = useState(0);
  const [showDataBox, setShowDataBox] = useState(false);
  const [customJson, setCustomJson] = useState('');
  const [printers, setPrinters] = useState<{ name: string; calibration: { offsetXMm: number; offsetYMm: number } }[]>([]);
  const [selectedPrinter, setSelectedPrinter] = useState('');
  const [toast, setToast] = useState<string | null>(null);

  useEffect(() => {
    // Initialize editable Push JSON sandbox from template's sampleData
    const sample: Record<string, unknown> = {};
    for (const ds of template.datasets || []) {
      if (ds.sampleData && ds.sampleData.length > 0) {
        sample[ds.name] = ds.sampleData;
      }
    }
    setCustomJson(JSON.stringify(sample, null, 2));
    setPage(1);
  }, [template.name, template.mode]);

  useEffect(() => {
    if (agentOnline) {
      printAgent.listPrinters().then((list) => {
        setPrinters(list);
        if (list.length > 0 && !selectedPrinter) {
          setSelectedPrinter(list[0].name);
        }
      }).catch(() => {});
    }
  }, [agentOnline]);

  const parsedPushData = (): Record<string, unknown> | undefined => {
    if (!showDataBox || !customJson.trim()) return undefined;
    try {
      return JSON.parse(customJson);
    } catch {
      return undefined;
    }
  };

  const renderNow = async (targetPage = page) => {
    setLoading(true);
    setError(null);
    try {
      const ds = parsedPushData();
      const [ir, svg] = await Promise.all([
        api.renderInlineIR(template, ds, { x: offsetX, y: offsetY }),
        api.renderInlineSVG(template, targetPage, ds, { x: offsetX, y: offsetY }),
      ]);
      setDoc(ir);
      setSvgMarkup(svg);
      if (targetPage > ir.pages.length) setPage(1);
    } catch (e) {
      setError((e as Error).message);
    } finally {
      setLoading(false);
    }
  };

  useEffect(() => {
    renderNow(page);
  }, [template, page, offsetX, offsetY]);

  const notify = (msg: string) => {
    setToast(msg);
    setTimeout(() => setToast(null), 3200);
  };

  const handleExport = async (fmt: 'pdf' | 'xlsx') => {
    try {
      const blob = await api.renderInlineBinary(template, fmt, parsedPushData(), { x: offsetX, y: offsetY });
      const url = URL.createObjectURL(blob);
      const a = document.createElement('a');
      a.href = url;
      a.download = `${template.name || 'inkgrid'}.${fmt}`;
      a.click();
      setTimeout(() => URL.revokeObjectURL(url), 10000);
      notify(`已导出矢量 ${fmt.toUpperCase()}（${(blob.size / 1024).toFixed(1)} KB）`);
    } catch (e) {
      setError((e as Error).message);
    }
  };

  const handleBatchPDF = async () => {
    if (!templateId) return;
    try {
      const sample: Record<string, unknown> = {};
      for (const ds of template.datasets || []) {
        if (ds.sampleData && ds.sampleData.length > 0) sample[ds.name] = ds.sampleData;
      }
      // Generate 5 merged copies demonstrating shared-font multi-document batch PDF
      const batchItems = Array.from({ length: 5 }, () => ({ datasets: sample }));
      const t0 = performance.now();
      const { blob, pages } = await api.renderBatchPDF(templateId, batchItems);
      const ms = Math.round(performance.now() - t0);
      const url = URL.createObjectURL(blob);
      const a = document.createElement('a');
      a.href = url;
      a.download = `${template.name || 'inkgrid'}-批量合单(${pages}页).pdf`;
      a.click();
      setTimeout(() => URL.revokeObjectURL(url), 10000);
      notify(`批量合单完成：5 份单据合并为 ${pages} 页矢量 PDF（仅 ${(blob.size / 1024).toFixed(1)} KB · 耗时 ${ms}ms）`);
    } catch (e) {
      setError((e as Error).message);
    }
  };

  const handlePrint = async () => {
    try {
      const pdfBlob = await api.renderInlineBinary(template, 'pdf', parsedPushData(), { x: offsetX, y: offsetY });
      if (agentOnline && selectedPrinter) {
        await printAgent.silentPrintPDF(pdfBlob, selectedPrinter, 1);
        notify(`已通过 inkgrid-agent 静默送印至：${selectedPrinter}`);
        return;
      }
      // Graceful fallback: vector PDF in hidden iframe print dialog
      const url = URL.createObjectURL(pdfBlob);
      const iframe = document.createElement('iframe');
      iframe.style.display = 'none';
      iframe.src = url;
      document.body.appendChild(iframe);
      iframe.onload = () => {
        iframe.contentWindow?.print();
        setTimeout(() => {
          document.body.removeChild(iframe);
          URL.revokeObjectURL(url);
        }, 60000);
      };
    } catch (e) {
      setError((e as Error).message);
    }
  };

  const curPage = doc?.pages?.[page - 1];

  return (
    <div className="flex flex-1 min-h-0 flex-col">
      {/* Preview Toolbar */}
      <div className="bg-white border-b border-slate-200 px-4 py-2 flex flex-wrap items-center justify-between gap-3 text-xs">
        <div className="flex items-center gap-3">
          <div className="flex items-center gap-1 bg-slate-100 rounded-md p-0.5">
            <button
              disabled={page <= 1}
              onClick={() => setPage((p) => Math.max(1, p - 1))}
              className="p-1 rounded hover:bg-white disabled:opacity-40"
            >
              <ChevronLeft className="w-3.5 h-3.5" />
            </button>
            <span className="px-2 font-mono font-medium text-slate-700">
              {page} / {doc?.pages.length || 1} 页
            </span>
            <button
              disabled={!doc || page >= doc.pages.length}
              onClick={() => setPage((p) => Math.min(doc?.pages.length || 1, p + 1))}
              className="p-1 rounded hover:bg-white disabled:opacity-40"
            >
              <ChevronRight className="w-3.5 h-3.5" />
            </button>
          </div>

          {doc && (
            <span className="text-slate-500">
              引擎耗时 <strong className="text-emerald-600 font-mono">{doc.stats.durationMs}ms</strong>
              {curPage && ` · ${curPage.widthMm}×${curPage.heightMm}mm`}
            </span>
          )}
        </div>

        {/* Live Hardware Print Offset Calibrator */}
        <div className="flex items-center gap-2">
          <span className="text-slate-500 flex items-center gap-1">
            <SlidersHorizontal className="w-3.5 h-3.5" /> 套打偏移(mm):
          </span>
          <label className="flex items-center gap-1">
            <span className="text-slate-400">X</span>
            <input
              type="number"
              step="0.2"
              value={offsetX}
              onChange={(e) => setOffsetX(Number(e.target.value))}
              className="w-14 rounded border border-slate-200 px-1.5 py-0.5 font-mono text-center"
            />
          </label>
          <label className="flex items-center gap-1">
            <span className="text-slate-400">Y</span>
            <input
              type="number"
              step="0.2"
              value={offsetY}
              onChange={(e) => setOffsetY(Number(e.target.value))}
              className="w-14 rounded border border-slate-200 px-1.5 py-0.5 font-mono text-center"
            />
          </label>

          <button
            onClick={() => setShowDataBox((v) => !v)}
            className={`px-2.5 py-1 rounded-md border flex items-center gap-1 ${showDataBox ? 'bg-indigo-50 border-indigo-300 text-indigo-700' : 'border-slate-200 text-slate-600 hover:bg-slate-50'}`}
          >
            <Code2 className="w-3.5 h-3.5" /> 注入 JSON 数据
          </button>

          {agentOnline && printers.length > 0 && (
            <select
              value={selectedPrinter}
              onChange={(e) => {
                setSelectedPrinter(e.target.value);
                const found = printers.find((p) => p.name === e.target.value);
                if (found?.calibration) {
                  setOffsetX(found.calibration.offsetXMm);
                  setOffsetY(found.calibration.offsetYMm);
                }
              }}
              className="rounded-md border border-emerald-300 bg-emerald-50 text-emerald-800 px-2 py-1"
            >
              {printers.map((p) => (
                <option key={p.name} value={p.name}>🖨 {p.name}</option>
              ))}
            </select>
          )}

          <button
            onClick={handlePrint}
            className="px-3 py-1 rounded-md bg-slate-900 text-white hover:bg-slate-800 flex items-center gap-1 font-medium"
          >
            <Printer className="w-3.5 h-3.5" /> {agentOnline ? '静默直打' : '矢量打印'}
          </button>
          <button
            onClick={() => handleExport('pdf')}
            className="px-3 py-1 rounded-md bg-indigo-600 text-white hover:bg-indigo-700 flex items-center gap-1 font-medium"
          >
            <Download className="w-3.5 h-3.5" /> 导出 PDF
          </button>
          {templateId && (
            <button
              onClick={handleBatchPDF}
              title="一次将 5 份单据合并为 1 份多页矢量 PDF（共享中文字体子集）"
              className="px-2.5 py-1 rounded-md bg-violet-600 text-white hover:bg-violet-700 flex items-center gap-1 font-medium"
            >
              <Layers className="w-3.5 h-3.5" /> 批量合单(5份)
            </button>
          )}
          {template.mode === 'grid' && (
            <button
              onClick={() => handleExport('xlsx')}
              className="px-3 py-1 rounded-md bg-emerald-600 text-white hover:bg-emerald-700 flex items-center gap-1 font-medium"
            >
              <FileSpreadsheet className="w-3.5 h-3.5" /> 导出 Excel
            </button>
          )}
        </div>
      </div>

      {toast && (
        <div className="bg-emerald-600 text-white text-xs px-4 py-1.5 text-center font-medium">
          {toast}
        </div>
      )}
      {error && (
        <div className="bg-rose-50 border-b border-rose-200 text-rose-700 text-xs px-4 py-2">
          渲染错误：{error}
        </div>
      )}

      <div className="flex flex-1 min-h-0 overflow-hidden">
        {showDataBox && (
          <div className="w-80 shrink-0 border-r border-slate-200 bg-white flex flex-col">
            <div className="px-3 py-2 border-b border-slate-100 flex items-center justify-between text-xs">
              <span className="font-semibold text-slate-700">无状态 Push JSON 测试数据</span>
              <button
                onClick={() => renderNow(1)}
                className="px-2 py-0.5 rounded bg-indigo-600 text-white flex items-center gap-1"
              >
                <RefreshCw className="w-3 h-3" /> 实时重算
              </button>
            </div>
            <textarea
              value={customJson}
              onChange={(e) => setCustomJson(e.target.value)}
              className="flex-1 p-3 font-mono text-[11px] text-slate-700 resize-none focus:outline-none"
            />
          </div>
        )}

        {/* Paper Viewport */}
        <div className="flex-1 overflow-auto ig-canvas-bg p-8 flex justify-center items-start">
          {loading && !svgMarkup ? (
            <div className="text-sm text-slate-500 py-20">正在由纯 Go 物理排版引擎计算...</div>
          ) : (
            <div
              className="bg-white shadow-xl border border-slate-200 transition-transform origin-top"
              style={{ transform: `scale(${zoom / 100})` }}
              dangerouslySetInnerHTML={{ __html: svgMarkup }}
            />
          )}
        </div>
      </div>
    </div>
  );
};
