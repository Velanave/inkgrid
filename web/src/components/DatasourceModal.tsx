import React, { useEffect, useState } from 'react';
import {
  CheckCircle2,
  Database,
  Play,
  Plus,
  ShieldAlert,
  Table,
  Trash2,
  X,
} from 'lucide-react';
import { api } from '../api';

interface DSItem {
  id: string;
  name: string;
  type: string;
  settings: Record<string, unknown>;
}

interface Props {
  open: boolean;
  onClose: () => void;
}

export const DatasourceModal: React.FC<Props> = ({ open, onClose }) => {
  const [list, setList] = useState<DSItem[]>([]);
  const [selected, setSelected] = useState<DSItem | null>(null);
  const [tables, setTables] = useState<{ name: string; columns: { name: string; type: string }[] }[]>([]);
  const [sql, setSql] = useState('SELECT * FROM purchase_orders ORDER BY order_date DESC');
  const [rows, setRows] = useState<Record<string, unknown>[]>([]);
  const [msg, setMsg] = useState<{ ok: boolean; text: string } | null>(null);
  const [adding, setAdding] = useState(false);
  const [newName, setNewName] = useState('');
  const [newType, setNewType] = useState<'sqlite' | 'mysql' | 'postgres' | 'http'>('postgres');
  const [newDsn, setNewDsn] = useState('');

  const refresh = async () => {
    const items = await api.listDatasources();
    setList(items);
    if (!selected && items.length > 0) {
      selectDS(items[0]);
    }
  };

  const selectDS = async (ds: DSItem) => {
    setSelected(ds);
    setMsg(null);
    setRows([]);
    try {
      const info = await api.introspectDatasource(ds.id);
      setTables(info.tables || []);
      if (info.tables?.[0]) {
        setSql(`SELECT * FROM ${info.tables[0].name} LIMIT 20`);
      }
    } catch {
      setTables([]);
    }
  };

  useEffect(() => {
    if (open) refresh();
  }, [open]);

  if (!open) return null;

  const handleTest = async () => {
    if (!selected) return;
    try {
      await api.testDatasource(selected.id);
      setMsg({ ok: true, text: `数据源「${selected.name}」连通性测试通过！` });
    } catch (e) {
      setMsg({ ok: false, text: (e as Error).message });
    }
  };

  const handleRunSQL = async () => {
    if (!selected) return;
    setMsg(null);
    try {
      const res = await api.previewDatasource(selected.id, sql);
      setRows(res.rows || []);
      setMsg({ ok: true, text: `只读 SQL 沙箱执行成功：返回 ${res.count} 条记录` });
    } catch (e) {
      setRows([]);
      setMsg({ ok: false, text: (e as Error).message });
    }
  };

  const handleCreate = async () => {
    if (!newName.trim() || !newDsn.trim()) return;
    const settings = newType === 'http' ? { url: newDsn } : newType === 'sqlite' ? { path: newDsn } : { dsn: newDsn };
    await api.saveDatasource(newName.trim(), newType, settings);
    setAdding(false);
    setNewName('');
    setNewDsn('');
    await refresh();
  };

  return (
    <div className="fixed inset-0 z-50 bg-slate-900/45 backdrop-blur-[1px] flex items-center justify-center p-4">
      <div className="bg-white w-[960px] max-w-full h-[78vh] rounded-2xl shadow-2xl border border-slate-200 flex flex-col overflow-hidden">
        <div className="px-5 py-3.5 border-b border-slate-200 flex items-center justify-between">
          <div className="flex items-center gap-2 font-bold text-slate-900 text-sm">
            <Database className="w-4 h-4 text-indigo-600" />
            数据源管理中心 & 只读 SQL 安全沙箱（AES-256-GCM 加密存储）
          </div>
          <button onClick={onClose} className="p-1 text-slate-400 hover:text-slate-700"><X className="w-4 h-4" /></button>
        </div>

        <div className="flex flex-1 min-h-0 overflow-hidden text-xs">
          {/* Left DS List */}
          <div className="w-64 shrink-0 border-r border-slate-200 p-3 flex flex-col gap-2 bg-slate-50/70 overflow-y-auto">
            <button
              onClick={() => setAdding((v) => !v)}
              className="w-full py-1.5 rounded-lg bg-indigo-600 hover:bg-indigo-700 text-white font-semibold flex items-center justify-center gap-1"
            >
              <Plus className="w-3.5 h-3.5" /> 新增数据源连接
            </button>

            {adding && (
              <div className="p-2.5 rounded-lg bg-white border border-indigo-200 space-y-2">
                <input value={newName} onChange={(e) => setNewName(e.target.value)} placeholder="名称（如 ERP 生产库）" className="w-full rounded border border-slate-200 px-2 py-1" />
                <select value={newType} onChange={(e) => setNewType(e.target.value as 'sqlite')} className="w-full rounded border border-slate-200 px-2 py-1 bg-white">
                  <option value="postgres">PostgreSQL</option>
                  <option value="mysql">MySQL</option>
                  <option value="sqlite">SQLite</option>
                  <option value="http">HTTP REST API (防 SSRF)</option>
                </select>
                <input value={newDsn} onChange={(e) => setNewDsn(e.target.value)} placeholder={newType === 'http' ? 'https://api.example.com/data' : 'DSN / 本地文件路径'} className="w-full rounded border border-slate-200 px-2 py-1 font-mono text-[11px]" />
                <button onClick={handleCreate} className="w-full py-1 rounded bg-slate-900 text-white font-medium">保存加密凭证</button>
              </div>
            )}

            {list.map((ds) => (
              <div
                key={ds.id}
                onClick={() => selectDS(ds)}
                className={`p-2.5 rounded-lg border cursor-pointer flex items-center justify-between ${selected?.id === ds.id ? 'bg-indigo-50 border-indigo-300' : 'bg-white border-slate-200 hover:border-slate-300'}`}
              >
                <div className="min-w-0">
                  <div className="font-semibold text-slate-800 truncate">{ds.name}</div>
                  <div className="text-[10px] text-slate-400 uppercase font-mono">{ds.type} · {ds.id}</div>
                </div>
                {ds.id !== 'ds_demo_erp' && (
                  <button
                    onClick={async (e) => {
                      e.stopPropagation();
                      await api.deleteDatasource(ds.id);
                      setSelected(null);
                      refresh();
                    }}
                    className="text-slate-400 hover:text-rose-600"
                  >
                    <Trash2 className="w-3.5 h-3.5" />
                  </button>
                )}
              </div>
            ))}
          </div>

          {/* Right Inspector & SQL Sandbox */}
          <div className="flex-1 flex flex-col p-4 gap-3 overflow-y-auto">
            {selected ? (
              <>
                <div className="flex items-center justify-between">
                  <div>
                    <div className="font-bold text-slate-900 text-sm">{selected.name}</div>
                    <div className="text-[11px] text-slate-500">自动开启只读事务 + 写操作拦截（INSERT/UPDATE/DELETE/DROP 一律拒绝）</div>
                  </div>
                  <button onClick={handleTest} className="px-3 py-1.5 rounded-lg border border-slate-200 hover:bg-slate-50 font-medium">
                    测试连通性
                  </button>
                </div>

                {tables.length > 0 && (
                  <div className="flex flex-wrap gap-2">
                    {tables.map((t) => (
                      <button
                        key={t.name}
                        onClick={() => setSql(`SELECT ${t.columns.map((c) => c.name).join(', ')} FROM ${t.name} LIMIT 20`)}
                        className="px-2.5 py-1 rounded-md bg-slate-100 hover:bg-indigo-50 hover:text-indigo-700 border border-slate-200 flex items-center gap-1.5"
                      >
                        <Table className="w-3 h-3 text-indigo-500" />
                        <span className="font-mono font-semibold">{t.name}</span>
                        <span className="text-[10px] text-slate-400">({t.columns.length}列)</span>
                      </button>
                    ))}
                  </div>
                )}

                <div className="space-y-1.5">
                  <div className="flex items-center justify-between">
                    <span className="font-semibold text-slate-700">只读 SQL 沙箱试跑（支持 :paramName 预编译绑定）</span>
                    <div className="flex gap-1.5">
                      <button
                        onClick={() => setSql('DELETE FROM purchase_orders')}
                        className="px-2 py-1 rounded border border-rose-200 text-rose-600 hover:bg-rose-50 text-[11px]"
                      >
                        测试拦截 DELETE 注入
                      </button>
                      <button onClick={handleRunSQL} className="px-3 py-1 rounded-md bg-indigo-600 text-white font-semibold flex items-center gap-1">
                        <Play className="w-3 h-3" /> 执行试跑
                      </button>
                    </div>
                  </div>
                  <textarea
                    rows={3}
                    value={sql}
                    onChange={(e) => setSql(e.target.value)}
                    className="w-full rounded-lg border border-slate-200 p-2.5 font-mono text-xs bg-slate-950 text-emerald-300"
                  />
                </div>

                {msg && (
                  <div className={`p-2.5 rounded-lg flex items-center gap-2 ${msg.ok ? 'bg-emerald-50 text-emerald-800 border border-emerald-200' : 'bg-rose-50 text-rose-700 border border-rose-200'}`}>
                    {msg.ok ? <CheckCircle2 className="w-4 h-4 shrink-0" /> : <ShieldAlert className="w-4 h-4 shrink-0" />}
                    <span>{msg.text}</span>
                  </div>
                )}

                {rows.length > 0 && (
                  <div className="border border-slate-200 rounded-lg overflow-auto flex-1">
                    <table className="w-full border-collapse text-left">
                      <thead className="bg-slate-100 sticky top-0">
                        <tr>
                          {Object.keys(rows[0]).map((col) => (
                            <th key={col} className="px-3 py-1.5 font-mono font-semibold text-slate-700 border-b border-slate-200">
                              {col}
                            </th>
                          ))}
                        </tr>
                      </thead>
                      <tbody>
                        {rows.map((r, ri) => (
                          <tr key={ri} className="border-b border-slate-100 hover:bg-slate-50">
                            {Object.keys(rows[0]).map((col) => (
                              <td key={col} className="px-3 py-1.5 font-mono text-slate-700 whitespace-nowrap">
                                {String(r[col] ?? '')}
                              </td>
                            ))}
                          </tr>
                        ))}
                      </tbody>
                    </table>
                  </div>
                )}
              </>
            ) : (
              <div className="flex-1 flex items-center justify-center text-slate-400">请在左侧选择或新增数据源</div>
            )}
          </div>
        </div>
      </div>
    </div>
  );
};
