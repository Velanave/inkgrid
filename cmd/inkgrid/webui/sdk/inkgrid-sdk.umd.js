(function(i,t){typeof exports=="object"&&typeof module<"u"?t(exports):typeof define=="function"&&define.amd?define(["exports"],t):(i=typeof globalThis<"u"?globalThis:i||self,t(i.InkGridSDK={}))})(this,(function(i){"use strict";var p=Object.defineProperty;var l=(i,t,n)=>t in i?p(i,t,{enumerable:!0,configurable:!0,writable:!0,value:n}):i[t]=n;var r=(i,t,n)=>l(i,typeof t!="symbol"?t+"":t,n);class t extends HTMLElement{constructor(){super();r(this,"shadow");r(this,"datasets");r(this,"params");r(this,"printOffset",{x:0,y:0});this.shadow=this.attachShadow({mode:"open"})}static get observedAttributes(){return["server","template-id","token"]}connectedCallback(){this.renderShell(),this.refresh()}attributeChangedCallback(){this.isConnected&&this.refresh()}setData(s,e){this.datasets=s,this.params=e,this.refresh()}setPrintOffset(s,e){this.printOffset={x:s,y:e},this.refresh()}get server(){return(this.getAttribute("server")||"").replace(/\/$/,"")}get templateId(){return this.getAttribute("template-id")||""}renderShell(){var s,e;this.shadow.innerHTML=`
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
    `,(s=this.shadow.getElementById("btn-pdf"))==null||s.addEventListener("click",()=>this.download("pdf")),(e=this.shadow.getElementById("btn-xlsx"))==null||e.addEventListener("click",()=>this.download("xlsx"))}async refresh(){const s=this.shadow.getElementById("stage");if(!(!s||!this.templateId))try{const e=await fetch(`${this.server}/api/v1/templates/${this.templateId}/render`,{method:"POST",headers:{"Content-Type":"application/json",...this.getAttribute("token")?{"X-InkGrid-Token":this.getAttribute("token")}:{}},body:JSON.stringify({format:"svg",page:1,datasets:this.datasets,params:this.params,printOffset:this.printOffset})});if(!e.ok)throw new Error(`渲染失败 (${e.status})`);const a=await e.text();s.innerHTML=`<div class="paper">${a}</div>`}catch(e){s.innerHTML=`<div class="err">${e.message}</div>`}}async download(s){const e=await fetch(`${this.server}/api/v1/templates/${this.templateId}/render`,{method:"POST",headers:{"Content-Type":"application/json",...this.getAttribute("token")?{"X-InkGrid-Token":this.getAttribute("token")}:{}},body:JSON.stringify({format:s,datasets:this.datasets,params:this.params,printOffset:this.printOffset})});if(!e.ok)return;const a=await e.blob(),d=URL.createObjectURL(a),o=document.createElement("a");o.href=d,o.download=`${this.templateId}.${s}`,o.click(),setTimeout(()=>URL.revokeObjectURL(d),1e4),this.dispatchEvent(new CustomEvent("exported",{detail:{format:s}}))}}typeof customElements<"u"&&!customElements.get("inkgrid-viewer")&&customElements.define("inkgrid-viewer",t),i.InkGridViewerElement=t,Object.defineProperty(i,Symbol.toStringTag,{value:"Module"})}));
