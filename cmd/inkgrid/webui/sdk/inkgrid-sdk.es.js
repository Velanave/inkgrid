var d = Object.defineProperty;
var p = (i, s, t) => s in i ? d(i, s, { enumerable: !0, configurable: !0, writable: !0, value: t }) : i[s] = t;
var r = (i, s, t) => p(i, typeof s != "symbol" ? s + "" : s, t);
class l extends HTMLElement {
  constructor() {
    super();
    r(this, "shadow");
    r(this, "datasets");
    r(this, "params");
    r(this, "printOffset", { x: 0, y: 0 });
    this.shadow = this.attachShadow({ mode: "open" });
  }
  static get observedAttributes() {
    return ["server", "template-id", "token"];
  }
  connectedCallback() {
    this.renderShell(), this.refresh();
  }
  attributeChangedCallback() {
    this.isConnected && this.refresh();
  }
  setData(t, e) {
    this.datasets = t, this.params = e, this.refresh();
  }
  setPrintOffset(t, e) {
    this.printOffset = { x: t, y: e }, this.refresh();
  }
  get server() {
    return (this.getAttribute("server") || "").replace(/\/$/, "");
  }
  get templateId() {
    return this.getAttribute("template-id") || "";
  }
  renderShell() {
    var t, e;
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
    `, (t = this.shadow.getElementById("btn-pdf")) == null || t.addEventListener("click", () => this.download("pdf")), (e = this.shadow.getElementById("btn-xlsx")) == null || e.addEventListener("click", () => this.download("xlsx"));
  }
  async refresh() {
    const t = this.shadow.getElementById("stage");
    if (!(!t || !this.templateId))
      try {
        const e = await fetch(`${this.server}/api/v1/templates/${this.templateId}/render`, {
          method: "POST",
          headers: {
            "Content-Type": "application/json",
            ...this.getAttribute("token") ? { "X-InkGrid-Token": this.getAttribute("token") } : {}
          },
          body: JSON.stringify({
            format: "svg",
            page: 1,
            datasets: this.datasets,
            params: this.params,
            printOffset: this.printOffset
          })
        });
        if (!e.ok) throw new Error(`渲染失败 (${e.status})`);
        const a = await e.text();
        t.innerHTML = `<div class="paper">${a}</div>`;
      } catch (e) {
        t.innerHTML = `<div class="err">${e.message}</div>`;
      }
  }
  async download(t) {
    const e = await fetch(`${this.server}/api/v1/templates/${this.templateId}/render`, {
      method: "POST",
      headers: {
        "Content-Type": "application/json",
        ...this.getAttribute("token") ? { "X-InkGrid-Token": this.getAttribute("token") } : {}
      },
      body: JSON.stringify({
        format: t,
        datasets: this.datasets,
        params: this.params,
        printOffset: this.printOffset
      })
    });
    if (!e.ok) return;
    const a = await e.blob(), o = URL.createObjectURL(a), n = document.createElement("a");
    n.href = o, n.download = `${this.templateId}.${t}`, n.click(), setTimeout(() => URL.revokeObjectURL(o), 1e4), this.dispatchEvent(new CustomEvent("exported", { detail: { format: t } }));
  }
}
typeof customElements < "u" && !customElements.get("inkgrid-viewer") && customElements.define("inkgrid-viewer", l);
export {
  l as InkGridViewerElement
};
