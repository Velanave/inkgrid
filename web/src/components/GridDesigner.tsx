import React, { useEffect, useMemo, useState } from 'react';
import {
  AlignCenter,
  AlignLeft,
  AlignRight,
  ArrowDown,
  ArrowRight,
  BarChart3,
  Bold,
  Combine,
  Database,
  Eraser,
  Layers,
  Pencil,
  Plus,
  Slash,
  Split,
  Trash2,
} from 'lucide-react';
import {
  BandType,
  GridCellDef,
  PAPER_PRESETS,
  PaperPreset,
  Template,
  colToLetters,
  coordToA1,
  parseA1,
  resolveCellStyle,
} from '../types';

const BAND_META: Record<BandType, { label: string; cls: string }> = {
  reportHeader: { label: '报头', cls: 'bg-indigo-100 text-indigo-700 border-indigo-200' },
  pageHeader: { label: '页眉', cls: 'bg-sky-100 text-sky-700 border-sky-200' },
  detail: { label: '明细', cls: 'bg-emerald-100 text-emerald-700 border-emerald-200' },
  pageFooter: { label: '页尾', cls: 'bg-amber-100 text-amber-700 border-amber-200' },
  reportFooter: { label: '报尾', cls: 'bg-purple-100 text-purple-700 border-purple-200' },
};

const BAND_ORDER: BandType[] = ['reportHeader', 'pageHeader', 'detail', 'pageFooter', 'reportFooter'];
const PX_PER_MM = 3.5;

interface Props {
  template: Template;
  onChange: (next: Template) => void;
  zoom: number;
}

export const GridDesigner: React.FC<Props> = ({ template, onChange, zoom }) => {
  const grid = template.grid!;
  const [sel, setSel] = useState<{ r1: number; c1: number; r2: number; c2: number }>({ r1: 0, c1: 0, r2: 0, c2: 0 });
  const [draggingSel, setDraggingSel] = useState(false);
  const [editingCell, setEditingCell] = useState<{ r: number; c: number } | null>(null);
  const [inlineVal, setInlineVal] = useState('');
  const [leftTab, setLeftTab] = useState<'tree' | 'fields'>('tree');
  const [rightTab, setRightTab] = useState<'cell' | 'page'>('cell');
  const [ctxMenu, setCtxMenu] = useState<{ x: number; y: number; r: number; c: number } | null>(null);

  const scale = (PX_PER_MM * zoom) / 100;

  // Map occupied coordinates -> owning cell
  const cellLookup = useMemo(() => {
    const map = new Map<string, { cell: GridCellDef; index: number; isOrigin: boolean }>();
    grid.cells.forEach((cell, idx) => {
      const rs = cell.rowSpan || 1;
      const cs = cell.colSpan || 1;
      for (let r = cell.row; r < cell.row + rs; r++) {
        for (let c = cell.col; c < cell.col + cs; c++) {
          map.set(`${r}:${c}`, { cell, index: idx, isOrigin: r === cell.row && c === cell.col });
        }
      }
    });
    return map;
  }, [grid.cells]);

  const activeEntry = cellLookup.get(`${sel.r1}:${sel.c1}`);
  const activeCell = activeEntry?.cell;
  const activeRow = activeCell ? activeCell.row : sel.r1;
  const activeCol = activeCell ? activeCell.col : sel.c1;

  const colX = useMemo(() => {
    const xs: number[] = [0];
    for (const c of grid.columns) xs.push(xs[xs.length - 1] + c.widthMm * scale);
    return xs;
  }, [grid.columns, scale]);

  const rowY = useMemo(() => {
    const ys: number[] = [0];
    for (const r of grid.rows) ys.push(ys[ys.length - 1] + r.heightMm * scale);
    return ys;
  }, [grid.rows, scale]);

  const parentArrows = useMemo(() => {
    if (!activeCell) return [];
    const arrows: { from: { r: number; c: number }; to: { r: number; c: number }; color: string; label: string }[] = [];
    const findAutoLeft = (): { r: number; c: number } | null => {
      for (let cc = activeCell.col - 1; cc >= 0; cc--) {
        const ent = cellLookup.get(`${activeCell.row}:${cc}`);
        if (ent?.isOrigin && ent.cell.expand === 'down') return { r: ent.cell.row, c: ent.cell.col };
      }
      return null;
    };
    const findAutoTop = (): { r: number; c: number } | null => {
      for (let rr = activeCell.row - 1; rr >= 0; rr--) {
        const ent = cellLookup.get(`${rr}:${activeCell.col}`);
        if (ent?.isOrigin && ent.cell.expand === 'right') return { r: ent.cell.row, c: ent.cell.col };
      }
      return null;
    };
    const lp = activeCell.leftParent || 'auto';
    if (lp !== 'none') {
      const target = lp === 'auto' ? findAutoLeft() : (() => { const p = parseA1(lp); return p ? { r: p.row, c: p.col } : null; })();
      if (target) arrows.push({ from: { r: activeCell.row, c: activeCell.col }, to: target, color: '#2563eb', label: `左父格 ${coordToA1(target.r, target.c)}` });
    }
    const tp = activeCell.topParent || 'auto';
    if (tp !== 'none') {
      const target = tp === 'auto' ? findAutoTop() : (() => { const p = parseA1(tp); return p ? { r: p.row, c: p.col } : null; })();
      if (target) arrows.push({ from: { r: activeCell.row, c: activeCell.col }, to: target, color: '#9333ea', label: `上父格 ${coordToA1(target.r, target.c)}` });
    }
    return arrows;
  }, [activeCell, cellLookup]);

  const mutateGrid = (fn: (draft: Template) => void) => {
    const next: Template = structuredClone(template);
    fn(next);
    onChange(next);
  };

  const upsertCell = (r: number, c: number, patch: Partial<GridCellDef>) => {
    mutateGrid((draft) => {
      const g = draft.grid!;
      const idx = g.cells.findIndex((x) => x.row === r && x.col === c);
      if (idx >= 0) {
        g.cells[idx] = { ...g.cells[idx], ...patch };
      } else {
        g.cells.push({
          row: r,
          col: c,
          rowSpan: 1,
          colSpan: 1,
          kind: 'text',
          expand: 'none',
          leftParent: 'auto',
          topParent: 'auto',
          ...patch,
        });
      }
    });
  };

  const clearCell = (r: number, c: number) => {
    mutateGrid((draft) => {
      const g = draft.grid!;
      const idx = g.cells.findIndex((x) => x.row === r && x.col === c);
      if (idx >= 0) {
        g.cells[idx] = { ...g.cells[idx], kind: 'text', value: '', formula: undefined, binding: undefined };
      }
    });
  };

  const beginInlineEdit = (r: number, c: number) => {
    const ent = cellLookup.get(`${r}:${c}`);
    const cell = ent?.cell;
    const tr = cell ? cell.row : r;
    const tc = cell ? cell.col : c;
    let init = '';
    if (cell) {
      if (cell.kind === 'formula') init = cell.formula || '=';
      else if (cell.kind === 'field' && cell.binding) init = `${cell.binding.dataset}.${cell.binding.field}`;
      else init = cell.value || '';
    }
    setInlineVal(init);
    setEditingCell({ r: tr, c: tc });
  };

  const commitInlineEdit = (r: number, c: number, raw: string) => {
    const trimmed = raw.trim();
    if (trimmed.startsWith('=')) {
      upsertCell(r, c, { kind: 'formula', formula: trimmed, value: undefined });
    } else {
      upsertCell(r, c, { kind: 'text', value: raw, formula: undefined });
    }
    setEditingCell(null);
  };

  // Global mouseup ends drag-select; outside click closes context menu; keyboard arrows navigate cells!
  useEffect(() => {
    const onMouseUp = () => setDraggingSel(false);
    const onClick = () => setCtxMenu(null);
    window.addEventListener('mouseup', onMouseUp);
    window.addEventListener('click', onClick);
    return () => {
      window.removeEventListener('mouseup', onMouseUp);
      window.removeEventListener('click', onClick);
    };
  }, []);

  useEffect(() => {
    const onKeyDown = (e: KeyboardEvent) => {
      if (editingCell) return;
      const tag = (e.target as HTMLElement)?.tagName;
      if (tag === 'INPUT' || tag === 'TEXTAREA' || tag === 'SELECT') return;
      if (e.key === 'Delete' || e.key === 'Backspace') {
        e.preventDefault();
        clearCell(activeRow, activeCol);
      } else if (e.key === 'Enter' || e.key === 'F2') {
        e.preventDefault();
        beginInlineEdit(activeRow, activeCol);
      } else if (e.key === 'ArrowDown') {
        e.preventDefault();
        const nr = Math.min(grid.rows.length - 1, sel.r1 + 1);
        setSel({ r1: nr, c1: sel.c1, r2: nr, c2: sel.c1 });
      } else if (e.key === 'ArrowUp') {
        e.preventDefault();
        const nr = Math.max(0, sel.r1 - 1);
        setSel({ r1: nr, c1: sel.c1, r2: nr, c2: sel.c1 });
      } else if (e.key === 'ArrowRight') {
        e.preventDefault();
        const nc = Math.min(grid.columns.length - 1, sel.c1 + 1);
        setSel({ r1: sel.r1, c1: nc, r2: sel.r1, c2: nc });
      } else if (e.key === 'ArrowLeft') {
        e.preventDefault();
        const nc = Math.max(0, sel.c1 - 1);
        setSel({ r1: sel.r1, c1: nc, r2: sel.r1, c2: nc });
      }
    };
    window.addEventListener('keydown', onKeyDown);
    return () => window.removeEventListener('keydown', onKeyDown);
  }, [sel, activeRow, activeCol, editingCell, grid.rows.length, grid.columns.length]);

  const handleMerge = () => {
    const minR = Math.min(sel.r1, sel.r2);
    const maxR = Math.max(sel.r1, sel.r2);
    const minC = Math.min(sel.c1, sel.c2);
    const maxC = Math.max(sel.c1, sel.c2);
    if (minR === maxR && minC === maxC) return;
    mutateGrid((draft) => {
      const g = draft.grid!;
      const first = g.cells.find((x) => x.row === minR && x.col === minC);
      g.cells = g.cells.filter((x) => !(x.row >= minR && x.row <= maxR && x.col >= minC && x.col <= maxC));
      g.cells.push({
        ...(first || { kind: 'text', value: '' }),
        row: minR,
        col: minC,
        rowSpan: maxR - minR + 1,
        colSpan: maxC - minC + 1,
      });
    });
    setSel({ r1: minR, c1: minC, r2: minR, c2: minC });
  };

  const handleUnmerge = () => {
    if (!activeCell || ((activeCell.rowSpan || 1) <= 1 && (activeCell.colSpan || 1) <= 1)) return;
    upsertCell(activeCell.row, activeCell.col, { rowSpan: 1, colSpan: 1 });
  };

  const insertRowAt = (at: number) => {
    mutateGrid((draft) => {
      const g = draft.grid!;
      const refBand = g.rows[Math.min(at, g.rows.length - 1)]?.band || 'detail';
      g.rows.splice(at, 0, { heightMm: 8, band: refBand });
      g.cells = g.cells.map((c) => (c.row >= at ? { ...c, row: c.row + 1 } : c));
    });
    setSel({ r1: at, c1: sel.c1, r2: at, c2: sel.c1 });
  };

  const insertColAt = (at: number) => {
    mutateGrid((draft) => {
      const g = draft.grid!;
      g.columns.splice(at, 0, { widthMm: 26 });
      g.cells = g.cells.map((c) => (c.col >= at ? { ...c, col: c.col + 1 } : c));
    });
    setSel({ r1: sel.r1, c1: at, r2: sel.r1, c2: at });
  };

  const handleDeleteRow = (r: number) => {
    if (grid.rows.length <= 1) return;
    mutateGrid((draft) => {
      const g = draft.grid!;
      g.rows.splice(r, 1);
      g.cells = g.cells.filter((c) => c.row !== r).map((c) => (c.row > r ? { ...c, row: c.row - 1 } : c));
    });
    setSel({ r1: Math.max(0, r - 1), c1: 0, r2: Math.max(0, r - 1), c2: 0 });
  };

  const handleDeleteCol = (colIdx: number) => {
    if (grid.columns.length <= 1) return;
    mutateGrid((draft) => {
      const g = draft.grid!;
      g.columns.splice(colIdx, 1);
      g.cells = g.cells.filter((c) => c.col !== colIdx).map((c) => (c.col > colIdx ? { ...c, col: c.col - 1 } : c));
    });
    setSel({ r1: 0, c1: Math.max(0, colIdx - 1), r2: 0, c2: Math.max(0, colIdx - 1) });
  };

  const setRowBand = (r: number, band: BandType) => {
    mutateGrid((draft) => { draft.grid!.rows[r].band = band; });
  };

  const cycleRowBand = (r: number) => {
    const cur = grid.rows[r].band || 'detail';
    setRowBand(r, BAND_ORDER[(BAND_ORDER.indexOf(cur) + 1) % BAND_ORDER.length]);
  };

  const datasetFields = useMemo(() => {
    return (template.datasets || []).map((ds) => ({
      name: ds.name,
      fields: Object.keys(ds.sampleData?.[0] || {}),
    }));
  }, [template.datasets]);

  // Structured Cell Outline grouped by Band for fast navigation
  const cellOutlineByBand = useMemo(() => {
    const groups = new Map<BandType, GridCellDef[]>();
    for (const b of BAND_ORDER) groups.set(b, []);
    const sorted = [...grid.cells].sort((a, b) => a.row - b.row || a.col - b.col);
    for (const c of sorted) {
      const b = grid.rows[c.row]?.band || 'detail';
      groups.get(b)?.push(c);
    }
    return BAND_ORDER.map((b) => ({ band: b, cells: groups.get(b) || [] })).filter((g) => g.cells.length > 0);
  }, [grid.cells, grid.rows]);

  const minR = Math.min(sel.r1, sel.r2);
  const maxR = Math.max(sel.r1, sel.r2);
  const minC = Math.min(sel.c1, sel.c2);
  const maxC = Math.max(sel.c1, sel.c2);

  const fxBarValue = activeCell
    ? activeCell.kind === 'formula'
      ? activeCell.formula || ''
      : activeCell.kind === 'field' && activeCell.binding
        ? `${activeCell.binding.dataset}.${activeCell.binding.field}`
        : activeCell.value || ''
    : '';

  return (
    <div className="flex flex-1 min-h-0 overflow-hidden">
      {/* Left Panel: Cell Outline Tree + Dataset Field Tree */}
      <aside className="w-56 xl:w-64 shrink-0 border-r border-slate-200 bg-white flex flex-col">
        <div className="flex border-b border-slate-200 text-xs font-semibold">
          <button
            onClick={() => setLeftTab('tree')}
            className={`flex-1 py-2.5 flex items-center justify-center gap-1.5 ${leftTab === 'tree' ? 'text-indigo-600 border-b-2 border-indigo-600 bg-indigo-50/30' : 'text-slate-500'}`}
          >
            <Layers className="w-3.5 h-3.5" /> 单元格大纲 ({grid.cells.length})
          </button>
          <button
            onClick={() => setLeftTab('fields')}
            className={`flex-1 py-2.5 flex items-center justify-center gap-1.5 ${leftTab === 'fields' ? 'text-indigo-600 border-b-2 border-indigo-600 bg-indigo-50/30' : 'text-slate-500'}`}
          >
            <Database className="w-3.5 h-3.5" /> 数据字段
          </button>
        </div>

        <div className="flex-1 overflow-y-auto p-2 space-y-2.5">
          {leftTab === 'tree' ? (
            cellOutlineByBand.map(({ band, cells }) => {
              const bm = BAND_META[band];
              return (
                <div key={band} className="space-y-0.5">
                  <div className="px-1.5 py-0.5 text-[10px] font-bold flex items-center gap-1.5 text-slate-500">
                    <span className={`px-1.5 py-0.2 rounded border ${bm.cls}`}>{bm.label}</span>
                    <span>{cells.length} 格</span>
                  </div>
                  {cells.map((c) => {
                    const isAct = activeRow === c.row && activeCol === c.col;
                    const txt =
                      c.kind === 'field' && c.binding ? `${c.binding.dataset}.${c.binding.field}` :
                      c.kind === 'formula' ? c.formula || '=' :
                      c.kind === 'diagonal' ? (c.diagonal?.titles || []).join('╲') :
                      c.kind === 'chart' ? `[图表] ${c.chart?.title || '柱状图'}` :
                      c.kind === 'barcode' ? `[条码] ${c.barcode?.value || ''}` :
                      c.value || '(空)';
                    return (
                      <button
                        key={`${c.row}:${c.col}`}
                        onClick={() => { setSel({ r1: c.row, c1: c.col, r2: c.row, c2: c.col }); setRightTab('cell'); }}
                        className={`w-full text-left px-2 py-1 rounded-md text-[11px] flex items-center gap-1.5 border transition-colors ${
                          isAct ? 'bg-indigo-50 border-indigo-300 text-indigo-900 font-semibold' : 'border-transparent hover:bg-slate-50 text-slate-700'
                        }`}
                      >
                        <span className="font-mono text-[10px] text-slate-400 w-6 shrink-0">{coordToA1(c.row, c.col)}</span>
                        <span className="truncate flex-1">{txt}</span>
                        {c.expand === 'down' && <ArrowDown className="w-3 h-3 text-emerald-600 shrink-0" />}
                        {c.expand === 'right' && <ArrowRight className="w-3 h-3 text-purple-600 shrink-0" />}
                        {c.kind === 'chart' && <BarChart3 className="w-3 h-3 text-indigo-600 shrink-0" />}
                      </button>
                    );
                  })}
                </div>
              );
            })
          ) : (
            <>
              {datasetFields.length === 0 && <p className="text-xs text-slate-400 px-1">当前模板暂无数据集字段</p>}
              {datasetFields.map((ds) => (
                <div key={ds.name} className="rounded-lg border border-slate-100 bg-slate-50/70 p-2">
                  <div className="text-xs font-semibold text-slate-700 mb-1.5 flex items-center justify-between">
                    <span>{ds.name}</span>
                    <span className="text-[10px] text-slate-400">{ds.fields.length} 字段</span>
                  </div>
                  <div className="flex flex-wrap gap-1">
                    {ds.fields.map((f) => (
                      <button
                        key={f}
                        draggable
                        onDragStart={(e) => e.dataTransfer.setData('application/inkgrid-field', JSON.stringify({ dataset: ds.name, field: f }))}
                        onClick={() => {
                          const band = grid.rows[activeRow]?.band || 'detail';
                          upsertCell(activeRow, activeCol, {
                            kind: 'field',
                            binding: { dataset: ds.name, field: f, mode: 'list' },
                            expand: band === 'detail' ? 'down' : 'none',
                          });
                        }}
                        title="拖拽到单元格或点击直接绑定"
                        className="text-[11px] px-2 py-0.5 rounded bg-white border border-slate-200 text-slate-700 hover:border-indigo-400 hover:text-indigo-700 cursor-grab active:cursor-grabbing shadow-2xs"
                      >
                        {f}
                      </button>
                    ))}
                  </div>
                </div>
              ))}
            </>
          )}
        </div>
        <div className="p-2.5 border-t border-slate-100 text-[10px] text-slate-400 leading-relaxed bg-slate-50/70">
          鼠标拖选区域合并 · 双击就地改格<br />
          右键单元格快速插行/插列/切行带 · Ctrl+Z 撤销
        </div>
      </aside>

      {/* Center Column: Excel-style Formula Bar + Mini Formatting Toolbar + Grid Sheet */}
      <div className="flex-1 flex flex-col min-w-0 overflow-hidden">
        {/* Excel-style Formula Bar & Quick Toolbar */}
        <div className="bg-white border-b border-slate-200 px-3 py-1.5 flex flex-wrap items-center gap-1.5 text-xs shrink-0">
          <div className="flex items-center gap-1.5 flex-1 min-w-[200px]">
            <span className="font-mono font-bold text-indigo-700 bg-indigo-50 px-2 py-0.5 rounded min-w-[40px] text-center shrink-0">
              {coordToA1(activeRow, activeCol)}
            </span>
            <span className="font-serif italic font-bold text-slate-400 select-none shrink-0">fx</span>
            <input
              value={fxBarValue}
              onChange={(e) => {
                const v = e.target.value;
                if (v.startsWith('=')) upsertCell(activeRow, activeCol, { kind: 'formula', formula: v });
                else upsertCell(activeRow, activeCol, { kind: 'text', value: v });
              }}
              placeholder="输入静态文本、${插值} 或 =SUM(...) 公式..."
              className="flex-1 min-w-[100px] rounded border border-slate-200 px-2.5 py-1 font-mono text-xs bg-slate-50 focus:bg-white focus:outline-none focus:ring-1 focus:ring-indigo-500"
            />
          </div>
          <div className="flex items-center gap-1 shrink-0">
            <button onClick={() => upsertCell(activeRow, activeCol, { style: { ...(activeCell?.style || {}), bold: !activeCell?.style?.bold } })} title="加粗" className={`p-1 rounded ${activeCell?.style?.bold ? 'bg-slate-900 text-white' : 'hover:bg-slate-100 text-slate-600'}`}><Bold className="w-3.5 h-3.5" /></button>
            <button onClick={() => upsertCell(activeRow, activeCol, { style: { ...(activeCell?.style || {}), align: 'left' } })} title="左对齐" className="p-1 rounded hover:bg-slate-100 text-slate-600"><AlignLeft className="w-3.5 h-3.5" /></button>
            <button onClick={() => upsertCell(activeRow, activeCol, { style: { ...(activeCell?.style || {}), align: 'center' } })} title="居中" className="p-1 rounded hover:bg-slate-100 text-slate-600"><AlignCenter className="w-3.5 h-3.5" /></button>
            <button onClick={() => upsertCell(activeRow, activeCol, { style: { ...(activeCell?.style || {}), align: 'right' } })} title="右对齐" className="p-1 rounded hover:bg-slate-100 text-slate-600"><AlignRight className="w-3.5 h-3.5" /></button>
            <div className="h-4 w-px bg-slate-200 mx-0.5" />
            <button onClick={handleMerge} title="合并选中区域" className="px-2 py-1 rounded border border-slate-200 hover:bg-slate-50 flex items-center gap-1 text-[11px]"><Combine className="w-3 h-3" /> 合并</button>
            <button onClick={handleUnmerge} title="拆分合并单元格" className="px-2 py-1 rounded border border-slate-200 hover:bg-slate-50 flex items-center gap-1 text-[11px]"><Split className="w-3 h-3" /> 拆分</button>
            <button onClick={() => insertRowAt(grid.rows.length)} title="末尾加一行" className="px-2 py-1 rounded border border-slate-200 hover:bg-slate-50 flex items-center gap-1 text-[11px]"><Plus className="w-3 h-3" /> 行</button>
            <button onClick={() => insertColAt(grid.columns.length)} title="末尾加一列" className="px-2 py-1 rounded border border-slate-200 hover:bg-slate-50 flex items-center gap-1 text-[11px]"><Plus className="w-3 h-3" /> 列</button>
          </div>
        </div>

        <main className="flex-1 overflow-auto ig-canvas-bg p-6">
          <div className="inline-block bg-white rounded-xl shadow-md border border-slate-200/90 p-5">
            <div className="mb-3 flex items-center justify-between text-xs text-slate-500">
              <div className="flex items-center gap-2">
                <span className="font-mono font-semibold text-indigo-700 bg-indigo-50 px-2 py-0.5 rounded">
                  {minR === maxR && minC === maxC ? coordToA1(activeRow, activeCol) : `${coordToA1(minR, minC)}:${coordToA1(maxR, maxC)}`}
                </span>
                {parentArrows.map((a, idx) => (
                  <span key={idx} className="inline-flex items-center gap-1 px-2 py-0.5 rounded-full text-[11px] font-medium" style={{ backgroundColor: a.color + '15', color: a.color }}>
                    ● {a.label}
                  </span>
                ))}
              </div>
              <span className="text-[11px] text-slate-400">
                {PAPER_PRESETS[template.pageSetup.paper]?.label || `${template.pageSetup.widthMm}×${template.pageSetup.heightMm}mm`}
                {template.pageSetup.orientation === 'landscape' ? ' · 横向' : ' · 纵向'}
              </span>
            </div>

            <div className="relative select-none">
              <table className="border-collapse table-fixed" style={{ width: colX[colX.length - 1] + 92 }}>
                <thead>
                  <tr>
                    <th className="w-[92px] bg-slate-100 border border-slate-200 text-[10px] text-slate-400 font-normal">行带 / 行</th>
                    {grid.columns.map((col, ci) => (
                      <th
                        key={ci}
                        style={{ width: col.widthMm * scale }}
                        className="bg-slate-100 border border-slate-200 text-[11px] text-slate-600 font-medium py-1 group relative"
                      >
                        <div className="flex items-center justify-center gap-1">
                          <span>{colToLetters(ci)}</span>
                          <span className="text-[10px] text-slate-400 font-normal">{col.widthMm}mm</span>
                          {grid.columns.length > 1 && (
                            <button onClick={() => handleDeleteCol(ci)} title="删除该列" className="opacity-0 group-hover:opacity-100 text-rose-500 hover:text-rose-700 ml-0.5">
                              <Trash2 className="w-3 h-3" />
                            </button>
                          )}
                        </div>
                      </th>
                    ))}
                  </tr>
                </thead>
                <tbody>
                  {grid.rows.map((row, ri) => {
                    const band = row.band || 'detail';
                    const bm = BAND_META[band];
                    return (
                      <tr key={ri} style={{ height: row.heightMm * scale }}>
                        <td className="bg-slate-50 border border-slate-200 px-1.5 text-[10px] align-middle group">
                          <div className="flex items-center justify-between gap-1">
                            <button onClick={() => cycleRowBand(ri)} title="点击切换行带" className={`px-1.5 py-0.5 rounded border text-[10px] font-medium cursor-pointer ${bm.cls}`}>
                              {bm.label}
                            </button>
                            <span className="text-slate-400 font-mono">{ri + 1}</span>
                            {grid.rows.length > 1 && (
                              <button onClick={() => handleDeleteRow(ri)} className="opacity-0 group-hover:opacity-100 text-rose-500" title="删除该行">
                                <Trash2 className="w-3 h-3" />
                              </button>
                            )}
                          </div>
                        </td>
                        {grid.columns.map((_, ci) => {
                          const entry = cellLookup.get(`${ri}:${ci}`);
                          if (entry && !entry.isOrigin) return null;
                          const cell = entry?.cell;
                          const rs = cell?.rowSpan || 1;
                          const cs = cell?.colSpan || 1;
                          const isSelected = ri >= minR && ri <= maxR && ci >= minC && ci <= maxC;
                          const isEditing = editingCell?.r === ri && editingCell?.c === ci;
                          const st = resolveCellStyle(template.styles, cell?.styleRef, cell?.style);

                          let display = '';
                          if (cell) {
                            if (cell.kind === 'field' && cell.binding) display = `${cell.binding.dataset}.${cell.binding.field}`;
                            else if (cell.kind === 'formula') display = cell.formula || '=';
                            else if (cell.kind === 'diagonal') display = (cell.diagonal?.titles || []).join(' ╲ ');
                            else if (cell.kind === 'barcode') display = `[条码] ${cell.barcode?.value || ''}`;
                            else if (cell.kind === 'qrcode') display = `[二维码] ${cell.qrcode?.value || ''}`;
                            else if (cell.kind === 'chart') display = `[矢量图] ${cell.chart?.title || cell.chart?.type || ''}`;
                            else display = cell.value || '';
                          }

                          return (
                            <td
                              key={ci}
                              rowSpan={rs}
                              colSpan={cs}
                              onMouseDown={(e) => {
                                if (e.button !== 0 || isEditing) return;
                                setCtxMenu(null);
                                if (e.shiftKey) {
                                  setSel((s) => ({ ...s, r2: ri, c2: ci }));
                                } else {
                                  setSel({ r1: ri, c1: ci, r2: ri, c2: ci });
                                  setDraggingSel(true);
                                  setRightTab('cell');
                                }
                              }}
                              onMouseEnter={() => {
                                if (draggingSel) setSel((s) => ({ ...s, r2: ri, c2: ci }));
                              }}
                              onDoubleClick={() => beginInlineEdit(ri, ci)}
                              onContextMenu={(e) => {
                                e.preventDefault();
                                setSel({ r1: ri, c1: ci, r2: ri, c2: ci });
                                setCtxMenu({ x: e.clientX, y: e.clientY, r: ri, c: ci });
                              }}
                              onDragOver={(e) => e.preventDefault()}
                              onDrop={(e) => {
                                e.preventDefault();
                                const raw = e.dataTransfer.getData('application/inkgrid-field');
                                if (!raw) return;
                                const { dataset, field } = JSON.parse(raw);
                                upsertCell(ri, ci, {
                                  kind: 'field',
                                  binding: { dataset, field, mode: 'list' },
                                  expand: band === 'detail' ? 'down' : 'none',
                                });
                                setSel({ r1: ri, c1: ci, r2: ri, c2: ci });
                              }}
                              style={{
                                backgroundColor: st.bgColor || '#ffffff',
                                color: st.color || '#0f172a',
                                fontWeight: st.bold ? 700 : 400,
                                fontSize: Math.max(10, (st.fontSize || 9.5) * 1.15),
                                textAlign: st.align || 'left',
                              }}
                              className={`border border-slate-300 px-1.5 py-0.5 relative cursor-cell overflow-hidden text-ellipsis whitespace-nowrap transition-shadow ${
                                isSelected ? 'ring-2 ring-inset ring-indigo-600 z-10 bg-indigo-50/20' : 'hover:bg-indigo-50/30'
                              }`}
                            >
                              {isEditing ? (
                                <input
                                  autoFocus
                                  value={inlineVal}
                                  onChange={(e) => setInlineVal(e.target.value)}
                                  onBlur={() => commitInlineEdit(ri, ci, inlineVal)}
                                  onKeyDown={(e) => {
                                    if (e.key === 'Enter') commitInlineEdit(ri, ci, inlineVal);
                                    if (e.key === 'Escape') setEditingCell(null);
                                  }}
                                  className="w-full h-full bg-white text-slate-900 font-mono text-xs outline-none"
                                />
                              ) : cell?.kind === 'diagonal' ? (
                                <div className="flex items-center justify-center gap-1 text-[11px] text-indigo-700 font-medium">
                                  <Slash className="w-3 h-3" /> {display}
                                </div>
                              ) : (
                                <span className={cell?.kind === 'field' ? 'text-emerald-700 font-mono text-[11px]' : cell?.kind === 'formula' ? 'text-indigo-700 font-mono text-[11px]' : ''}>
                                  {display}
                                </span>
                              )}
                              {cell?.expand === 'down' && (
                                <span title="纵向扩展" className="absolute top-0.5 left-0.5 text-emerald-600 bg-emerald-50 rounded-xs">
                                  <ArrowDown className="w-2.5 h-2.5" />
                                </span>
                              )}
                              {cell?.expand === 'right' && (
                                <span title="横向扩展" className="absolute top-0.5 right-0.5 text-purple-600 bg-purple-50 rounded-xs">
                                  <ArrowRight className="w-2.5 h-2.5" />
                                </span>
                              )}
                            </td>
                          );
                        })}
                      </tr>
                    );
                  })}
                </tbody>
              </table>

              {/* Visual Parent-Child Dependency Arrows */}
              {parentArrows.length > 0 && (
                <svg
                  className="pointer-events-none absolute top-[26px] left-[92px] overflow-visible z-20"
                  width={colX[colX.length - 1]}
                  height={rowY[rowY.length - 1]}
                >
                  <defs>
                    <marker id="arrow-blue" markerWidth="6" markerHeight="6" refX="5" refY="3" orient="auto">
                      <path d="M0,0 L6,3 L0,6 Z" fill="#2563eb" />
                    </marker>
                    <marker id="arrow-purple" markerWidth="6" markerHeight="6" refX="5" refY="3" orient="auto">
                      <path d="M0,0 L6,3 L0,6 Z" fill="#9333ea" />
                    </marker>
                  </defs>
                  {parentArrows.map((a, i) => {
                    const x1 = (colX[a.from.c] + colX[a.from.c + 1]) / 2;
                    const y1 = (rowY[a.from.r] + rowY[a.from.r + 1]) / 2;
                    const x2 = (colX[a.to.c] + colX[a.to.c + 1]) / 2;
                    const y2 = (rowY[a.to.r] + rowY[a.to.r + 1]) / 2;
                    const mx = (x1 + x2) / 2;
                    const my = Math.min(y1, y2) - 18;
                    return (
                      <path
                        key={i}
                        d={`M ${x1} ${y1} Q ${mx} ${my} ${x2} ${y2}`}
                        fill="none"
                        stroke={a.color}
                        strokeWidth="1.8"
                        strokeDasharray="4 3"
                        markerEnd={a.color === '#2563eb' ? 'url(#arrow-blue)' : 'url(#arrow-purple)'}
                      />
                    );
                  })}
                </svg>
              )}
            </div>
          </div>
        </main>
      </div>

      {/* Right Property Inspector */}
      <aside className="w-64 xl:w-72 shrink-0 border-l border-slate-200 bg-white flex flex-col">
        <div className="flex border-b border-slate-200 text-xs font-medium">
          <button onClick={() => setRightTab('cell')} className={`flex-1 py-2.5 ${rightTab === 'cell' ? 'text-indigo-600 border-b-2 border-indigo-600' : 'text-slate-500'}`}>
            单元格 ({coordToA1(activeRow, activeCol)})
          </button>
          <button onClick={() => setRightTab('page')} className={`flex-1 py-2.5 ${rightTab === 'page' ? 'text-indigo-600 border-b-2 border-indigo-600' : 'text-slate-500'}`}>
            页面与水印
          </button>
        </div>

        <div className="flex-1 overflow-y-auto p-3.5 space-y-4 text-xs">
          {rightTab === 'cell' ? (
            <>
              <div>
                <label className="block text-slate-500 mb-1 font-medium">单元格类型</label>
                <select
                  value={activeCell?.kind || 'text'}
                  onChange={(e) => {
                    const kind = e.target.value as GridCellDef['kind'];
                    const patch: Partial<GridCellDef> = { kind };
                    if (kind === 'diagonal' && !activeCell?.diagonal) patch.diagonal = { titles: ['行维度', '列维度'] };
                    if (kind === 'formula' && !activeCell?.formula) patch.formula = '=SUM(C3)';
                    if (kind === 'barcode' && !activeCell?.barcode) patch.barcode = { format: 'code128', value: 'IG2026001', showText: true };
                    if (kind === 'qrcode' && !activeCell?.qrcode) patch.qrcode = { value: 'https://inkgrid.dev' };
                    upsertCell(activeRow, activeCol, patch);
                  }}
                  className="w-full rounded-md border border-slate-200 px-2 py-1.5 bg-white"
                >
                  <option value="text">文本 / 插值</option>
                  <option value="field">数据集字段绑定</option>
                  <option value="formula">表达式 / 汇总公式</option>
                  <option value="diagonal">中式斜线表头</option>
                  <option value="barcode">矢量条形码</option>
                  <option value="qrcode">矢量二维码</option>
                  <option value="chart">纯 Go 矢量图表</option>
                </select>
              </div>

              {(!activeCell || activeCell.kind === 'text') && (
                <div>
                  <label className="block text-slate-500 mb-1 font-medium">文本内容（支持 {'${expr}'}）</label>
                  <textarea rows={3} value={activeCell?.value || ''} onChange={(e) => upsertCell(activeRow, activeCol, { kind: 'text', value: e.target.value })} className="w-full rounded-md border border-slate-200 p-2 font-mono text-[11px]" />
                </div>
              )}

              {activeCell?.kind === 'formula' && (
                <div className="space-y-2">
                  <label className="block text-slate-500 font-medium">表达式公式</label>
                  <textarea rows={3} value={activeCell.formula || ''} onChange={(e) => upsertCell(activeRow, activeCol, { formula: e.target.value })} className="w-full rounded-md border border-slate-200 p-2 font-mono text-[11px] text-indigo-700" />
                  <div className="flex flex-wrap gap-1">
                    {['=SUM(F4)', '=RMB(SUM(F4))', '=PAGE_SUM(F4)', '=ROW_NUM()', '=RATIO(D4, D4)'].map((fn) => (
                      <button key={fn} onClick={() => upsertCell(activeRow, activeCol, { formula: fn })} className="px-1.5 py-0.5 text-[10px] rounded bg-indigo-50 text-indigo-700 hover:bg-indigo-100 font-mono">
                        {fn}
                      </button>
                    ))}
                  </div>
                </div>
              )}

              {activeCell?.kind === 'field' && (
                <div className="space-y-2.5 p-2.5 rounded-lg bg-slate-50 border border-slate-200/80">
                  <div className="grid grid-cols-2 gap-2">
                    <div>
                      <label className="block text-[11px] text-slate-500 mb-1">数据集</label>
                      <input value={activeCell.binding?.dataset || ''} onChange={(e) => upsertCell(activeRow, activeCol, { binding: { ...(activeCell.binding || { dataset: '', field: '' }), dataset: e.target.value } })} className="w-full rounded border border-slate-200 px-2 py-1 bg-white" />
                    </div>
                    <div>
                      <label className="block text-[11px] text-slate-500 mb-1">字段名</label>
                      <input value={activeCell.binding?.field || ''} onChange={(e) => upsertCell(activeRow, activeCol, { binding: { ...(activeCell.binding || { dataset: '', field: '' }), field: e.target.value } })} className="w-full rounded border border-slate-200 px-2 py-1 bg-white" />
                    </div>
                  </div>
                  <div className="grid grid-cols-2 gap-2">
                    <div>
                      <label className="block text-[11px] text-slate-500 mb-1">取数模式</label>
                      <select value={activeCell.binding?.mode || 'list'} onChange={(e) => upsertCell(activeRow, activeCol, { binding: { ...(activeCell.binding!), mode: e.target.value as 'list' | 'group' | 'summary' } })} className="w-full rounded border border-slate-200 px-1.5 py-1 bg-white">
                        <option value="list">列表展开</option>
                        <option value="group">分组去重</option>
                        <option value="summary">交叉汇总</option>
                      </select>
                    </div>
                    <div>
                      <label className="block text-[11px] text-slate-500 mb-1">汇总方式</label>
                      <select value={activeCell.binding?.summaryOp || 'sum'} onChange={(e) => upsertCell(activeRow, activeCol, { binding: { ...(activeCell.binding!), summaryOp: e.target.value as 'sum' } })} className="w-full rounded border border-slate-200 px-1.5 py-1 bg-white">
                        <option value="sum">求和 (SUM)</option>
                        <option value="avg">均值 (AVG)</option>
                        <option value="count">计数 (COUNT)</option>
                        <option value="min">最小 (MIN)</option>
                        <option value="max">最大 (MAX)</option>
                      </select>
                    </div>
                  </div>
                </div>
              )}

              {activeCell?.kind === 'diagonal' && (
                <div>
                  <label className="block text-slate-500 mb-1 font-medium">斜线标题（逗号分隔，2 或 3 项）</label>
                  <input
                    value={(activeCell.diagonal?.titles || []).join(',')}
                    onChange={(e) => upsertCell(activeRow, activeCol, { diagonal: { titles: e.target.value.split(/[,，]/).map((s) => s.trim()).filter(Boolean) } })}
                    className="w-full rounded-md border border-slate-200 px-2 py-1.5"
                  />
                </div>
              )}

              <div className="space-y-2.5 pt-2 border-t border-slate-100">
                <div className="font-semibold text-slate-700">父子格与动态扩展</div>
                <div className="grid grid-cols-3 gap-1.5">
                  {(['none', 'down', 'right'] as const).map((dir) => (
                    <button key={dir} onClick={() => upsertCell(activeRow, activeCol, { expand: dir })} className={`py-1 rounded border text-[11px] ${(activeCell?.expand || 'none') === dir ? 'bg-indigo-600 text-white border-indigo-600' : 'border-slate-200 text-slate-600 hover:bg-slate-50'}`}>
                      {dir === 'none' ? '不扩展' : dir === 'down' ? '↓ 纵向' : '→ 横向'}
                    </button>
                  ))}
                </div>
                <div className="grid grid-cols-2 gap-2">
                  <div>
                    <label className="block text-[11px] text-blue-600 mb-1">左父格 (Left)</label>
                    <input value={activeCell?.leftParent || 'auto'} onChange={(e) => upsertCell(activeRow, activeCol, { leftParent: e.target.value })} className="w-full rounded border border-slate-200 px-2 py-1 font-mono" />
                  </div>
                  <div>
                    <label className="block text-[11px] text-purple-600 mb-1">上父格 (Top)</label>
                    <input value={activeCell?.topParent || 'auto'} onChange={(e) => upsertCell(activeRow, activeCol, { topParent: e.target.value })} className="w-full rounded border border-slate-200 px-2 py-1 font-mono" />
                  </div>
                </div>
              </div>

              <div className="space-y-2.5 pt-2 border-t border-slate-100">
                <div className="font-semibold text-slate-700">样式与数字格式</div>
                <div className="grid grid-cols-3 gap-2">
                  <div>
                    <label className="block text-[11px] text-slate-500 mb-1">字号(pt)</label>
                    <input type="number" step="0.5" value={activeCell?.style?.fontSize || 9.5} onChange={(e) => upsertCell(activeRow, activeCol, { style: { ...(activeCell?.style || {}), fontSize: Number(e.target.value) } })} className="w-full rounded border border-slate-200 px-1.5 py-1 text-center font-mono" />
                  </div>
                  <div>
                    <label className="block text-[11px] text-slate-500 mb-1">对齐</label>
                    <select value={activeCell?.style?.align || 'left'} onChange={(e) => upsertCell(activeRow, activeCol, { style: { ...(activeCell?.style || {}), align: e.target.value as 'left' | 'center' | 'right' } })} className="w-full rounded border border-slate-200 px-1 py-1 bg-white">
                      <option value="left">居左</option>
                      <option value="center">居中</option>
                      <option value="right">居右</option>
                    </select>
                  </div>
                  <div className="flex items-end">
                    <button onClick={() => upsertCell(activeRow, activeCol, { style: { ...(activeCell?.style || {}), bold: !activeCell?.style?.bold } })} className={`w-full py-1 rounded border font-bold ${activeCell?.style?.bold ? 'bg-slate-900 text-white border-slate-900' : 'border-slate-200'}`}>
                      B
                    </button>
                  </div>
                </div>
                <div className="grid grid-cols-2 gap-2">
                  <div>
                    <label className="block text-[11px] text-slate-500 mb-1">文字色</label>
                    <input type="color" value={activeCell?.style?.color || '#0f172a'} onChange={(e) => upsertCell(activeRow, activeCol, { style: { ...(activeCell?.style || {}), color: e.target.value } })} className="w-full h-7 rounded border border-slate-200 cursor-pointer" />
                  </div>
                  <div>
                    <label className="block text-[11px] text-slate-500 mb-1">背景色</label>
                    <input type="color" value={activeCell?.style?.bgColor || '#ffffff'} onChange={(e) => upsertCell(activeRow, activeCol, { style: { ...(activeCell?.style || {}), bgColor: e.target.value } })} className="w-full h-7 rounded border border-slate-200 cursor-pointer" />
                  </div>
                </div>
                <div>
                  <label className="block text-[11px] text-slate-500 mb-1">数字/会计格式</label>
                  <select value={activeCell?.style?.format || ''} onChange={(e) => upsertCell(activeRow, activeCol, { style: { ...(activeCell?.style || {}), format: e.target.value } })} className="w-full rounded border border-slate-200 px-2 py-1 bg-white font-mono">
                    <option value="">默认原样</option>
                    <option value="#,##0.00">千分位 (#,##0.00)</option>
                    <option value="¥#,##0.00">人民币 (¥#,##0.00)</option>
                    <option value="0.0%">百分比 (0.0%)</option>
                    <option value="YYYY-MM-DD">日期 (YYYY-MM-DD)</option>
                  </select>
                </div>
              </div>

              <div className="space-y-2 pt-2 border-t border-slate-100">
                <div className="font-semibold text-slate-700">行列物理尺寸 (mm)</div>
                <div className="grid grid-cols-2 gap-2">
                  <div>
                    <label className="block text-[11px] text-slate-500 mb-1">第 {activeRow + 1} 行高</label>
                    <input type="number" step="0.5" value={grid.rows[activeRow]?.heightMm || 8} onChange={(e) => mutateGrid((d) => { d.grid!.rows[activeRow].heightMm = Math.max(4, Number(e.target.value)); })} className="w-full rounded border border-slate-200 px-1.5 py-1 text-center font-mono" />
                  </div>
                  <div>
                    <label className="block text-[11px] text-slate-500 mb-1">{colToLetters(activeCol)} 列宽</label>
                    <input type="number" step="1" value={grid.columns[activeCol]?.widthMm || 25} onChange={(e) => mutateGrid((d) => { d.grid!.columns[activeCol].widthMm = Math.max(6, Number(e.target.value)); })} className="w-full rounded border border-slate-200 px-1.5 py-1 text-center font-mono" />
                  </div>
                </div>
              </div>
            </>
          ) : (
            <div className="space-y-4">
              <div>
                <label className="block text-slate-500 mb-1 font-medium">纸张预设</label>
                <select
                  value={template.pageSetup.paper}
                  onChange={(e) => {
                    const p = e.target.value as PaperPreset;
                    const info = PAPER_PRESETS[p];
                    mutateGrid((d) => {
                      d.pageSetup.paper = p;
                      if (p !== 'CUSTOM' && info) {
                        d.pageSetup.widthMm = info.widthMm;
                        d.pageSetup.heightMm = info.heightMm;
                        d.pageSetup.continuous = !!info.continuous;
                      }
                    });
                  }}
                  className="w-full rounded-md border border-slate-200 px-2 py-1.5 bg-white"
                >
                  {Object.entries(PAPER_PRESETS).map(([k, v]) => (
                    <option key={k} value={k}>{v.label}</option>
                  ))}
                </select>
              </div>
              <div className="grid grid-cols-2 gap-2">
                <div>
                  <label className="block text-[11px] text-slate-500 mb-1">纸张方向</label>
                  <select
                    value={template.pageSetup.orientation || 'portrait'}
                    onChange={(e) =>
                      mutateGrid((d) => {
                        const next = e.target.value as 'portrait' | 'landscape';
                        if (next !== d.pageSetup.orientation) {
                          const w = d.pageSetup.widthMm;
                          d.pageSetup.widthMm = d.pageSetup.heightMm;
                          d.pageSetup.heightMm = w;
                        }
                        d.pageSetup.orientation = next;
                      })
                    }
                    className="w-full rounded border border-slate-200 px-2 py-1 bg-white"
                  >
                    <option value="portrait">纵向</option>
                    <option value="landscape">横向</option>
                  </select>
                </div>
                <div>
                  <label className="block text-[11px] text-slate-500 mb-1">固定每页明细行数</label>
                  <input type="number" min={0} value={grid.pagination?.fixedDetailRowsPerPage || 0} onChange={(e) => mutateGrid((d) => { d.grid!.pagination = { ...(d.grid!.pagination || {}), fixedDetailRowsPerPage: Math.max(0, Number(e.target.value)) }; })} className="w-full rounded border border-slate-200 px-2 py-1" />
                </div>
              </div>
              <label className="flex items-center gap-2 p-2.5 rounded-lg bg-indigo-50/70 border border-indigo-100 cursor-pointer">
                <input type="checkbox" checked={!!grid.pagination?.padBlankRows} onChange={(e) => mutateGrid((d) => { d.grid!.pagination = { ...(d.grid!.pagination || {}), padBlankRows: e.target.checked }; })} className="rounded text-indigo-600" />
                <span className="text-indigo-900 font-medium">末页不足固定行数时自动补带边框空行</span>
              </label>
              <div className="p-2.5 rounded-lg bg-slate-50 border border-slate-200 space-y-2">
                <label className="flex items-center justify-between cursor-pointer">
                  <span className="font-semibold text-slate-700">防伪倾斜水印</span>
                  <input
                    type="checkbox"
                    checked={!!template.pageSetup.watermark?.enabled}
                    onChange={(e) =>
                      mutateGrid((d) => {
                        d.pageSetup.watermark = {
                          enabled: e.target.checked,
                          text: d.pageSetup.watermark?.text || '墨格内部机密 · 严禁外传',
                          fontSize: d.pageSetup.watermark?.fontSize || 30,
                          color: d.pageSetup.watermark?.color || '#94A3B8',
                          opacity: d.pageSetup.watermark?.opacity || 0.2,
                          angle: d.pageSetup.watermark?.angle ?? -28,
                        };
                      })
                    }
                  />
                </label>
                {template.pageSetup.watermark?.enabled && (
                  <input value={template.pageSetup.watermark.text} onChange={(e) => mutateGrid((d) => { d.pageSetup.watermark!.text = e.target.value; })} className="w-full rounded border border-slate-200 bg-white px-2 py-1 text-xs" />
                )}
              </div>
            </div>
          )}
        </div>
      </aside>

      {/* Grid Right-Click Context Menu */}
      {ctxMenu && (
        <div
          onClick={(e) => e.stopPropagation()}
          style={{ left: Math.min(ctxMenu.x, window.innerWidth - 200), top: Math.min(ctxMenu.y, window.innerHeight - 310) }}
          className="fixed z-50 w-48 bg-white rounded-xl shadow-2xl border border-slate-200 py-1.5 text-xs text-slate-700"
        >
          <div className="px-3 py-1 text-[10px] text-slate-400 font-mono">单元格 {coordToA1(ctxMenu.r, ctxMenu.c)}</div>
          <button onClick={() => { beginInlineEdit(ctxMenu.r, ctxMenu.c); setCtxMenu(null); }} className="w-full px-3 py-1.5 text-left hover:bg-indigo-50 hover:text-indigo-700 flex items-center gap-2">
            <Pencil className="w-3.5 h-3.5" /> 就地编辑内容
          </button>
          <button onClick={() => { handleMerge(); setCtxMenu(null); }} className="w-full px-3 py-1.5 text-left hover:bg-slate-50 flex items-center gap-2">
            <Combine className="w-3.5 h-3.5" /> 合并选中区域
          </button>
          <button onClick={() => { handleUnmerge(); setCtxMenu(null); }} className="w-full px-3 py-1.5 text-left hover:bg-slate-50 flex items-center gap-2">
            <Split className="w-3.5 h-3.5" /> 拆分合并单元格
          </button>
          <div className="my-1 border-t border-slate-100" />
          <button onClick={() => { insertRowAt(ctxMenu.r); setCtxMenu(null); }} className="w-full px-3 py-1.5 text-left hover:bg-slate-50 flex items-center gap-2">
            <Plus className="w-3.5 h-3.5 text-indigo-600" /> 在上方插入一行
          </button>
          <button onClick={() => { insertRowAt(ctxMenu.r + 1); setCtxMenu(null); }} className="w-full px-3 py-1.5 text-left hover:bg-slate-50 flex items-center gap-2">
            <Plus className="w-3.5 h-3.5 text-indigo-600" /> 在下方插入一行
          </button>
          <button onClick={() => { insertColAt(ctxMenu.c); setCtxMenu(null); }} className="w-full px-3 py-1.5 text-left hover:bg-slate-50 flex items-center gap-2">
            <Plus className="w-3.5 h-3.5 text-emerald-600" /> 在左侧插入一列
          </button>
          <button onClick={() => { insertColAt(ctxMenu.c + 1); setCtxMenu(null); }} className="w-full px-3 py-1.5 text-left hover:bg-slate-50 flex items-center gap-2">
            <Plus className="w-3.5 h-3.5 text-emerald-600" /> 在右侧插入一列
          </button>
          <div className="my-1 border-t border-slate-100" />
          <div className="px-3 py-1 flex items-center gap-1 flex-wrap">
            {BAND_ORDER.map((b) => (
              <button key={b} onClick={() => { setRowBand(ctxMenu.r, b); setCtxMenu(null); }} className={`px-1.5 py-0.5 rounded border text-[10px] ${BAND_META[b].cls}`}>
                {BAND_META[b].label}
              </button>
            ))}
          </div>
          <div className="my-1 border-t border-slate-100" />
          <button onClick={() => { clearCell(ctxMenu.r, ctxMenu.c); setCtxMenu(null); }} className="w-full px-3 py-1.5 text-left hover:bg-slate-50 flex items-center gap-2">
            <Eraser className="w-3.5 h-3.5" /> 清空单元格内容
          </button>
          {grid.rows.length > 1 && (
            <button onClick={() => { handleDeleteRow(ctxMenu.r); setCtxMenu(null); }} className="w-full px-3 py-1.5 text-left hover:bg-rose-50 text-rose-600 flex items-center gap-2">
              <Trash2 className="w-3.5 h-3.5" /> 删除第 {ctxMenu.r + 1} 行
            </button>
          )}
          {grid.columns.length > 1 && (
            <button onClick={() => { handleDeleteCol(ctxMenu.c); setCtxMenu(null); }} className="w-full px-3 py-1.5 text-left hover:bg-rose-50 text-rose-600 flex items-center gap-2">
              <Trash2 className="w-3.5 h-3.5" /> 删除 {colToLetters(ctxMenu.c)} 列
            </button>
          )}
        </div>
      )}
    </div>
  );
};
