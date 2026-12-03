/**
 * InkGrid Zero-Framework Embed SDK (<inkgrid-viewer>)
 * Embed Chinese reports & precision pre-printed forms into Vue, React, Angular, or plain HTML in 5 lines.
 */
class InkGridViewerElement extends HTMLElement {
  private shadow: ShadowRoot;
  private datasets: Record<string, unknown> | undefined;
  private params: Record<string, unknown> | undefined;
  private printOffset = { x: 0, y: 0 };

  static get observedAttributes() {
    return ['server', 'template-id', 'token'];
  }

  constructor() {
    super();
    this.shadow = this.attachShadow({ mode: 'open' });
  }

  connectedCallback() {
    this.renderShell();
    this.refresh();
  }

  attributeChangedCallback() {
    if (this.isConnected) this.refresh();
  }

  public setData(datasets: Record<string, unknown>, params?: Record<string, unknown>) {
    this.datasets = datasets;
    this.params = params;
    this.refresh();
  }

  public setPrintOffset(x: number, y: number) {
    this.printOffset = { x, y };
    this.refresh();
  }

  private get server(): string {
    return (this.getAttribute('server') || '').replace(/\/$/, '');
  }

  private get templateId(): string {
    return this.getAttribute('template-id') || '';
  }

  private renderShell() {
    this.shadow.innerHTML = `
      <style>
        :host { display: block; font-family: system-ui, -apple-system, sans-serif; border: 1px solid #e2e8f0; border-radius: 10px; overflow: hidden; background: #f1f5f9; }
        .bar { display: flex; align-items: center; justify-content: space-between; padding: 8px 12px; background: #fff; border-bottom: 1px solid #e2e8f0; font-size: 13px; }
        .title { font-weight: 600; color: #0f172a; }
        .actions { display: flex; gap: 6px; }
        button { cursor: pointer; border: 1px solid #cbd5e1; background: #fff; color: #1e293b; border-radius: 6px; padding: 4px 10px; font-size: 12px; font-weight: 500; }
        button.primary { background: #4f46e5; border-color: #4f46e5; color: #fff; }
        button:hover { opacity: 0.9; }
        .stage { padding: 16px; overflow: auto; display: flex; justify-content: center; min-height: 420px; max-height: calc(100% - 44px); }
        .paper { background: #fff; box-shadow: 0 4px 20px rgba(15,23,42,0.1); }
        .err { color: #dc2626; padding: 24px; font-size: 13px; }
      </style>
      <div class="bar">
        <span class="title">墨格 InkGrid 预览</span>
        <div class="actions">
          <button id="btn-xlsx">导出 Excel</button>
          <button id="btn-pdf" class="primary">导出 / 打印 PDF</button>
        </div>
      </div>
      <div class="stage" id="stage">加载中...</div>
    `;

    this.shadow.getElementById('btn-pdf')?.addEventListener('click', () => this.download('pdf'));
    this.shadow.getElementById('btn-xlsx')?.addEventListener('click', () => this.download('xlsx'));
  }

  public async refresh() {
    const stage = this.shadow.getElementById('stage');
    if (!stage || !this.templateId) return;
    try {
      const resp = await fetch(`${this.server}/api/v1/templates/${this.templateId}/render`, {
        method: 'POST',
        headers: {
          'Content-Type': 'application/json',
          ...(this.getAttribute('token') ? { 'X-InkGrid-Token': this.getAttribute('token')! } : {}),
        },
        body: JSON.stringify({
          format: 'svg',
          page: 1,
          datasets: this.datasets,
          params: this.params,
          printOffset: this.printOffset,
        }),
      });
      if (!resp.ok) throw new Error(`渲染失败 (${resp.status})`);
      const svg = await resp.text();
      stage.innerHTML = `<div class="paper">${svg}</div>`;
    } catch (e) {
      stage.innerHTML = `<div class="err">${(e as Error).message}</div>`;
    }
  }

  private async download(format: 'pdf' | 'xlsx') {
    const resp = await fetch(`${this.server}/api/v1/templates/${this.templateId}/render`, {
      method: 'POST',
      headers: {
        'Content-Type': 'application/json',
        ...(this.getAttribute('token') ? { 'X-InkGrid-Token': this.getAttribute('token')! } : {}),
      },
      body: JSON.stringify({
        format,
        datasets: this.datasets,
        params: this.params,
        printOffset: this.printOffset,
      }),
    });
    if (!resp.ok) return;
    const blob = await resp.blob();
    const url = URL.createObjectURL(blob);
    const a = document.createElement('a');
    a.href = url;
    a.download = `${this.templateId}.${format}`;
    a.click();
    setTimeout(() => URL.revokeObjectURL(url), 10000);
    this.dispatchEvent(new CustomEvent('exported', { detail: { format } }));
  }
}

if (typeof customElements !== 'undefined' && !customElements.get('inkgrid-viewer')) {
  customElements.define('inkgrid-viewer', InkGridViewerElement);
}

export { InkGridViewerElement };
