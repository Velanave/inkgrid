package ai

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/inkgrid/inkgrid/internal/datasource"
	"github.com/inkgrid/inkgrid/internal/seed"
	"github.com/inkgrid/inkgrid/internal/store"
	"github.com/inkgrid/inkgrid/pkg/engine"
	"github.com/inkgrid/inkgrid/pkg/schema"
)

type AgentMessage struct {
	Role    string `json:"role"` // user | assistant
	Content string `json:"content"`
}

type AgentRequest struct {
	Provider        ProviderConfig   `json:"provider"`
	Messages        []AgentMessage   `json:"messages"`
	CurrentTemplate *schema.Template `json:"currentTemplate,omitempty"`
	ImageDataURI    string           `json:"imageDataUri,omitempty"`
}

type AgentEvent struct {
	Type     string           `json:"type"` // thought | tool_call | tool_result | template | message | error | done
	Tool     string           `json:"tool,omitempty"`
	Args     any              `json:"args,omitempty"`
	Result   any              `json:"result,omitempty"`
	Text     string           `json:"text,omitempty"`
	Template *schema.Template `json:"template,omitempty"`
}

type AgentDeps struct {
	Store       *store.Store
	Datasources *datasource.Manager
}

// RunAgent runs a multi-step autonomous Tool-Calling Report Agent (BYOK LLM or Local Autonomous Skills).
func RunAgent(ctx context.Context, deps AgentDeps, req AgentRequest, emit func(AgentEvent)) {
	if len(req.Messages) == 0 {
		emit(AgentEvent{Type: "error", Text: "请输入智能体任务指令"})
		return
	}
	// Clone working template so tools mutate safely before emitting final verified template
	var workingTpl *schema.Template
	if req.CurrentTemplate != nil {
		b, _ := json.Marshal(req.CurrentTemplate)
		workingTpl, _ = schema.Parse(b)
	}

	// If user has no API key configured, run Local Autonomous Tool-Calling Skills so Agent works out-of-the-box!
	if strings.TrimSpace(req.Provider.APIKey) == "" {
		runLocalAutonomousAgent(ctx, deps, req, workingTpl, emit)
		return
	}

	// Full BYOK OpenAI-Compatible Multi-Turn Tool-Calling Loop (up to 6 steps)
	runLLMToolCallingAgent(ctx, deps, req, workingTpl, emit)
}

func runLocalAutonomousAgent(
	ctx context.Context,
	deps AgentDeps,
	req AgentRequest,
	workingTpl *schema.Template,
	emit func(AgentEvent),
) {
	lastMsg := strings.TrimSpace(req.Messages[len(req.Messages)-1].Content)
	low := strings.ToLower(lastMsg)
	emit(AgentEvent{Type: "thought", Text: fmt.Sprintf("收到指令「%s」——正在使用本地零 Key 智能体内核规划工具执行链路（配置 DeepSeek/千问/OpenAI Key 可解锁全自由对话与单据识图）。", lastMsg)})

	// Skill 1: Inspect built-in ERP SQLite DB and autonomously build a live report!
	if strings.Contains(lastMsg, "数据库") || strings.Contains(low, "sql") || strings.Contains(lastMsg, "erp") || strings.Contains(lastMsg, "采购") {
		emit(AgentEvent{Type: "tool_call", Tool: "list_datasources", Args: map[string]any{}})
		dsList, _ := deps.Store.ListDatasources(false)
		var targetDS *store.DatasourceRecord
		for i := range dsList {
			if dsList[i].Type == "sqlite" {
				targetDS = &dsList[i]
				break
			}
		}
		if targetDS == nil {
			emit(AgentEvent{Type: "tool_result", Tool: "list_datasources", Result: "未发现可用 SQLite 演示库"})
			emit(AgentEvent{Type: "message", Text: "当前没有可用的演示数据源，请先在「数据源」面板添加一个 SQLite/MySQL/PostgreSQL 连接。"})
			emit(AgentEvent{Type: "done"})
			return
		}
		info, _ := deps.Datasources.Introspect(ctx, datasource.Config{ID: targetDS.ID, Name: targetDS.Name, Type: targetDS.Type, Settings: targetDS.Settings})
		emit(AgentEvent{Type: "tool_result", Tool: "list_datasources", Result: map[string]any{"datasource": targetDS.Name, "tables": info.Tables}})

		sqlQuery := "SELECT order_no, supplier, order_date, total_amount, status FROM purchase_orders ORDER BY order_date DESC"
		emit(AgentEvent{Type: "tool_call", Tool: "query_datasource", Args: map[string]any{"datasourceId": targetDS.ID, "query": sqlQuery}})
		rows, err := deps.Datasources.Query(ctx, datasource.Config{ID: targetDS.ID, Name: targetDS.Name, Type: targetDS.Type, Settings: targetDS.Settings}, sqlQuery, "", nil, 50)
		if err != nil {
			emit(AgentEvent{Type: "error", Text: "查询失败: " + err.Error()})
			return
		}
		emit(AgentEvent{Type: "tool_result", Tool: "query_datasource", Result: map[string]any{"rowCount": len(rows), "sample": rows}})

		emit(AgentEvent{Type: "tool_call", Tool: "update_template", Args: map[string]any{"action": "build_erp_purchase_report_with_vector_chart"}})
		built := buildPurchaseSQLReport(targetDS.ID, sqlQuery, rows)
		emit(AgentEvent{Type: "tool_result", Tool: "update_template", Result: "已构建含 SQL 实时绑定、状态条件高亮、人民币大写与纯 Go 矢量柱状图的报表"})

		verifyAndEmit(built, emit, fmt.Sprintf("我已自主连接「%s」，执行只读 SQL 拉取了 %d 条真实采购订单，自动构建了完整中式报表（含状态红绿高亮、人民币大写与供应商金额矢量柱状图），并完成 PDF 沙箱验证。点击下方按钮即可应用到画布！", targetDS.Name, len(rows)))
		return
	}

	if workingTpl == nil {
		emit(AgentEvent{Type: "message", Text: "请先打开或选择一个模板，或让我「查询内置 ERP 数据库生成采购报表」。"})
		emit(AgentEvent{Type: "done"})
		return
	}

	// Step 1: Always inspect current template first
	emit(AgentEvent{Type: "tool_call", Tool: "inspect_template", Args: map[string]any{}})
	emit(AgentEvent{Type: "tool_result", Tool: "inspect_template", Result: summarizeTemplate(workingTpl)})

	// Skill 2: Watermark toggle / customize
	if strings.Contains(lastMsg, "水印") {
		if strings.Contains(lastMsg, "去") || strings.Contains(lastMsg, "删") || strings.Contains(lastMsg, "关") {
			emit(AgentEvent{Type: "tool_call", Tool: "update_template", Args: map[string]any{"watermark.enabled": false}})
			workingTpl.PageSetup.Watermark = &schema.Watermark{Enabled: false}
			emit(AgentEvent{Type: "tool_result", Tool: "update_template", Result: "已关闭水印"})
			verifyAndEmit(workingTpl, emit, "已为当前模板关闭防伪水印并通过引擎校验。")
			return
		}
		wmText := "墨格内部机密 · 严禁外传"
		if idx := strings.IndexAny(lastMsg, "：:"); idx >= 0 && idx+1 < len(lastMsg) {
			cand := strings.TrimSpace(lastMsg[idx+1:])
			if cand != "" {
				wmText = cand
			}
		}
		emit(AgentEvent{Type: "tool_call", Tool: "update_template", Args: map[string]any{"watermark.text": wmText, "angle": -28}})
		workingTpl.PageSetup.Watermark = &schema.Watermark{Enabled: true, Text: wmText, FontSize: 30, Color: "#94A3B8", Opacity: 0.22, Angle: -28}
		emit(AgentEvent{Type: "tool_result", Tool: "update_template", Result: "已添加倾斜防伪水印"})
		verifyAndEmit(workingTpl, emit, fmt.Sprintf("已为模板添加倾斜防伪水印「%s」，矢量预览与导出 PDF 将同步生效。", wmText))
		return
	}

	// Skill 3: Fixed rows + Blank row padding
	if strings.Contains(lastMsg, "补空行") || strings.Contains(lastMsg, "固定") {
		if workingTpl.Mode != schema.ModeGrid || workingTpl.Grid == nil {
			emit(AgentEvent{Type: "message", Text: "固定行补空行适用于「中式网格报表 (grid)」模式，请先切换到一个网格报表模板。"})
			emit(AgentEvent{Type: "done"})
			return
		}
		n := 8
		if m := regexp.MustCompile(`\d+`).FindString(lastMsg); m != "" {
			if v, err := strconv.Atoi(m); err == nil && v >= 2 && v <= 40 {
				n = v
			}
		}
		detailRow := 0
		for i, r := range workingTpl.Grid.Rows {
			if r.Band == schema.BandDetail {
				detailRow = i
				break
			}
		}
		emit(AgentEvent{Type: "tool_call", Tool: "update_template", Args: map[string]any{"fixedDetailRowsPerPage": n, "padBlankRows": true, "blankRowTemplateRow": detailRow}})
		workingTpl.Grid.Pagination.FixedDetailRowsPerPage = n
		workingTpl.Grid.Pagination.PadBlankRows = true
		workingTpl.Grid.Pagination.BlankRowTemplateRow = detailRow
		emit(AgentEvent{Type: "tool_result", Tool: "update_template", Result: fmt.Sprintf("已开启每页固定 %d 行不足自动补空行", n)})
		verifyAndEmit(workingTpl, emit, fmt.Sprintf("已为「%s」开启每页固定 **%d 行明细自动补空行**（模板行 #%d），末页不足时自动补齐带边框空行。", workingTpl.Name, n, detailRow+1))
		return
	}

	// Skill 4: Stamp transparent red company seal!
	if strings.Contains(lastMsg, "红章") || strings.Contains(lastMsg, "公章") || strings.Contains(lastMsg, "盖章") {
		_, sealURI := seed.GenerateRedSealPNG(240)
		emit(AgentEvent{Type: "tool_call", Tool: "generate_red_seal", Args: map[string]any{"sizePx": 240, "opacity": 0.88}})
		if workingTpl.Mode == schema.ModeForm && workingTpl.Form != nil {
			x := workingTpl.PageSetup.WidthMm - 52
			y := workingTpl.PageSetup.HeightMm - 50
			if x < 10 {
				x = 10
			}
			if y < 10 {
				y = 10
			}
			workingTpl.Form.Elements = append(workingTpl.Form.Elements, schema.FormElement{
				ID:      "el_ai_seal_" + strconv.FormatInt(time.Now().Unix()%10000, 10),
				Kind:    "image",
				XMm:     x,
				YMm:     y,
				WidthMm: 38,
				HeightMm: 38,
				DataURI: sealURI,
				Opacity: 0.88,
				ZIndex:  28,
			})
			emit(AgentEvent{Type: "tool_result", Tool: "generate_red_seal", Result: fmt.Sprintf("已在右下角 (%.1fmm, %.1fmm) 叠印 38×38mm 透明红章", x, y)})
			verifyAndEmit(workingTpl, emit, "已生成透明红色电子公章并叠印在单据右下角，PDF 与预览均支持半透明叠印效果。")
			return
		}
		emit(AgentEvent{Type: "message", Text: "当前是网格报表模式；红章自由叠印最适合在「毫米级套打 (form)」模板（如增值税发票或合同页）中使用。"})
		emit(AgentEvent{Type: "done"})
		return
	}

	// Skill 5: Add pure-Go Vector Bar Chart to a Grid report
	if strings.Contains(lastMsg, "柱状图") || strings.Contains(lastMsg, "折线图") || strings.Contains(lastMsg, "图表") {
		if workingTpl.Mode != schema.ModeGrid || workingTpl.Grid == nil || len(workingTpl.Datasets) == 0 {
			emit(AgentEvent{Type: "message", Text: "矢量图表单元格需绑定网格报表的数据集，请先打开一个包含数据集的网格报表。"})
			emit(AgentEvent{Type: "done"})
			return
		}
		ds := workingTpl.Datasets[len(workingTpl.Datasets)-1]
		labelF, valF := inferChartFields(ds.SampleData)
		if labelF == "" || valF == "" {
			emit(AgentEvent{Type: "message", Text: "未在当前数据集样例中检测到可用于绘图的「文本标签 + 数值」字段组合。"})
			emit(AgentEvent{Type: "done"})
			return
		}
		chartType := "bar"
		if strings.Contains(lastMsg, "折线") {
			chartType = "line"
		}
		newRow := len(workingTpl.Grid.Rows)
		emit(AgentEvent{Type: "tool_call", Tool: "update_template", Args: map[string]any{"chartType": chartType, "dataset": ds.Name, "labelField": labelF, "valueField": valF}})
		workingTpl.Grid.Rows = append(workingTpl.Grid.Rows, schema.RowDef{HeightMm: 58, Band: schema.BandReportFooter})
		workingTpl.Grid.Cells = append(workingTpl.Grid.Cells, schema.GridCellDef{
			Row: newRow, Col: 0, ColSpan: len(workingTpl.Grid.Columns),
			Kind: schema.CellChart,
			Chart: &schema.ChartSpec{
				Type: chartType, Dataset: ds.Name, LabelField: labelF, ValueField: valF,
				Title: fmt.Sprintf("%s 汇总趋势（纯 Go 矢量图）", valF),
			},
			Style: &schema.Style{BgColor: "#FFFFFF", Border: &schema.BorderSet{All: &schema.BorderSide{Width: 0.2, Color: "#CBD5E1"}}},
		})
		emit(AgentEvent{Type: "tool_result", Tool: "update_template", Result: "已追加纯 Go 矢量图表行"})
		verifyAndEmit(workingTpl, emit, fmt.Sprintf("已在报表底部追加纯 Go 矢量%s（维度 `%s` × 指标 `%s`），无需 Chrome 即可高清导出至 PDF！", map[string]string{"bar": "柱状图", "line": "折线图"}[chartType], labelF, valF))
		return
	}

	// Skill 6: Switch orientation / paper
	if strings.Contains(lastMsg, "横向") || strings.Contains(lastMsg, "纵向") {
		wantLand := strings.Contains(lastMsg, "横向")
		w, h := workingTpl.PageSetup.WidthMm, workingTpl.PageSetup.HeightMm
		if wantLand && w < h {
			workingTpl.PageSetup.WidthMm, workingTpl.PageSetup.HeightMm = h, w
			workingTpl.PageSetup.Orientation = "landscape"
		} else if !wantLand && w > h {
			workingTpl.PageSetup.WidthMm, workingTpl.PageSetup.HeightMm = h, w
			workingTpl.PageSetup.Orientation = "portrait"
		}
		emit(AgentEvent{Type: "tool_call", Tool: "update_template", Args: map[string]any{"orientation": workingTpl.PageSetup.Orientation, "size": fmt.Sprintf("%.0fx%.0fmm", workingTpl.PageSetup.WidthMm, workingTpl.PageSetup.HeightMm)}})
		emit(AgentEvent{Type: "tool_result", Tool: "update_template", Result: "纸张方向已切换"})
		verifyAndEmit(workingTpl, emit, fmt.Sprintf("已切换为 **%s**（%.0f×%.0f mm）并通过排版干跑检验。", workingTpl.PageSetup.Orientation, workingTpl.PageSetup.WidthMm, workingTpl.PageSetup.HeightMm))
		return
	}

	// Default Skill: Full Template Health Audit & Real PDF Benchmark!
	emit(AgentEvent{Type: "tool_call", Tool: "dry_run_render", Args: map[string]any{"format": "pdf"}})
	t0 := time.Now()
	pdfBytes, doc, err := engine.RenderPDF(engine.RenderInput{Template: workingTpl})
	dur := time.Since(t0).Milliseconds()
	if err != nil {
		emit(AgentEvent{Type: "tool_result", Tool: "dry_run_render", Result: map[string]any{"ok": false, "error": err.Error()}})
		emit(AgentEvent{Type: "message", Text: fmt.Sprintf("体检发现问题：`%s`。你可以在左侧配置 DeepSeek/千问/OpenAI API Key 让我自由重构修复，或点击下方快捷技能指令。", err.Error())})
		emit(AgentEvent{Type: "done"})
		return
	}
	res := map[string]any{
		"ok":         true,
		"pages":      len(doc.Pages),
		"pdfSizeKb":  fmt.Sprintf("%.1f KB", float64(len(pdfBytes))/1024.0),
		"durationMs": dur,
		"fontsUsed":  doc.FontsUsed,
	}
	emit(AgentEvent{Type: "tool_result", Tool: "dry_run_render", Result: res})
	emit(AgentEvent{Type: "message", Text: fmt.Sprintf(
		"已完成「%s」全链路体检：\n- Schema 校验：**通过**\n- 矢量 PDF 实测：**%d 页 / %.1f KB / 耗时 %dms**（零 Chrome）\n- 嵌入字体子集：`%s`\n\n你可以直接对我说「加防伪水印：仅供审批」、「开启固定 8 行补空行」、「在底部加一个柱状图」、「在右下角加盖透明红章」或「查询内置 ERP 数据库生成采购报表」；填入 API Key 后还支持任意复杂自然语言与识图改表！",
		workingTpl.Name, len(doc.Pages), float64(len(pdfBytes))/1024.0, dur, strings.Join(doc.FontsUsed, ", "),
	)})
	emit(AgentEvent{Type: "done"})
}

func runLLMToolCallingAgent(
	ctx context.Context,
	deps AgentDeps,
	req AgentRequest,
	workingTpl *schema.Template,
	emit func(AgentEvent),
) {
	baseURL := strings.TrimRight(strings.TrimSpace(req.Provider.BaseURL), "/")
	if baseURL == "" {
		baseURL = "https://api.deepseek.com/v1"
	}
	model := strings.TrimSpace(req.Provider.Model)
	if model == "" {
		model = "deepseek-chat"
	}

	tools := []map[string]any{
		{
			"type": "function",
			"function": map[string]any{
				"name":        "inspect_template",
				"description": "读取当前画布打开的 .ig.json 模板完整结构",
				"parameters":  map[string]any{"type": "object", "properties": map[string]any{}},
			},
		},
		{
			"type": "function",
			"function": map[string]any{
				"name":        "list_datasources",
				"description": "列出所有已配置的数据源及其表结构和字段",
				"parameters":  map[string]any{"type": "object", "properties": map[string]any{}},
			},
		},
		{
			"type": "function",
			"function": map[string]any{
				"name":        "query_datasource",
				"description": "在指定数据源上执行只读 SELECT SQL 获取样例数据（最多 20 行）",
				"parameters": map[string]any{
					"type": "object",
					"properties": map[string]any{
						"datasourceId": map[string]any{"type": "string"},
						"query":        map[string]any{"type": "string"},
					},
					"required": []string{"datasourceId", "query"},
				},
			},
		},
		{
			"type": "function",
			"function": map[string]any{
				"name":        "update_template",
				"description": "提交修改后或全新生成的完整 .ig.json 模板，并自动执行 Schema 校验与 PDF 沙箱干跑验证",
				"parameters": map[string]any{
					"type": "object",
					"properties": map[string]any{
						"templateJson": map[string]any{"type": "string", "description": "完整的 .ig.json 字符串"},
					},
					"required": []string{"templateJson"},
				},
			},
		},
	}

	msgs := []map[string]any{
		{
			"role": "system",
			"content": systemPromptTemplate + "\n\n你现在是自主多步工具调用智能体（InkGrid Report Agent）。请先调用 inspect_template 或 list_datasources 了解上下文，再用 update_template 提交新模板并观察校验干跑结果；若校验报错请立刻自主修复再提交；全部通过后用简洁中文总结你做了什么。",
		},
	}
	for i, m := range req.Messages {
		if i == len(req.Messages)-1 && req.ImageDataURI != "" && m.Role == "user" {
			msgs = append(msgs, map[string]any{
				"role": "user",
				"content": []map[string]any{
					{"type": "text", "text": m.Content},
					{"type": "image_url", "image_url": map[string]any{"url": req.ImageDataURI}},
				},
			})
		} else {
			msgs = append(msgs, map[string]any{"role": m.Role, "content": m.Content})
		}
	}

	var verifiedTpl *schema.Template
	for step := 0; step < 6; step++ {
		respMsg, err := callLLMWithTools(ctx, baseURL, req.Provider.APIKey, model, msgs, tools)
		if err != nil {
			emit(AgentEvent{Type: "error", Text: "模型调用失败: " + err.Error()})
			return
		}
		if len(respMsg.ToolCalls) == 0 {
			if verifiedTpl != nil {
				emit(AgentEvent{Type: "template", Template: verifiedTpl})
			}
			emit(AgentEvent{Type: "message", Text: respMsg.Content})
			emit(AgentEvent{Type: "done"})
			return
		}
		if strings.TrimSpace(respMsg.Content) != "" {
			emit(AgentEvent{Type: "thought", Text: respMsg.Content})
		}
		msgs = append(msgs, respMsg.RawAssistantMsg)

		for _, tc := range respMsg.ToolCalls {
			var argsMap map[string]any
			_ = json.Unmarshal([]byte(tc.Arguments), &argsMap)
			emit(AgentEvent{Type: "tool_call", Tool: tc.Name, Args: argsMap})

			var toolOut any
			switch tc.Name {
			case "inspect_template":
				if workingTpl == nil {
					toolOut = map[string]any{"error": "当前无打开模板"}
				} else {
					b, _ := json.Marshal(workingTpl)
					toolOut = string(b)
				}
			case "list_datasources":
				list, _ := deps.Store.ListDatasources(false)
				summaries := make([]map[string]any, 0, len(list))
				for _, d := range list {
					info, _ := deps.Datasources.Introspect(ctx, datasource.Config{ID: d.ID, Name: d.Name, Type: d.Type, Settings: d.Settings})
					summaries = append(summaries, map[string]any{"id": d.ID, "name": d.Name, "type": d.Type, "schema": info})
				}
				toolOut = summaries
			case "query_datasource":
				dsID, _ := argsMap["datasourceId"].(string)
				q, _ := argsMap["query"].(string)
				rec, err := deps.Store.GetDatasource(dsID, false)
				if err != nil {
					toolOut = map[string]any{"error": "数据源不存在"}
				} else {
					rows, err := deps.Datasources.Query(ctx, datasource.Config{ID: rec.ID, Name: rec.Name, Type: rec.Type, Settings: rec.Settings}, q, "", nil, 20)
					if err != nil {
						toolOut = map[string]any{"error": err.Error()}
					} else {
						toolOut = map[string]any{"rowCount": len(rows), "rows": rows}
					}
				}
			case "update_template":
				rawStr, _ := argsMap["templateJson"].(string)
				parsed, err := schema.Parse([]byte(extractJSON(rawStr)))
				if err == nil {
					err = schema.Validate(parsed)
				}
				if err == nil {
					pdfBytes, doc, rerr := engine.RenderPDF(engine.RenderInput{Template: parsed})
					if rerr != nil {
						err = rerr
					} else {
						workingTpl = parsed
						verifiedTpl = parsed
						toolOut = map[string]any{"ok": true, "pages": len(doc.Pages), "pdfSizeKb": fmt.Sprintf("%.1f KB", float64(len(pdfBytes))/1024.0)}
					}
				}
				if err != nil {
					toolOut = map[string]any{"ok": false, "error": err.Error()}
				}
			default:
				toolOut = map[string]any{"error": "unknown tool"}
			}

			emit(AgentEvent{Type: "tool_result", Tool: tc.Name, Result: toolOut})
			outStr, _ := json.Marshal(toolOut)
			msgs = append(msgs, map[string]any{
				"role":         "tool",
				"tool_call_id": tc.ID,
				"content":      string(outStr),
			})
		}
	}

	if verifiedTpl != nil {
		emit(AgentEvent{Type: "template", Template: verifiedTpl})
	}
	emit(AgentEvent{Type: "message", Text: "智能体已完成最大轮次执行，请查看验证结果。"})
	emit(AgentEvent{Type: "done"})
}

type llmToolCall struct {
	ID        string
	Name      string
	Arguments string
}

type llmToolResp struct {
	Content         string
	ToolCalls       []llmToolCall
	RawAssistantMsg map[string]any
}

func callLLMWithTools(ctx context.Context, baseURL, apiKey, model string, messages []map[string]any, tools []map[string]any) (*llmToolResp, error) {
	payload := map[string]any{
		"model":       model,
		"messages":    messages,
		"tools":       tools,
		"tool_choice": "auto",
		"temperature": 0.2,
	}
	body, _ := json.Marshal(payload)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, baseURL+"/chat/completions", bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+apiKey)

	client := &http.Client{Timeout: 90 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if resp.StatusCode >= 400 {
		return nil, fmt.Errorf("HTTP %d: %s", resp.StatusCode, string(raw))
	}

	var parsed struct {
		Choices []struct {
			Message struct {
				Role      string `json:"role"`
				Content   string `json:"content"`
				ToolCalls []struct {
					ID       string `json:"id"`
					Type     string `json:"type"`
					Function struct {
						Name      string `json:"name"`
						Arguments string `json:"arguments"`
					} `json:"function"`
				} `json:"tool_calls"`
			} `json:"message"`
		} `json:"choices"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil || len(parsed.Choices) == 0 {
		return nil, fmt.Errorf("模型响应解析失败")
	}
	m := parsed.Choices[0].Message
	out := &llmToolResp{Content: m.Content}
	rawMsg := map[string]any{"role": "assistant", "content": m.Content}
	if len(m.ToolCalls) > 0 {
		rawCalls := make([]map[string]any, 0, len(m.ToolCalls))
		for _, tc := range m.ToolCalls {
			out.ToolCalls = append(out.ToolCalls, llmToolCall{ID: tc.ID, Name: tc.Function.Name, Arguments: tc.Function.Arguments})
			rawCalls = append(rawCalls, map[string]any{
				"id": tc.ID, "type": "function",
				"function": map[string]any{"name": tc.Function.Name, "arguments": tc.Function.Arguments},
			})
		}
		rawMsg["tool_calls"] = rawCalls
	}
	out.RawAssistantMsg = rawMsg
	return out, nil
}

func verifyAndEmit(tpl *schema.Template, emit func(AgentEvent), summary string) {
	emit(AgentEvent{Type: "tool_call", Tool: "dry_run_render", Args: map[string]any{"format": "pdf"}})
	t0 := time.Now()
	pdfBytes, doc, err := engine.RenderPDF(engine.RenderInput{Template: tpl})
	dur := time.Since(t0).Milliseconds()
	if err != nil {
		emit(AgentEvent{Type: "tool_result", Tool: "dry_run_render", Result: map[string]any{"ok": false, "error": err.Error()}})
		emit(AgentEvent{Type: "error", Text: "沙箱干跑校验失败: " + err.Error()})
		return
	}
	emit(AgentEvent{Type: "tool_result", Tool: "dry_run_render", Result: map[string]any{
		"ok": true, "pages": len(doc.Pages), "pdfSizeKb": fmt.Sprintf("%.1f KB", float64(len(pdfBytes))/1024.0), "durationMs": dur,
	}})
	emit(AgentEvent{Type: "template", Template: tpl})
	emit(AgentEvent{Type: "message", Text: summary})
	emit(AgentEvent{Type: "done"})
}

func summarizeTemplate(t *schema.Template) map[string]any {
	m := map[string]any{
		"name":  t.Name,
		"mode":  t.Mode,
		"paper": fmt.Sprintf("%s (%.0fx%.0fmm)", t.PageSetup.Paper, t.PageSetup.WidthMm, t.PageSetup.HeightMm),
	}
	if t.Grid != nil {
		m["gridSize"] = fmt.Sprintf("%d rows x %d cols, %d cells", len(t.Grid.Rows), len(t.Grid.Columns), len(t.Grid.Cells))
	}
	if t.Form != nil {
		m["elements"] = len(t.Form.Elements)
	}
	return m
}

func inferChartFields(sample []map[string]any) (string, string) {
	if len(sample) == 0 {
		return "", ""
	}
	var labelF, valF string
	for k, v := range sample[0] {
		switch x := v.(type) {
		case string:
			if _, err := strconv.ParseFloat(strings.ReplaceAll(x, ",", ""), 64); err == nil {
				if valF == "" {
					valF = k
				}
			} else if labelF == "" {
				labelF = k
			}
		case float64, int, int64, json.Number:
			if valF == "" {
				valF = k
			}
		}
	}
	return labelF, valF
}

func buildPurchaseSQLReport(dsID, sqlQuery string, rows []map[string]any) *schema.Template {
	bTrue := true
	thin := &schema.BorderSide{Width: 0.2, Color: "#475569", Style: "solid"}
	med := &schema.BorderSide{Width: 0.35, Color: "#0F172A", Style: "solid"}
	tpl := &schema.Template{
		SchemaVersion: schema.CurrentSchemaVersion,
		Mode:          schema.ModeGrid,
		Name:          "AI 智能体生成 · ERP 采购订单汇总报表",
		Description:   "由 InkGrid Agent 自动探查内置 SQLite 业务库并生成的实时 SQL 报表（含矢量柱状图与状态高亮）",
		PageSetup:     schema.PageSetup{Paper: schema.PaperA4, Orientation: "landscape", Margins: schema.Margins{Top: 12, Right: 12, Bottom: 12, Left: 12}},
		Datasets: []schema.DatasetDef{
			{Name: "orders", Type: "sql", DatasourceID: dsID, Query: sqlQuery, SampleData: rows},
		},
		Styles: map[string]schema.Style{
			"title": {FontSize: 16, Bold: &bTrue, Align: "center", Valign: "middle", Color: "#0F172A"},
			"th":    {FontSize: 9.5, Bold: &bTrue, Align: "center", Valign: "middle", BgColor: "#EFF6FF", Color: "#1E3A8A", Border: &schema.BorderSet{All: med}},
			"td":    {FontSize: 9, Align: "left", Valign: "middle", Border: &schema.BorderSet{All: thin}},
			"tdC":   {Extends: "td", Align: "center"},
			"money": {Extends: "td", Align: "right", Format: "¥#,##0.00"},
			"sum":   {FontSize: 9.5, Bold: &bTrue, Align: "right", Valign: "middle", Format: "¥#,##0.00", BgColor: "#F1F5F9", Border: &schema.BorderSet{All: med}},
			"sumL":  {Extends: "sum", Align: "left", Format: ""},
			"chart": {BgColor: "#FFFFFF", Border: &schema.BorderSet{All: thin}},
		},
		Grid: &schema.GridDef{
			Columns: []schema.ColumnDef{{WidthMm: 16}, {WidthMm: 42}, {WidthMm: 78}, {WidthMm: 34}, {WidthMm: 42}, {WidthMm: 32}},
			Rows: []schema.RowDef{
				{HeightMm: 12, Band: schema.BandReportHeader},
				{HeightMm: 9, Band: schema.BandPageHeader},
				{HeightMm: 9, Band: schema.BandDetail},
				{HeightMm: 10, Band: schema.BandReportFooter},
				{HeightMm: 60, Band: schema.BandReportFooter},
			},
			Cells: []schema.GridCellDef{
				{Row: 0, Col: 0, ColSpan: 6, Kind: schema.CellText, Value: "ERP 采购订单实时执行汇总表（AI 智能体 SQL 直连生成）", StyleRef: "title"},
				{Row: 1, Col: 0, Kind: schema.CellText, Value: "序号", StyleRef: "th"},
				{Row: 1, Col: 1, Kind: schema.CellText, Value: "采购单号", StyleRef: "th"},
				{Row: 1, Col: 2, Kind: schema.CellText, Value: "供应商名称", StyleRef: "th"},
				{Row: 1, Col: 3, Kind: schema.CellText, Value: "下单日期", StyleRef: "th"},
				{Row: 1, Col: 4, Kind: schema.CellText, Value: "订单金额(元)", StyleRef: "th"},
				{Row: 1, Col: 5, Kind: schema.CellText, Value: "状态", StyleRef: "th"},
				{Row: 2, Col: 0, Kind: schema.CellFormula, Formula: "=ROW_NUM()", LeftParent: "B3", StyleRef: "tdC"},
				{Row: 2, Col: 1, Kind: schema.CellField, Binding: &schema.FieldBinding{Dataset: "orders", Field: "order_no", Mode: "list"}, Expand: schema.ExpandDown, StyleRef: "tdC"},
				{Row: 2, Col: 2, Kind: schema.CellField, Binding: &schema.FieldBinding{Dataset: "orders", Field: "supplier", Mode: "list"}, LeftParent: "B3", StyleRef: "td"},
				{Row: 2, Col: 3, Kind: schema.CellField, Binding: &schema.FieldBinding{Dataset: "orders", Field: "order_date", Mode: "list"}, LeftParent: "B3", StyleRef: "tdC"},
				{Row: 2, Col: 4, Kind: schema.CellField, Binding: &schema.FieldBinding{Dataset: "orders", Field: "total_amount", Mode: "list"}, LeftParent: "B3", StyleRef: "money"},
				{
					Row: 2, Col: 5, Kind: schema.CellField, Binding: &schema.FieldBinding{Dataset: "orders", Field: "status", Mode: "list"}, LeftParent: "B3", StyleRef: "tdC",
					ConditionalStyles: []schema.ConditionalStyle{
						{When: `value == "已入库"`, Style: schema.Style{Color: "#15803D", Bold: &bTrue}},
						{When: `value == "待发货"`, Style: schema.Style{Color: "#D97706", Bold: &bTrue}},
					},
				},
				{Row: 3, Col: 0, ColSpan: 4, Kind: schema.CellFormula, Formula: "=\"采购总额（大写）：\" + RMB(SUM(E3))", StyleRef: "sumL"},
				{Row: 3, Col: 4, Kind: schema.CellFormula, Formula: "=SUM(E3)", StyleRef: "sum"},
				{Row: 3, Col: 5, Kind: schema.CellFormula, Formula: "=COUNT(B3) + \" 笔\"", StyleRef: "tdC"},
				{
					Row: 4, Col: 0, ColSpan: 6, Kind: schema.CellChart, StyleRef: "chart",
					Chart: &schema.ChartSpec{Type: "bar", Dataset: "orders", LabelField: "supplier", ValueField: "total_amount", Title: "各供应商采购金额对比（矢量柱状图）"},
				},
			},
		},
	}
	tpl.Normalize()
	return tpl
}
