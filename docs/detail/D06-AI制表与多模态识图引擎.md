# D06 · AI 制表与多模态识图引擎 详细设计

> 版本：v1.0
> 所属模块：`internal/ai`、前端 `web/packages/designer/src/ai/`
> 依据：《02-系统设计》§4.6、R7；《03-技术方案》§1、§4.5
> 跨文档契约：所有 AI 产物必须严格符合 D01 `.ig.json` Schema，并通过 D02/D03 沙箱干跑（Dry-Run）验证后才能交付画布。

---

## 1. 为什么 AI 制表是墨格引爆社区的第一传播点？

传统报表开发最耗时的痛点不是“写 SQL”，而是：
1. 对着一张客户发来的纸质送货单/发票扫描件，手动量毫米坐标、摆 40 个输入框；
2. 对着老板发来的一张 Excel 截图，手调多级合并表头、写父子格关系、写条件格式与 `RMB()` 汇总公式。

墨格将这两类耗时 2 小时的苦活压缩成 **15 秒的“拍图/一句话 → 自动校验自修复 → 上画布微调”**，且完全采用 **BYOK（Bring Your Own Key）开放协议**，社区版免费可用！

---

## 2. BYOK 多模型适配层

统一采用标准 OpenAI Chat Completions 协议（`POST {baseUrl}/chat/completions`，含 `image_url` 多模态支持与 SSE 流式），无厂商 SDK 依赖：

| 预设模板 | 默认 Base URL | 推荐文本模型 | 推荐多模态识图模型 |
|---|---|---|---|
| **DeepSeek** | `https://api.deepseek.com/v1` | `deepseek-chat` | — |
| **阿里云百炼（通义千问）** | `https://dashscope.aliyuncs.com/compatible-mode/v1` | `qwen-plus` / `qwen-max` | `qwen-vl-max` |
| **OpenAI / 兼容代理** | `https://api.openai.com/v1` | `gpt-4o` | `gpt-4o` |
| **本地 Ollama（私有内网）** | `http://127.0.0.1:11434/v1` | `qwen2.5:14b` | `qwen2.5vl:7b` |

* 密钥安全：用户的 API Key 可选择**仅存浏览器当前会话**（随请求经 HTTPS 透传，服务端不落库），或经管理员 AES-256-GCM 加密保存在工作空间配置中。

---

## 3. 核心工作流与“校验-自修复闭环”（守护约束 R7）

大模型直接输出复杂报表 JSON 很容易犯 4 类错误：合并单元格越界/重叠、父子格循环依赖、表达式语法/函数名写错、JSON 截断。墨格的 **Generate → Validate → DryRun → Self-Repair** 闭环确保极高可用率：

```mermaid
flowchart LR
  IN[用户输入:<br/>自然语言 / 单据图片 /<br/>当前数据源 Schema] --> P[Prompt 组装器<br/>注入紧凑 Schema 规范 + 2个少样本示例]
  P --> LLM[调用 BYOK 模型<br/>Structured JSON Output]
  LLM --> EXT[JSON 提取与清理]
  EXT --> VAL[1. pkg/schema.Validate<br/>结构/越界/重叠检查]
  VAL -->|失败| REP{重试次数 < 3?}
  VAL -->|通过| DRY[2. Engine Dry-Run<br/>用样例数据实际跑通扩展与排版]
  DRY -->|失败: 循环父格/公式错| REP
  REP -->|是: 附带精确错误码与 JSON Path 回传| LLM
  REP -->|否| ERR[返回部分草案 + 错误列表供人工修正]
  DRY -->|成功| OUT[SSE 推送合法 .ig.json + 预览 Layout IR]
```

### 3.1 流式反馈协议（SSE）
`POST /api/v1/ai/generate` 以 `text/event-stream` 推送清晰阶段，避免用户干等：
* `event: stage` → `{"stage": "analyzing", "message": "正在分析字段结构与版式..."}`
* `event: stage` → `{"stage": "validating", "message": "正在校验父子格依赖与公式..."}`
* `event: stage` → `{"stage": "repairing", "attempt": 1, "message": "自动修复 1 处合并区域越界..."}`
* `event: result` → `{"template": { ... }, "warnings": [], "summary": "已生成含大区×季度交叉汇总与斜线表头的报表"}`

---

## 4. 三大 AI 场景详细规范

### 场景 1：自然语言生成/修改报表（Text-to-Report & Incremental Edit）
* **新建模式**：输入如“帮我做一份 A4 横向采购入库汇总表，按供应商分组统计入库数量和金额，组内小计，末尾加总计和人民币大写，单价高于 1000 标蓝”。
  * 自动将当前工作空间选中数据集的 `字段名 + 类型 + 样例行` 注入 System Prompt，模型直接写出正确的字段绑定与 `sampleData`，生成完立刻能看到带真实数据的预览！
* **增量修改模式（Edit Current Template）**：当画布上已有模板时，用户输入“把第 3 列金额改成会计千分位并把负数标红，再加一个每页固定 10 行补空行”，将当前 `.ig.json` 作为上下文发送，生成修改后的完整版本，用户可一键“应用”或 `Ctrl+Z` 撤回。

### 场景 2：拍照/扫描件识图还原套打模板（Image-to-Template）
* 用户上传一张纸质单据扫描图（如快递单、入库单、发票）或 Excel 报表截图，并指定纸张尺寸（如 `241 × 140 mm`）与目标模式（`form` 套打 / `grid` 表格）：
  * **Form 套打识别**：多模态模型返回每个动态数据槽位的归一化百分比坐标 `(xPct, yPct, wPct, hPct)`、字段建议名、对齐方式与明细表区域；服务端将百分比坐标按纸张物理 `widthMm / heightMm` 精确换算为毫米坐标，**并自动把用户上传的原图设为 `background.assetId`（`opacity: 0.45`, `printBackground: false`）**！用户只需在画布上微调几毫米即可直接上打印机套打！
  * **Grid 表格识别**：多模态模型识别多级表头层级、合并跨度、斜线表头与明细列结构，生成干净的 `grid` 模式模板。

### 场景 3：属性栏内联公式与 SQL 助手（`POST /api/v1/ai/formula`）
* 在单元格公式框或数据集 SQL 框点击“AI 写公式”，传入当前单元格周围的坐标表（如 `D3=数量, E3=单价, F3=金额`）和用户意图（“计算含 13% 税额并四舍五入保留两位”），直接返回精确合法的表达式 `=ROUND(F3 * 1.13, 2)` 及一句话解释，并经 `internal/expr.Parse` 语法验证通过后才返回前端。
