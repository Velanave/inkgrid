import React, { useState } from 'react';
import { Check, Code2, Copy, X } from 'lucide-react';

interface Props {
  open: boolean;
  onClose: () => void;
  templateId: string;
  templateName: string;
}

export const EmbedModal: React.FC<Props> = ({ open, onClose, templateId, templateName }) => {
  const [tab, setTab] = useState<'html' | 'curl' | 'java' | 'python'>('html');
  const [copied, setCopied] = useState(false);

  if (!open) return null;

  const origin = window.location.origin;

  const snippets: Record<typeof tab, string> = {
    html: `<!-- 零框架依赖：Vue2/Vue3/React/若依/纯HTML 5行代码嵌入「${templateName}」 -->
<script src="${origin}/sdk/inkgrid-sdk.umd.js"></script>

<inkgrid-viewer
  id="viewer"
  server="${origin}"
  template-id="${templateId}"
  style="width: 100%; height: 760px;">
</inkgrid-viewer>

<script>
  // 无状态 Push JSON 渲染，报表引擎无需直连业务数据库！
  document.getElementById('viewer').setData({
    order: { orderNo: 'SH-2026-888', customer: '示例科技有限公司', date: '2026-12-03' }
  });
</script>`,

    curl: `# 无状态 Push JSON 直接渲染纯 Go 矢量 PDF（<30ms，零 Headless Chrome）
curl -X POST "${origin}/api/v1/templates/${templateId}/render" \\
  -H "Content-Type: application/json" \\
  -d '{
    "format": "pdf",
    "printOffset": { "x": 0.0, "y": 0.0 },
    "datasets": {
      "order": { "orderNo": "SH-2026-888", "customer": "星辰精密" }
    }
  }' --output report.pdf`,

    java: `// Java / SpringBoot / 若依 5 行代码对接 InkGrid，告别 JVM 报表 OOM
HttpClient client = HttpClient.newHttpClient();
String body = """
  {"format":"pdf","datasets":{"order":{"orderNo":"SH-2026-888"}}}
""";
HttpRequest req = HttpRequest.newBuilder(URI.create("${origin}/api/v1/templates/${templateId}/render"))
    .header("Content-Type", "application/json")
    .POST(HttpRequest.BodyPublishers.ofString(body)).build();
byte[] pdfBytes = client.send(req, HttpResponse.BodyHandlers.ofByteArray()).body();`,

    python: `# Python / FastAPI / Django 一键导出矢量 PDF 或原生 Excel (.xlsx)
import requests

resp = requests.post(
    "${origin}/api/v1/templates/${templateId}/render",
    json={"format": "pdf", "datasets": {"order": {"orderNo": "SH-2026-888"}}},
)
open("report.pdf", "wb").write(resp.content)`,
  };

  const handleCopy = () => {
    navigator.clipboard.writeText(snippets[tab]);
    setCopied(true);
    setTimeout(() => setCopied(false), 1800);
  };

  return (
    <div className="fixed inset-0 z-50 flex items-center justify-center bg-slate-900/40 backdrop-blur-[1px] p-4">
      <div className="bg-white rounded-xl shadow-2xl border border-slate-200 w-[680px] max-w-full overflow-hidden">
        <div className="px-5 py-3.5 border-b border-slate-200 flex items-center justify-between">
          <div className="flex items-center gap-2 font-semibold text-slate-900 text-sm">
            <Code2 className="w-4 h-4 text-indigo-600" />
            语言无关集成与嵌入式 SDK（{templateName}）
          </div>
          <button onClick={onClose} className="p-1 text-slate-400 hover:text-slate-700"><X className="w-4 h-4" /></button>
        </div>

        <div className="px-5 pt-3 flex items-center justify-between border-b border-slate-100">
          <div className="flex gap-1 text-xs">
            {([
              ['html', 'Web Component 嵌入'],
              ['curl', 'REST Push API (cURL)'],
              ['java', 'Java / 若依'],
              ['python', 'Python'],
            ] as const).map(([k, lbl]) => (
              <button
                key={k}
                onClick={() => setTab(k)}
                className={`px-3 py-2 font-medium border-b-2 transition-colors ${tab === k ? 'border-indigo-600 text-indigo-600' : 'border-transparent text-slate-500 hover:text-slate-800'}`}
              >
                {lbl}
              </button>
            ))}
          </div>
          <button
            onClick={handleCopy}
            className="mb-1.5 px-2.5 py-1 rounded-md border border-slate-200 text-xs flex items-center gap-1 hover:bg-slate-50"
          >
            {copied ? <Check className="w-3.5 h-3.5 text-emerald-600" /> : <Copy className="w-3.5 h-3.5" />}
            {copied ? '已复制' : '复制代码'}
          </button>
        </div>

        <div className="p-5">
          <pre className="bg-slate-950 text-slate-100 rounded-lg p-4 text-xs font-mono overflow-x-auto leading-relaxed">
            {snippets[tab]}
          </pre>
        </div>
      </div>
    </div>
  );
};
