import React, { useState } from 'react';
import { CheckCircle2, ImagePlus, Loader2, Sparkles, X } from 'lucide-react';
import { api } from '../api';
import type { Mode, Template } from '../types';

const PRESETS = [
  { label: 'DeepSeek', baseUrl: 'https://api.deepseek.com/v1', model: 'deepseek-chat' },
  { label: '通义千问 (百炼)', baseUrl: 'https://dashscope.aliyuncs.com/compatible-mode/v1', model: 'qwen-plus' },
  { label: 'OpenAI GPT-4o', baseUrl: 'https://api.openai.com/v1', model: 'gpt-4o' },
  { label: '本地 Ollama', baseUrl: 'http://127.0.0.1:11434/v1', model: 'qwen2.5:14b' },
];

interface Props {
  open: boolean;
  onClose: () => void;
  currentTemplate: Template | null;
  onGenerated: (tpl: Template) => void;
}

export const AICopilotDrawer: React.FC<Props> = ({ open, onClose, currentTemplate, onGenerated }) => {
  const [baseUrl, setBaseUrl] = useState(() => localStorage.getItem('ig_ai_base') || PRESETS[0].baseUrl);
  const [model, setModel] = useState(() => localStorage.getItem('ig_ai_model') || PRESETS[0].model);
  const [apiKey, setApiKey] = useState(() => localStorage.getItem('ig_ai_key') || '');
  const [mode, setMode] = useState<Mode>(currentTemplate?.mode || 'grid');
  const [editCurrent, setEditCurrent] = useState(false);
  const [prompt, setPrompt] = useState('');
  const [imageDataUri, setImageDataUri] = useState<string>('');
  const [stages, setStages] = useState<{ stage: string; message: string }[]>([]);
  const [running, setRunning] = useState(false);
  const [err, setErr] = useState<string | null>(null);

  if (!open) return null;

  const saveKeyPrefs = (b: string, m: string, k: string) => {
    localStorage.setItem('ig_ai_base', b);
    localStorage.setItem('ig_ai_model', m);
    localStorage.setItem('ig_ai_key', k);
  };

  const handleImageFile = (file: File) => {
    const reader = new FileReader();
    reader.onload = () => setImageDataUri(String(reader.result || ''));
    reader.readAsDataURL(file);
  };

  const handleGenerate = async () => {
    if (!prompt.trim() && !imageDataUri) return;
    saveKeyPrefs(baseUrl, model, apiKey);
    setRunning(true);
    setErr(null);
    setStages([{ stage: 'start', message: '正在连接 BYOK 大模型...' }]);
    try {
      const res = await api.aiGenerateSSE(
        {
          provider: { baseUrl, apiKey, model },
          prompt: prompt.trim() || '请精准还原上传图片中的所有表格/字段布局为可编辑模板',
          mode,
          imageDataUri: imageDataUri || undefined,
          currentTemplate: editCurrent && currentTemplate ? currentTemplate : undefined,
        },
        (ev) => setStages((prev) => [...prev, ev]),
      );
      onGenerated(res.template);
      onClose();
    } catch (e) {
      setErr((e as Error).message);
    } finally {
      setRunning(false);
    }
  };

  return (
    <div className="fixed inset-0 z-50 flex justify-end bg-slate-900/30 backdrop-blur-[1px]">
      <div className="w-[420px] max-w-full bg-white h-full shadow-2xl flex flex-col border-l border-slate-200">
        <div className="px-4 py-3 border-b border-slate-200 flex items-center justify-between">
          <div className="flex items-center gap-2 font-semibold text-slate-900 text-sm">
            <Sparkles className="w-4 h-4 text-indigo-600" />
            AI 制表与单据识图 Copilot (BYOK)
          </div>
          <button onClick={onClose} className="p-1 text-slate-400 hover:text-slate-700 rounded">
            <X className="w-4 h-4" />
          </button>
        </div>

        <div className="flex-1 overflow-y-auto p-4 space-y-4 text-xs">
          {/* BYOK Model Config */}
          <div className="p-3 rounded-lg bg-slate-50 border border-slate-200 space-y-2.5">
            <div className="flex items-center justify-between">
              <span className="font-semibold text-slate-700">模型配置（纯本地存储 Key，零抽成）</span>
            </div>
            <div className="flex flex-wrap gap-1">
              {PRESETS.map((p) => (
                <button
                  key={p.label}
                  onClick={() => { setBaseUrl(p.baseUrl); setModel(p.model); }}
                  className={`px-2 py-0.5 rounded border text-[11px] ${baseUrl === p.baseUrl ? 'bg-indigo-600 text-white border-indigo-600' : 'bg-white border-slate-200 text-slate-600'}`}
                >
                  {p.label}
                </button>
              ))}
            </div>
            <div className="grid grid-cols-2 gap-2">
              <input
                value={baseUrl}
                onChange={(e) => setBaseUrl(e.target.value)}
                placeholder="OpenAI 兼容 Base URL"
                className="rounded border border-slate-200 bg-white px-2 py-1.5 font-mono text-[11px]"
              />
              <input
                value={model}
                onChange={(e) => setModel(e.target.value)}
                placeholder="模型名 (如 deepseek-chat)"
                className="rounded border border-slate-200 bg-white px-2 py-1.5 font-mono text-[11px]"
              />
            </div>
            <input
              type="password"
              value={apiKey}
              onChange={(e) => setApiKey(e.target.value)}
              placeholder="输入你的 API Key (sk-...)"
              className="w-full rounded border border-slate-200 bg-white px-2 py-1.5 font-mono text-[11px]"
            />
          </div>

          {/* Mode & Edit Toggle */}
          <div className="flex items-center justify-between gap-2">
            <div className="flex rounded-md border border-slate-200 overflow-hidden">
              <button
                onClick={() => setMode('grid')}
                className={`px-3 py-1.5 font-medium ${mode === 'grid' ? 'bg-indigo-600 text-white' : 'bg-white text-slate-600'}`}
              >
                中式网格报表
              </button>
              <button
                onClick={() => setMode('form')}
                className={`px-3 py-1.5 font-medium ${mode === 'form' ? 'bg-indigo-600 text-white' : 'bg-white text-slate-600'}`}
              >
                毫米级单据套打
              </button>
            </div>
            {currentTemplate && (
              <label className="flex items-center gap-1.5 text-slate-600 cursor-pointer">
                <input type="checkbox" checked={editCurrent} onChange={(e) => setEditCurrent(e.target.checked)} />
                <span>在当前模板上修改</span>
              </label>
            )}
          </div>

          {/* Multimodal Image Upload */}
          <div>
            <label className="block font-medium text-slate-700 mb-1.5">上传纸质单据 / Excel 截图（可选，识图还原）</label>
            <label className="flex flex-col items-center justify-center p-3 rounded-lg border-2 border-dashed border-slate-200 hover:border-indigo-400 cursor-pointer bg-slate-50/50">
              {imageDataUri ? (
                <div className="relative w-full">
                  <img src={imageDataUri} alt="preview" className="max-h-36 mx-auto rounded border border-slate-200" />
                  <button
                    onClick={(e) => { e.preventDefault(); setImageDataUri(''); }}
                    className="absolute top-1 right-1 bg-slate-900/70 text-white rounded-full p-0.5"
                  >
                    <X className="w-3 h-3" />
                  </button>
                </div>
              ) : (
                <div className="flex items-center gap-2 text-slate-500 py-1">
                  <ImagePlus className="w-4 h-4 text-indigo-500" />
                  <span>点击上传发票/快递单/报表照片，AI 自动提取结构并挂载底图</span>
                </div>
              )}
              <input type="file" accept="image/*" className="hidden" onChange={(e) => e.target.files?.[0] && handleImageFile(e.target.files[0])} />
            </label>
          </div>

          {/* Prompt */}
          <div>
            <label className="block font-medium text-slate-700 mb-1.5">描述你要生成的报表或套打单据</label>
            <textarea
              rows={4}
              value={prompt}
              onChange={(e) => setPrompt(e.target.value)}
              placeholder="例如：帮我做一个按部门和月份交叉统计的费用报销汇总表，带斜线表头、每行合计、总计人民币大写，金额大于 5 万自动标红。"
              className="w-full rounded-lg border border-slate-200 p-2.5 focus:outline-none focus:ring-2 focus:ring-indigo-500"
            />
            <div className="mt-1.5 flex flex-wrap gap-1">
              {[
                'A4 采购入库单，每页固定8行补空行+人民币大写',
                '100×150mm 仓库货架条码标签+二维码',
                '按大区和产品线动态交叉销售表+斜线表头',
              ].map((ex) => (
                <button
                  key={ex}
                  onClick={() => setPrompt(ex)}
                  className="text-[11px] px-2 py-0.5 rounded bg-indigo-50 text-indigo-700 hover:bg-indigo-100"
                >
                  {ex}
                </button>
              ))}
            </div>
          </div>

          {/* Self-repair verification timeline */}
          {stages.length > 0 && (
            <div className="p-3 rounded-lg bg-slate-900 text-slate-100 space-y-1.5 font-mono text-[11px]">
              {stages.map((st, idx) => (
                <div key={idx} className="flex items-start gap-2">
                  {st.stage === 'done' ? (
                    <CheckCircle2 className="w-3.5 h-3.5 text-emerald-400 shrink-0 mt-0.5" />
                  ) : (
                    <span className="text-indigo-400 shrink-0">›</span>
                  )}
                  <span>{st.message}</span>
                </div>
              ))}
            </div>
          )}

          {err && (
            <div className="p-2.5 rounded-lg bg-rose-50 border border-rose-200 text-rose-700">
              {err}
            </div>
          )}
        </div>

        <div className="p-4 border-t border-slate-200">
          <button
            disabled={running}
            onClick={handleGenerate}
            className="w-full py-2.5 rounded-lg bg-indigo-600 hover:bg-indigo-700 disabled:opacity-50 text-white font-semibold text-sm flex items-center justify-center gap-2 shadow-sm"
          >
            {running ? <Loader2 className="w-4 h-4 animate-spin" /> : <Sparkles className="w-4 h-4" />}
            {running ? 'AI 生成与沙箱自修复中...' : '生成并自动干跑校验'}
          </button>
        </div>
      </div>
    </div>
  );
};
