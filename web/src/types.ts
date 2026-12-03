export type Mode = 'grid' | 'form';

export type PaperPreset =
  | 'A4'
  | 'A5'
  | 'A3'
  | 'DOT_241_2'
  | 'DOT_241_3'
  | 'THERMAL_80'
  | 'THERMAL_58'
  | 'LABEL_100_150'
  | 'INVOICE_VAT'
  | 'CUSTOM';

export const PAPER_PRESETS: Record<PaperPreset, { label: string; widthMm: number; heightMm: number; continuous?: boolean }> = {
  A4: { label: 'A4 (210×297mm)', widthMm: 210, heightMm: 297 },
  A5: { label: 'A5 (148×210mm)', widthMm: 148, heightMm: 210 },
  A3: { label: 'A3 (297×420mm)', widthMm: 297, heightMm: 420 },
  DOT_241_2: { label: '针式二等分 (241×140mm)', widthMm: 241, heightMm: 140 },
  DOT_241_3: { label: '针式三等分 (241×93.1mm)', widthMm: 241, heightMm: 93.1 },
  INVOICE_VAT: { label: '增值税发票 (240×140mm)', widthMm: 240, heightMm: 140 },
  LABEL_100_150: { label: '电子面单 (100×150mm)', widthMm: 100, heightMm: 150 },
  THERMAL_80: { label: '80mm 热敏连续纸', widthMm: 80, heightMm: 200, continuous: true },
  THERMAL_58: { label: '58mm 热敏连续纸', widthMm: 58, heightMm: 200, continuous: true },
  CUSTOM: { label: '自定义毫米尺寸', widthMm: 210, heightMm: 297 },
};

export interface BorderSide {
  width: number;
  color?: string;
  style?: 'solid' | 'dashed' | 'double';
}

export interface BorderSet {
  all?: BorderSide;
  top?: BorderSide;
  right?: BorderSide;
  bottom?: BorderSide;
  left?: BorderSide;
}

export interface Style {
  extends?: string;
  fontFamily?: string;
  fontSize?: number;
  bold?: boolean;
  italic?: boolean;
  underline?: boolean;
  strikethrough?: boolean;
  color?: string;
  bgColor?: string;
  align?: 'left' | 'center' | 'right';
  valign?: 'top' | 'middle' | 'bottom';
  wrap?: boolean;
  shrinkToFit?: boolean;
  lineHeight?: number;
  border?: BorderSet;
  format?: string;
}

export interface PageSetup {
  paper: PaperPreset;
  widthMm: number;
  heightMm: number;
  orientation?: 'portrait' | 'landscape';
  continuous?: boolean;
  margins: { top: number; right: number; bottom: number; left: number };
  printOffset?: { x: number; y: number };
  watermark?: { enabled: boolean; text: string; fontSize?: number; color?: string; opacity?: number; angle?: number };
}

export interface DatasetDef {
  name: string;
  type: 'push' | 'sql' | 'http' | 'csv';
  datasourceId?: string;
  query?: string;
  jsonPath?: string;
  sampleData?: Record<string, unknown>[];
}

export type BandType = 'reportHeader' | 'pageHeader' | 'detail' | 'pageFooter' | 'reportFooter';

export interface GridCellDef {
  row: number;
  col: number;
  rowSpan?: number;
  colSpan?: number;
  kind: 'text' | 'field' | 'formula' | 'diagonal' | 'image' | 'barcode' | 'qrcode' | 'chart';
  value?: string;
  formula?: string;
  binding?: {
    dataset: string;
    field: string;
    mode?: 'list' | 'group' | 'summary';
    summaryOp?: 'sum' | 'avg' | 'count' | 'min' | 'max' | 'first';
  };
  diagonal?: { titles: string[]; direction?: string };
  barcode?: { format: string; value: string; showText?: boolean };
  qrcode?: { value: string; ecLevel?: string };
  image?: { assetId?: string; dataUri?: string; fit?: string; opacity?: number };
  chart?: { type: string; dataset: string; labelField: string; valueField: string; title?: string; color?: string };
  expand?: 'none' | 'down' | 'right';
  leftParent?: string;
  topParent?: string;
  mergeSameValue?: boolean;
  styleRef?: string;
  style?: Style;
  conditionalStyles?: { when: string; style: Style }[];
}

export interface GridDef {
  columns: { widthMm: number }[];
  rows: { heightMm: number; band?: BandType; autoHeight?: boolean }[];
  pagination?: {
    fixedDetailRowsPerPage?: number;
    padBlankRows?: boolean;
    blankRowTemplateRow?: number;
    repeatHorizontalHeaderCols?: number;
  };
  cells: GridCellDef[];
}

export interface FormTableColumn {
  title?: string;
  widthMm: number;
  value: string;
  style?: Style;
}

export interface FormElement {
  id: string;
  kind: 'text' | 'line' | 'rect' | 'barcode' | 'qrcode' | 'image' | 'table';
  xMm: number;
  yMm: number;
  widthMm: number;
  heightMm: number;
  rotation?: number;
  zIndex?: number;
  repeatOnEveryPage?: boolean;
  visibleWhen?: string;
  value?: string;
  styleRef?: string;
  style?: Style;
  lineWidthMm?: number;
  lineStyle?: 'solid' | 'dashed';
  strokeColor?: string;
  fillColor?: string;
  borderRadiusMm?: number;
  barcodeFormat?: string;
  showText?: boolean;
  ecLevel?: string;
  assetId?: string;
  dataUri?: string;
  opacity?: number;
  dataset?: string;
  showHeader?: boolean;
  headerHeightMm?: number;
  headerStyle?: Style;
  rowHeightMm?: number;
  maxRowsPerPage?: number;
  overflowBehavior?: 'paginate' | 'grow';
  columns?: FormTableColumn[];
}

export interface FormBackground {
  assetId?: string;
  dataUri?: string;
  opacity?: number;
  printBackground?: boolean;
  offsetXMm?: number;
  offsetYMm?: number;
  widthMm?: number;
  heightMm?: number;
}

export interface FormDef {
  background?: FormBackground;
  elements: FormElement[];
}

export interface Template {
  schemaVersion: string;
  mode: Mode;
  name: string;
  description?: string;
  pageSetup: PageSetup;
  parameters?: { name: string; label?: string; type: string; defaultValue?: unknown }[];
  datasets?: DatasetDef[];
  styles?: Record<string, Style>;
  grid?: GridDef;
  form?: FormDef;
}

export interface TemplateSummary {
  id: string;
  name: string;
  description: string;
  mode: Mode;
  paper: string;
  isBuiltin: boolean;
  version: number;
  definition?: Template;
  createdAt: string;
  updatedAt: string;
}

export interface LayoutTextLine {
  text: string;
  offsetX: number;
  offsetY: number;
  widthMm: number;
}

export interface DrawOp {
  kind: 'rect' | 'line' | 'text' | 'image' | 'barcode' | 'qrcode';
  zIndex?: number;
  x: number;
  y: number;
  w?: number;
  h?: number;
  x2?: number;
  y2?: number;
  fillColor?: string;
  strokeColor?: string;
  strokeWidth?: number;
  lineStyle?: string;
  radius?: number;
  opacity?: number;
  rotation?: number;
  fontFamily?: string;
  fontSizePt?: number;
  bold?: boolean;
  italic?: boolean;
  underline?: boolean;
  color?: string;
  align?: string;
  lines?: LayoutTextLine[];
  assetId?: string;
  dataUri?: string;
  format?: string;
  content?: string;
  showText?: boolean;
}

export interface LayoutPage {
  pageNumber: number;
  totalPages: number;
  widthMm: number;
  heightMm: number;
  background?: {
    assetId?: string;
    dataUri?: string;
    opacity: number;
    printBackground: boolean;
    xMm: number;
    yMm: number;
    widthMm: number;
    heightMm: number;
  };
  watermark?: {
    text: string;
    fontSizePt: number;
    color: string;
    opacity: number;
    angle: number;
  };
  ops: DrawOp[];
}

export interface LayoutDocument {
  schemaVersion: string;
  title: string;
  pages: LayoutPage[];
  fontsUsed: string[];
  stats: { durationMs: number; totalPages: number; expandedRows?: number; expandedCols?: number };
}

export function colToLetters(col: number): string {
  let c = col + 1;
  let out = '';
  while (c > 0) {
    const rem = (c - 1) % 26;
    out = String.fromCharCode(65 + rem) + out;
    c = Math.floor((c - 1) / 26);
  }
  return out;
}

export function coordToA1(row: number, col: number): string {
  return `${colToLetters(col)}${row + 1}`;
}

export function parseA1(ref: string): { row: number; col: number } | null {
  const m = /^([A-Za-z]+)(\d+)$/.exec(ref.trim());
  if (!m) return null;
  let col = 0;
  for (const ch of m[1].toUpperCase()) {
    col = col * 26 + (ch.charCodeAt(0) - 64);
  }
  const row = parseInt(m[2], 10) - 1;
  if (row < 0 || col <= 0) return null;
  return { row, col: col - 1 };
}

export function resolveCellStyle(styles: Record<string, Style> | undefined, ref?: string, inline?: Style): Style {
  let base: Style = {};
  if (ref && styles && styles[ref]) {
    const chain: Style[] = [];
    let cur: string | undefined = ref;
    const seen = new Set<string>();
    while (cur && styles[cur] && !seen.has(cur)) {
      seen.add(cur);
      chain.unshift(styles[cur]);
      cur = styles[cur].extends;
    }
    for (const s of chain) base = { ...base, ...s };
  }
  return inline ? { ...base, ...inline } : base;
}
