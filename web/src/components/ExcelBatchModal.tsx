import React, { useEffect, useState } from 'react';
import {
  ArrowRight,
  CheckCircle2,
  Download,
  FileSpreadsheet,
  Loader2,
  Printer,
  Sparkles,
  Upload,
  X,
} from 'lucide-react';
import { api, type ExcelBatchPreview } from '../api';

interface Props {
  open: boolean;
  onClose: () => void;
  templateId: string;
  templateName: string;
}

export const ExcelBatchModal: React.FC<Props> = ({ open, onClose, templateId, templateName }) => {
  const [file, setFile] = useState<File | null>(null);
  const [preview, setPreview] = useState<ExcelBatchPreview | null>(null);
  const [mapping, setMapping] = useState<Record<string, string>>({});
  const [offsetX, setOffsetX] = useState(0);
  const [offsetY, setOffsetY] = useState(0);
  const [parsing, setParsing] = useState(false);
  const [rendering, setRendering] = useState(false);
  const [err, setErr] = useState<string | null>(null);
  const [pdfUrl, setPdfUrl] = useState<string | null>(null);
  const [pdfStats, setPdfStats] = useState<{ pages: number; rows: number } | null>(null);

  useEffect(() => {
    if (!open) {
      if (pdfUrl) URL.revokeObjectURL(pdfUrl);
      setPdfUrl(null);
      setPdfStats(null);
      setErr(null);
    }
  }, [open]);

  if (!open) return null;

  const inspectFile = async (f: File) => {
    setErr(null);
    setParsing(true);
    setFile(f);
    if (pdfUrl) {
      URL.revokeObjectURL(pdfUrl);
      setPdfUrl(null);
    }
    try {
      const pv = await api.previewExcelBatch(templateId, f);
      setPreview(pv);
      setMapping(pv.autoMapping || {});
    } catch (e) {
      setErr((e as Error).message);
      setPreview(null);
    } finally {
      setParsing(false);
    }
  };

  // Zero-friction 1-click demo: fetches template's own sample.csv and feeds it straight into preview!
  const loadDemoCSV = async () => {
    setErr(null);
    setParsing(true);
    try {
      const resp = await fetch(`/api/v1/templates/${templateId}/sample.csv`);
      if (!resp.ok) throw new Error('获取示例数据失败');
      const blob = await resp.blob();
      const demoFile = new File([blob], `${templateName || 'sample'}_3行试跑.csv`, { type: 'text/csv' });
      await inspectFile(demoFile);
    } catch (e) {
      setErr((e as Error).message);
      setParsing(false);
    }
  };

  const handleGenerateBatchPDF = async () => {
    if (!file) return;
    setErr(null);
    setRendering(true);
    try {
      const res = await api.renderExcelBatchPDF(templateId, file, {
        mapping,
        datasetName: preview?.primaryDS,
        offsetX,
        offsetY,
      });
      if (pdfUrl) URL.revokeObjectURL(pdfUrl);
      const url = URL.createObjectURL(res.blob);
      setPdfUrl(url);
      setPdfStats({ pages: res.pages, rows: res.rows });
    } catch (e) {
      setErr((e as Error).message);
    } finally {
      setRendering(false);
    }
  };

  const handleDownloadPDF = () => {
    if (!pdfUrl) return;
    const a = document.createElement('a');
    a.href = pdfUrl;
    a.download = `${templateName || 'batch'}_批量套打_${pdfStats?.rows || 1}份.pdf`;
    a.click();
  };

  return (
    <div className="fixed inset-0 z-50 bg-slate-900/50 backdrop-blur-xs flex items-center justify-center p-4">
      <div className="bg-white rounded-2xl shadow-2xl border border-slate-200 w-full max-w-5xl max-h-[90vh] flex flex-col overflow-hidden">
        {/* Header */}
        <div className="px-5 py-3.5 border-b border-slate-200 flex items-center justify-between bg-gradient-to-r from-emerald-600 to-teal-600 text-white">
          <div className="flex items-center gap-2.5">
            <div className="w-8 h-8 rounded-lg bg-white/15 flex items-center justify-center">
              <FileSpreadsheet className="w-4 h-4 text-white" />
            </div>
            <div>
              <div className="font-bold text-sm">Excel / CSV 一键批量套打引擎</div>
              <div className="text-[11px] text-emerald-100">
                当前模板：<b>{templateName}</b> · 每一行数据自动生成一页矢量单据，合并为一个多页 PDF 极速打印
              </div>
            </div>
          </div>
          <button onClick={onClose} className="p-1.5 rounded-lg hover:bg-white/15 text-emerald-50">
            <X className="w-4 h-4" />
          </button>
        </div>

        {/* Body */}
        <div className="flex-1 overflow-y-auto p-5 space-y-4">
          {err && (
            <div className="p-3 rounded-xl bg-rose-50 border border-rose-200 text-rose-700 text-xs font-medium">
              {err}
            </div>
          )}

          {/* Step 1: Upload or 1-Click Sample */}
          <div className="grid grid-cols-1 md:grid-cols-3 gap-3">
            <div className="rounded-xl border border-slate-200 p-3.5 bg-slate-50/70 flex flex-col justify-between">
              <div>
                <div className="text-xs font-bold text-slate-800">① 获取标准表头</div>
                <p className="text-[11px] text-slate-500 mt-1">
                  自动提取当前模板的所有绑定字段，导出 UTF-8 防乱码示例 CSV，可直接用 Excel 填入几百行数据。
                </p>
              </div>
              <button
                onClick={() => api.downloadSampleCSV(templateId, templateName)}
                className="mt-3 w-full py-1.5 rounded-lg border border-slate-300 bg-white hover:bg-slate-100 text-slate-700 text-xs font-semibold flex items-center justify-center gap-1.5"
              >
                <Download className="w-3.5 h-3.5 text-emerald-600" /> 下载模板示例 CSV
              </button>
            </div>

            <label className="rounded-xl border-2 border-dashed border-emerald-300 bg-emerald-50/40 hover:bg-emerald-50 p-3.5 flex flex-col items-center justify-center text-center cursor-pointer transition-colors">
              <Upload className="w-6 h-6 text-emerald-600 mb-1.5" />
              <div className="text-xs font-bold text-emerald-900">
                {file ? file.name : '② 点击上传 .xlsx 或 .csv 表格'}
              </div>
              <div className="text-[11px] text-emerald-700/80 mt-0.5">
                自动识别表头、中文数值与字段映射
              </div>
              <input
                type="file"
                accept=".xlsx,.csv"
                className="hidden"
                onChange={(e) => {
                  const f = e.target.files?.[0];
                  if (f) inspectFile(f);
                  e.target.value = '';
                }}
              />
            </label>

            <div className="rounded-xl border border-indigo-200 bg-indigo-50/40 p-3.5 flex flex-col justify-between">
              <div>
                <div className="text-xs font-bold text-indigo-900 flex items-center gap-1">
                  <Sparkles className="w-3.5 h-3.5 text-indigo-600" /> 零门槛直接试跑
                </div>
                <p className="text-[11px] text-indigo-800/80 mt-1">
                  手头暂时没有 Excel？点击下方一键载入 3 条内置仿真业务数据，立刻体验多页批量合单 PDF。
                </p>
              </div>
              <button
                onClick={loadDemoCSV}
                disabled={parsing}
                className="mt-3 w-full py-1.5 rounded-lg bg-indigo-600 hover:bg-indigo-700 text-white text-xs font-semibold flex items-center justify-center gap-1.5"
              >
                {parsing ? <Loader2 className="w-3.5 h-3.5 animate-spin" /> : <Sparkles className="w-3.5 h-3.5" />}
                一键载入 3 行示例试跑
              </button>
            </div>
          </div>

          {/* Step 2: Preview & Column Mapping */}
          {preview && (
            <div className="rounded-xl border border-slate-200 overflow-hidden">
              <div className="px-4 py-2.5 bg-slate-50 border-b border-slate-200 flex flex-wrap items-center justify-between gap-2 text-xs">
                <div className="flex items-center gap-2">
                  <CheckCircle2 className="w-4 h-4 text-emerald-600" />
                  <span className="font-semibold text-slate-800">
                    已解析 <b>{preview.totalRows}</b> 行数据（共 {preview.headers.length} 列）
                  </span>
                  <span className="text-[11px] px-2 py-0.5 rounded-full bg-white border border-slate-200 text-slate-600">
                    当前套餐单批上限：{preview.maxBatchSize} 份
                  </span>
                </div>
                <div className="flex items-center gap-2 text-[11px]">
                  <span className="text-slate-500">套打偏移(mm)：</span>
                  <label className="flex items-center gap-1">
                    X
                    <input
                      type="number"
                      step="0.5"
                      value={offsetX}
                      onChange={(e) => setOffsetX(Number(e.target.value))}
                      className="w-14 rounded border border-slate-300 px-1.5 py-0.5 font-mono bg-white"
                    />
                  </label>
                  <label className="flex items-center gap-1">
                    Y
                    <input
                      type="number"
                      step="0.5"
                      value={offsetY}
                      onChange={(e) => setOffsetY(Number(e.target.value))}
                      className="w-14 rounded border border-slate-300 px-1.5 py-0.5 font-mono bg-white"
                    />
                  </label>
                </div>
              </div>

              {/* Field Mapping Chips */}
              {preview.templateFields.length > 0 && (
                <div className="p-3 bg-white border-b border-slate-100">
                  <div className="text-[11px] font-semibold text-slate-600 mb-2">
                    自动字段映射（模板字段 <ArrowRight className="w-3 h-3 inline mx-0.5" /> 表格列名，数据集：{preview.primaryDS}）
                  </div>
                  <div className="grid grid-cols-2 md:grid-cols-4 gap-2">
                    {preview.templateFields.slice(0, 12).map((tf) => (
                      <div key={tf} className="flex items-center gap-1.5 text-[11px] bg-slate-50 border border-slate-200 rounded-lg px-2 py-1">
                        <span className="font-mono text-indigo-700 truncate flex-1" title={tf}>{tf}</span>
                        <select
                          value={mapping[tf] || ''}
                          onChange={(e) => setMapping((prev) => ({ ...prev, [tf]: e.target.value }))}
                          className="rounded border border-slate-200 bg-white px-1 py-0.5 text-[10px] max-w-[95px]"
                        >
                          <option value="">(保持默认)</option>
                          {preview.headers.map((h) => (
                            <option key={h} value={h}>{h}</option>
                          ))}
                        </select>
                      </div>
                    ))}
                  </div>
                </div>
              )}

              {/* Data Table Preview */}
              <div className="overflow-x-auto max-h-40">
                <table className="w-full text-[11px]">
                  <thead className="bg-slate-50 text-slate-500">
                    <tr>
                      <th className="px-2.5 py-1.5 text-left font-mono">#</th>
                      {preview.headers.map((h) => (
                        <th key={h} className="px-2.5 py-1.5 text-left font-semibold whitespace-nowrap">{h}</th>
                      ))}
                    </tr>
                  </thead>
                  <tbody className="divide-y divide-slate-100">
                    {preview.previewRows.map((r, idx) => (
                      <tr key={idx}>
                        <td className="px-2.5 py-1.5 font-mono text-slate-400">{idx + 1}</td>
                        {preview.headers.map((h) => (
                          <td key={h} className="px-2.5 py-1.5 text-slate-700 whitespace-nowrap max-w-[160px] truncate">
                            {String(r[h] ?? '')}
                          </td>
                        ))}
                      </tr>
                    ))}
                  </tbody>
                </table>
              </div>

              <div className="px-4 py-3 bg-slate-50 border-t border-slate-200 flex items-center justify-between">
                <span className="text-[11px] text-slate-500">
                  纯 Go 矢量合单引擎共享同一份中文字体子集，百页单据毫秒级出稿。
                </span>
                <button
                  onClick={handleGenerateBatchPDF}
                  disabled={rendering}
                  className="px-5 py-2 rounded-xl bg-emerald-600 hover:bg-emerald-700 disabled:opacity-60 text-white text-xs font-bold flex items-center gap-1.5 shadow-sm"
                >
                  {rendering ? <Loader2 className="w-4 h-4 animate-spin" /> : <Printer className="w-4 h-4" />}
                  {rendering ? '正在极速合单渲染...' : `一键批量生成 ${preview.totalRows} 份合并 PDF`}
                </button>
              </div>
            </div>
          )}

          {/* Step 3: Live Multi-Page PDF Preview */}
          {pdfUrl && pdfStats && (
            <div className="rounded-xl border border-emerald-300 overflow-hidden bg-slate-900">
              <div className="px-4 py-2.5 bg-emerald-950 text-emerald-100 flex items-center justify-between text-xs">
                <span className="font-semibold">
                  ✅ 批量生成完成：共处理 <b>{pdfStats.rows}</b> 行数据，输出 <b>{pdfStats.pages}</b> 页合并矢量 PDF
                </span>
                <button
                  onClick={handleDownloadPDF}
                  className="px-3 py-1 rounded-lg bg-emerald-500 hover:bg-emerald-400 text-slate-950 font-bold text-xs flex items-center gap-1"
                >
                  <Download className="w-3.5 h-3.5" /> 下载合并 PDF
                </button>
              </div>
              <iframe src={pdfUrl} title="Excel Batch PDF Preview" className="w-full h-[380px] bg-white" />
            </div>
          )}
        </div>
      </div>
    </div>
  );
};
