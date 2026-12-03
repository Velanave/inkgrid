import React, { useRef, useState } from 'react';
import {
  Bot,
  CheckCircle2,
  ChevronDown,
  ChevronRight,
  ImagePlus,
  Loader2,
  Send,
  Settings2,
  Sparkles,
  Wrench,
  X,
} from 'lucide-react';
import { api } from '../api';
import type { Template } from '../types';

const PRESETS = [
  { label: 'DeepSeek', baseUrl: 'https://api.deepseek.com/v1', model: 'deepseek-chat' },
  { label: '通义千问', baseUrl: 'https://dashscope.aliyuncs.com/compatible-mode/v1', model: 'qwen-plus' },
  { label: 'GPT-4o', baseUrl: 'https://api.openai.com/v1', model: 'gpt-4o' },
  { label: '本地 Ollama', baseUrl: 'http://127.0.0.1:11434/v1', model: 'qwen2.5:14b' },
];

const QUICK_SKILLS = [
  { label: '🗄️ 查内置 ERP 库生成采购报表', prompt: '查询内置 ERP 数据库生成采购订单汇总报表' },
  { label: '🩺 全面体检并压测矢量 PDF', prompt: '全面诊断当前模板并压测导出矢量 PDF' },
  { label: '🛡️ 加防伪水印', prompt: '加防伪水印：内部机密 · 严禁外传' },
  { label: '📑 开启 8 行补空行', prompt: '开启固定每页 8 行明细自动补空行' },
  { label: '📊 追加纯 Go 矢量柱状图', prompt: '在报表底部追加一个纯 Go 矢量柱状图' },
  { label: '🔴 叠印透明电子红章', prompt: '在单据右下角加盖透明红色电子公章' },
];

interface TraceStep {
  type: string;
  tool?: string;
  args?: unknown;
  result?: unknown;
  text?: string;
}

interface ChatTurn {
  role: 'user' | 'assistant';
  content: string;
  traces?: TraceStep[];
  template?: Template;
  applied?: boolean;
}

interface Props {
  open: boolean;
  onClose: () => void;
  currentTemplate: Template | null;
  onApplyTemplate: (tpl: Template) => void;
}

export const AIAgentDrawer: React.FC<Props> = ({ open, onClose, currentTemplate, onApplyTemplate }) => {
  const [baseUrl, setBaseUrl] = useState(() => localStorage.getItem('ig_ai_base') || PRESETS[0].baseUrl);
  const [model, setModel] = useState(() => localStorage.getItem('ig_ai_model') || PRESETS[0].model);
  const [apiKey, setApiKey] = useState(() => localStorage.getItem('ig_ai_key') || '');
  const [showConfig, setShowConfig] = useState(false);
  const [input, setInput] = useState('');
  const [imageDataUri, setImageDataUri] = useState('');
  const [running, setRunning] = useState(false);
  const [turns, setTurns] = useState<ChatTurn[]>([
    {
      role: 'assistant',
      content:
        '你好！我是墨格报表智能体（InkGrid Agent）。\n\n我拥有 6 项真实工具权限：inspect_template（解析当前模板）、list_datasources（探查业务库表结构）、query_datasource（只读 SQL 查数）、update_template（修改/生成模板）、generate_red_seal（生成透明红章）与 dry_run_render（沙箱实测 PDF）。\n\n无需填写 API Key 即可立刻体验下方 6 项自主技能；点右上角齿轮填入 DeepSeek / 千问 / OpenAI Key 即可解锁任意多轮自由对话与单据拍照识图！',
    },
  ]);
  const [expandedTrace, setExpandedTrace] = useState<Record<string, boolean>>({});
  const listRef = useRef<HTMLDivElement>(null);

  if (!open) return null;

  const sendPrompt = async (textOverride?: string) => {
    const content = (textOverride ?? input).trim();
    if ((!content && !imageDataUri) || running) return;
    localStorage.setItem('ig_ai_base', baseUrl);
    localStorage.setItem('ig_ai_model', model);
    localStorage.setItem('ig_ai_key', apiKey);

    const userText = content || '请识别上传的单据图片并生成可编辑套打模板';
    const nextHistory: ChatTurn[] = [
      ...turns,
      { role: 'user', content: userText },
      { role: 'assistant', content: '', traces: [] },
    ];
    setTurns(nextHistory);
    setInput('');
    const imgToSend = imageDataUri;
    setImageDataUri('');
    setRunning(true);

    const assistantIdx = nextHistory.length - 1;
    const msgPayload = nextHistory
      .slice(0, -1)
      .filter((t) => t.content)
      .map((t) => ({ role: t.role, content: t.content }));

    try {
      await api.runAgentSSE(
        {
          provider: { baseUrl, apiKey, model },
          messages: msgPayload,
          currentTemplate,
          imageDataUri: imgToSend || undefined,
        },
        (ev) => {
          setTurns((prev) => {
            const copy = [...prev];
            const cur = { ...(copy[assistantIdx] || { role: 'assistant' as const, content: '', traces: [] }) };
            cur.traces = [...(cur.traces || [])];
            if (ev.type === 'thought' || ev.type === 'tool_call' || ev.type === 'tool_result') {
              cur.traces.push(ev);
            } else if (ev.type === 'template' && ev.template) {
              cur.template = ev.template;
            } else if (ev.type === 'message' && ev.text) {
              cur.content = ev.text;
            } else if (ev.type === 'error' && ev.text) {
              cur.content = `❌ ${ev.text}`;
            }
            copy[assistantIdx] = cur;
            return copy;
          });
          setTimeout(() => listRef.current?.scrollTo({ top: listRef.current.scrollHeight, behavior: 'smooth' }), 30);
        },
      );
    } catch (e) {
      setTurns((prev) => {
        const copy = [...prev];
        copy[assistantIdx] = { role: 'assistant', content: `❌ ${(e as Error).message}` };
        return copy;
      });
    } finally {
      setRunning(false);
    }
  };

  return (
    <div className="fixed inset-0 z-50 flex justify-end bg-slate-900/35 backdrop-blur-[1px]">
      <div className="w-[460px] max-w-full bg-white h-full shadow-2xl flex flex-col border-l border-slate-200">
        {/* Header */}
        <div className="px-4 py-3 border-b border-slate-200 flex items-center justify-between bg-gradient-to-r from-indigo-50/80 to-violet-50/60">
          <div className="flex items-center gap-2">
            <div className="w-7 h-7 rounded-lg bg-indigo-600 text-white flex items-center justify-center">
              <Bot className="w-4 h-4" />
            </div>
            <div>
              <div className="text-sm font-bold text-slate-900 flex items-center gap-1.5">
                墨格 AI 报表智能体
                <span className={`text-[10px] px-1.5 py-0.5 rounded-full font-medium ${apiKey ? 'bg-emerald-100 text-emerald-700' : 'bg-indigo-100 text-indigo-700'}`}>
                  {apiKey ? `BYOK · ${model}` : '本地自主技能模式'}
                </span>
              </div>
              <div className="text-[10px] text-slate-500">多步工具调用 · SQL 探查 · PDF 沙箱自修复</div>
            </div>
          </div>
          <div className="flex items-center gap-1">
            <button
              onClick={() => setShowConfig((v) => !v)}
              title="配置 DeepSeek / 通义千问 / OpenAI API Key"
              className={`p-1.5 rounded-md ${showConfig ? 'bg-indigo-600 text-white' : 'text-slate-500 hover:bg-white'}`}
            >
              <Settings2 className="w-4 h-4" />
            </button>
            <button onClick={onClose} className="p-1.5 text-slate-400 hover:text-slate-700 rounded-md hover:bg-white">
              <X className="w-4 h-4" />
            </button>
          </div>
        </div>

        {/* Collapsible BYOK Model Settings */}
        {showConfig && (
          <div className="p-3 bg-slate-50 border-b border-slate-200 space-y-2 text-xs">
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
            <div className="grid grid-cols-2 gap-1.5">
              <input value={baseUrl} onChange={(e) => setBaseUrl(e.target.value)} placeholder="Base URL" className="rounded border border-slate-200 bg-white px-2 py-1 font-mono text-[11px]" />
              <input value={model} onChange={(e) => setModel(e.target.value)} placeholder="模型名" className="rounded border border-slate-200 bg-white px-2 py-1 font-mono text-[11px]" />
            </div>
            <input
              type="password"
              value={apiKey}
              onChange={(e) => setApiKey(e.target.value)}
              placeholder="填入 API Key 解锁全自由多轮 LLM Tool-Calling（留空则用内置零 Key 技能）"
              className="w-full rounded border border-slate-200 bg-white px-2 py-1 font-mono text-[11px]"
            />
          </div>
        )}

        {/* Chat + Tool Trace Stream */}
        <div ref={listRef} className="flex-1 overflow-y-auto p-4 space-y-3 text-xs">
          {turns.map((turn, idx) => (
            <div key={idx} className={`flex flex-col ${turn.role === 'user' ? 'items-end' : 'items-start'}`}>
              {turn.role === 'user' ? (
                <div className="max-w-[85%] rounded-2xl rounded-tr-xs bg-indigo-600 text-white px-3.5 py-2 leading-relaxed shadow-2xs">
                  {turn.content}
                </div>
              ) : (
                <div className="w-full space-y-2">
                  {/* Real-time Tool Call Execution Trace */}
                  {turn.traces && turn.traces.length > 0 && (
                    <div className="rounded-xl bg-slate-900 text-slate-200 p-2.5 space-y-1.5 font-mono text-[11px]">
                      {turn.traces.map((tr, ti) => {
                        const key = `${idx}-${ti}`;
                        const isOpen = !!expandedTrace[key];
                        if (tr.type === 'thought') {
                          return (
                            <div key={ti} className="text-slate-400 italic leading-snug">
                              💭 {tr.text}
                            </div>
                          );
                        }
                        if (tr.type === 'tool_call') {
                          return (
                            <div key={ti} className="flex items-center gap-1.5 text-amber-300">
                              <Wrench className="w-3 h-3 shrink-0" />
                              <span>调用工具: <strong>{tr.tool}</strong></span>
                            </div>
                          );
                        }
                        return (
                          <div key={ti} className="pl-4 border-l border-slate-700">
                            <button
                              onClick={() => setExpandedTrace((e) => ({ ...e, [key]: !e[key] }))}
                              className="flex items-center gap-1 text-emerald-400 hover:text-emerald-300"
                            >
                              {isOpen ? <ChevronDown className="w-3 h-3" /> : <ChevronRight className="w-3 h-3" />}
                              <CheckCircle2 className="w-3 h-3" />
                              <span>{tr.tool} 执行完成（点击查看观测数据）</span>
                            </button>
                            {isOpen && (
                              <pre className="mt-1 p-2 rounded bg-slate-950 text-[10px] text-slate-300 overflow-x-auto max-h-36">
                                {typeof tr.result === 'string' ? tr.result : JSON.stringify(tr.result, null, 2)}
                              </pre>
                            )}
                          </div>
                        );
                      })}
                    </div>
                  )}

                  {turn.content && (
                    <div className="rounded-2xl rounded-tl-xs bg-slate-100 text-slate-800 px-3.5 py-2.5 leading-relaxed whitespace-pre-wrap">
                      {turn.content}
                    </div>
                  )}

                  {turn.template && (
                    <div className="rounded-xl border border-indigo-200 bg-indigo-50/70 p-3 flex items-center justify-between gap-2">
                      <div className="min-w-0">
                        <div className="text-[11px] font-bold text-indigo-900 truncate">
                          ✨ 产物已通过沙箱干跑：{turn.template.name}
                        </div>
                        <div className="text-[10px] text-indigo-700">
                          {turn.template.mode === 'grid' ? '中式网格报表' : '毫米级套打'} · 零错误就绪
                        </div>
                      </div>
                      <button
                        onClick={() => {
                          onApplyTemplate(turn.template!);
                          setTurns((prev) => prev.map((t, i) => (i === idx ? { ...t, applied: true } : t)));
                        }}
                        className="shrink-0 px-3 py-1.5 rounded-lg bg-indigo-600 hover:bg-indigo-700 text-white text-xs font-semibold flex items-center gap-1"
                      >
                        <Sparkles className="w-3.5 h-3.5" />
                        {turn.applied ? '已应用 ✓' : '一键应用到画布'}
                      </button>
                    </div>
                  )}
                </div>
              )}
            </div>
          ))}
          {running && (
            <div className="flex items-center gap-2 text-indigo-600 text-xs px-1">
              <Loader2 className="w-3.5 h-3.5 animate-spin" /> 智能体正在执行工具链与沙箱验证...
            </div>
          )}
        </div>

        {/* Quick 1-Click Autonomous Skills */}
        <div className="px-3 pt-2 pb-1 border-t border-slate-100 bg-slate-50/70">
          <div className="flex flex-wrap gap-1">
            {QUICK_SKILLS.map((sk) => (
              <button
                key={sk.label}
                disabled={running}
                onClick={() => sendPrompt(sk.prompt)}
                className="text-[11px] px-2 py-1 rounded-md bg-white border border-slate-200 hover:border-indigo-400 hover:text-indigo-700 text-slate-600 disabled:opacity-40"
              >
                {sk.label}
              </button>
            ))}
          </div>
        </div>

        {/* Input Box */}
        <div className="p-3 border-t border-slate-200 bg-white space-y-2">
          {imageDataUri && (
            <div className="flex items-center gap-2 p-1.5 rounded-lg bg-slate-50 border border-slate-200">
              <img src={imageDataUri} alt="" className="h-10 rounded" />
              <span className="text-[11px] text-slate-500 flex-1">已附带单据/报表识图参考</span>
              <button onClick={() => setImageDataUri('')} className="text-slate-400 hover:text-slate-700"><X className="w-3.5 h-3.5" /></button>
            </div>
          )}
          <div className="flex items-end gap-1.5">
            <label title="上传纸质单据/Excel截图（多模态识图）" className="p-2 rounded-lg border border-slate-200 hover:bg-slate-50 cursor-pointer text-slate-500">
              <ImagePlus className="w-4 h-4" />
              <input
                type="file"
                accept="image/*"
                className="hidden"
                onChange={(e) => {
                  const f = e.target.files?.[0];
                  if (!f) return;
                  const rd = new FileReader();
                  rd.onload = () => setImageDataUri(String(rd.result || ''));
                  rd.readAsDataURL(f);
                }}
              />
            </label>
            <textarea
              rows={2}
              value={input}
              onChange={(e) => setInput(e.target.value)}
              onKeyDown={(e) => {
                if (e.key === 'Enter' && !e.shiftKey) {
                  e.preventDefault();
                  sendPrompt();
                }
              }}
              placeholder="向智能体下达任务（Enter 发送）..."
              className="flex-1 rounded-lg border border-slate-200 px-3 py-2 text-xs focus:outline-none focus:ring-2 focus:ring-indigo-500 resize-none"
            />
            <button
              disabled={running}
              onClick={() => sendPrompt()}
              className="p-2.5 rounded-lg bg-indigo-600 hover:bg-indigo-700 text-white disabled:opacity-50"
            >
              <Send className="w-4 h-4" />
            </button>
          </div>
        </div>
      </div>
    </div>
  );
};
