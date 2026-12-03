package ai

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/inkgrid/inkgrid/internal/expr"
	"github.com/inkgrid/inkgrid/pkg/engine"
	"github.com/inkgrid/inkgrid/pkg/schema"
)

type ProviderConfig struct {
	BaseURL string `json:"baseUrl"`
	APIKey  string `json:"apiKey"`
	Model   string `json:"model"`
}

type GenerateRequest struct {
	Provider        ProviderConfig   `json:"provider"`
	Prompt          string           `json:"prompt"`
	Mode            schema.Mode      `json:"mode"` // grid | form
	Paper           string           `json:"paper,omitempty"`
	ImageDataURI    string           `json:"imageDataUri,omitempty"`
	CurrentTemplate *schema.Template `json:"currentTemplate,omitempty"`
	DatasetSchema   map[string][]string `json:"datasetSchema,omitempty"`
}

type ProgressEvent struct {
	Stage   string `json:"stage"`
	Attempt int    `json:"attempt,omitempty"`
	Message string `json:"message"`
}

type GenerateResult struct {
	Template *schema.Template `json:"template"`
	Summary  string           `json:"summary"`
	Attempts int              `json:"attempts"`
	Warnings []string         `json:"warnings,omitempty"`
}

type FormulaRequest struct {
	Provider    ProviderConfig `json:"provider"`
	Prompt      string         `json:"prompt"`
	CellContext string         `json:"cellContext,omitempty"`
}

type FormulaResult struct {
	Formula     string `json:"formula"`
	Explanation string `json:"explanation"`
}

const systemPromptTemplate = `你是「墨格 InkGrid」中国式复杂报表与毫米级单据套打架构师。
请严格根据用户需求（或上传的单据图片）输出一份合法的 .ig.json 模板 JSON（只输出纯 JSON，不要 Markdown 代码块外的多余解释）。

核心规范（必须严格遵守）：
1. schemaVersion 固定为 "1.0"；mode 为 "grid"（中式表格报表）或 "form"（毫米级套打/面单/小票）。
2. pageSetup 使用物理毫米单位（paper 可选 A4/A5/DOT_241_2/DOT_241_3/THERMAL_80/LABEL_100_150/INVOICE_VAT/CUSTOM），margins 含 top/right/bottom/left。
3. datasets 必须包含完整的 sampleData（3-6 条逼真中文企业样例数据），确保生成后立即可预览真实效果！
4. Grid 模式规范：
   - columns 数组指定每列 widthMm，rows 指定 heightMm 和 band（reportHeader/pageHeader/detail/pageFooter/reportFooter）。
   - cells 数组不可越界、不可重叠；kind 可选 text/field/formula/diagonal/barcode/qrcode。
   - 动态扩展：明细或分组单元格设 expand: "down" 或 "right"；左父格 leftParent（"auto"/"none"/A1坐标如"A3"）、上父格 topParent 绝不可成环！
   - 金额汇总与大写：支持 =SUM(E3)、=C3*D3、=ROW_NUM()、="合计：" + RMB(SUM(E3))、=PAGE_SUM(E3)、第 ${PAGE_NUM()} 页 / 共 ${TOTAL_PAGES()} 页。
   - 固定行补空行可在 grid.pagination 设 fixedDetailRowsPerPage 和 padBlankRows: true。
   - 斜线表头设 kind: "diagonal", diagonal: {"titles": ["行标题","列标题"]}。
5. Form 套打模式规范：
   - form.elements 为物理毫米坐标数组（xMm, yMm, widthMm, heightMm），id 必须唯一。
   - kind 可选 text/line/rect/barcode/qrcode/image/table；插值使用 ${order.customer} 或 ${RMB(order.total)}。
   - table 元素支持 dataset、showHeader、rowHeightMm、maxRowsPerPage、overflowBehavior("paginate"|"grow") 与 columns。
6. 样式 styles 应美观专业（表头浅灰底 #F1F5F9 + 深色细边框 0.25mm，金额右对齐格式 "#,##0.00"）。`

// Generate executes the R7 AI Generate -> Validate -> DryRun -> Self-Repair closed loop (max 3 rounds).
func Generate(ctx context.Context, req GenerateRequest, onProgress func(ProgressEvent)) (*GenerateResult, error) {
	emit := func(stage string, attempt int, msg string) {
		if onProgress != nil {
			onProgress(ProgressEvent{Stage: stage, Attempt: attempt, Message: msg})
		}
	}
	if strings.TrimSpace(req.Provider.APIKey) == "" {
		return nil, fmt.Errorf("inkgrid.ai.provider_error: 请先在 AI 设置中填写 API Key（支持 DeepSeek / 通义千问 / OpenAI / Ollama）")
	}
	baseURL := strings.TrimRight(strings.TrimSpace(req.Provider.BaseURL), "/")
	if baseURL == "" {
		baseURL = "https://api.deepseek.com/v1"
	}
	model := strings.TrimSpace(req.Provider.Model)
	if model == "" {
		model = "deepseek-chat"
	}

	userText := buildUserPrompt(req)
	messages := []map[string]any{
		{"role": "system", "content": systemPromptTemplate},
	}
	if req.ImageDataURI != "" {
		messages = append(messages, map[string]any{
			"role": "user",
			"content": []map[string]any{
				{"type": "text", "text": userText},
				{"type": "image_url", "image_url": map[string]any{"url": req.ImageDataURI}},
			},
		})
	} else {
		messages = append(messages, map[string]any{
			"role":    "user",
			"content": userText,
		})
	}

	var lastErr error
	const maxAttempts = 3
	for attempt := 1; attempt <= maxAttempts; attempt++ {
		if attempt == 1 {
			emit("generating", attempt, fmt.Sprintf("正在调用 %s 设计模板结构与样例数据...", model))
		} else {
			emit("repairing", attempt, fmt.Sprintf("第 %d 轮自动修复：%v", attempt-1, lastErr))
		}

		rawContent, err := callOpenAICompat(ctx, baseURL, req.Provider.APIKey, model, messages)
		if err != nil {
			return nil, fmt.Errorf("inkgrid.ai.provider_error: %w", err)
		}

		emit("validating", attempt, "正在执行 Schema 结构校验与引擎沙箱干跑...")
		jsonPayload := extractJSON(rawContent)
		tpl, err := schema.Parse([]byte(jsonPayload))
		if err == nil {
			// If user uploaded a scan image in Form mode, attach it automatically as translucent calibration background!
			if req.ImageDataURI != "" && tpl.Mode == schema.ModeForm && tpl.Form != nil {
				if tpl.Form.Background == nil {
					tpl.Form.Background = &schema.FormBackground{
						DataURI:         req.ImageDataURI,
						Opacity:         0.45,
						PrintBackground: false,
						WidthMm:         tpl.PageSetup.WidthMm,
						HeightMm:        tpl.PageSetup.HeightMm,
					}
				}
			}
			err = schema.Validate(tpl)
		}
		if err == nil {
			// R7: Actually dry-run the full rendering engine to catch cyclic parents, bad formulas, etc.!
			_, err = engine.RenderLayout(engine.RenderInput{Template: tpl})
		}

		if err == nil {
			emit("done", attempt, "校验与沙箱干跑全部通过！")
			return &GenerateResult{
				Template: tpl,
				Summary:  fmt.Sprintf("已生成 %s 模式模板「%s」（经 %d 轮校验干跑通过）", tpl.Mode, tpl.Name, attempt),
				Attempts: attempt,
			}, nil
		}

		lastErr = err
		messages = append(messages,
			map[string]any{"role": "assistant", "content": rawContent},
			map[string]any{
				"role":    "user",
				"content": fmt.Sprintf("你生成的 .ig.json 未通过 InkGrid 引擎校验，错误如下：\n%s\n请修复所有问题并重新输出完整合法的纯 JSON。", err.Error()),
			},
		)
	}

	return nil, fmt.Errorf("inkgrid.ai.repair_exhausted: 经过 %d 轮自动修复仍未通过校验：%v", maxAttempts, lastErr)
}

// GenerateFormula translates natural language into a verified InkGrid formula expression.
func GenerateFormula(ctx context.Context, req FormulaRequest) (*FormulaResult, error) {
	if strings.TrimSpace(req.Provider.APIKey) == "" {
		return nil, fmt.Errorf("inkgrid.ai.provider_error: 请先配置 AI API Key")
	}
	baseURL := strings.TrimRight(strings.TrimSpace(req.Provider.BaseURL), "/")
	if baseURL == "" {
		baseURL = "https://api.deepseek.com/v1"
	}
	model := strings.TrimSpace(req.Provider.Model)
	if model == "" {
		model = "deepseek-chat"
	}

	sys := `你是墨格 InkGrid 报表公式专家。可用函数：SUM, AVG, COUNT, MIN, MAX, RMB(金额大写), ROUND, ABS, SAFE_DIV, PCT, IF, COALESCE, SWITCH, CONCAT, FORMAT_NUM, FORMAT_DATE, MASK_PHONE, MASK_ID, ROW_NUM, PAGE_NUM, TOTAL_PAGES, PAGE_SUM, CARRY_FORWARD, BROUGHT_FORWARD, RATIO。
请输出纯 JSON：{"formula":"=...","explanation":"一句中文解释"}。`
	user := fmt.Sprintf("上下文：%s\n需求：%s", req.CellContext, req.Prompt)
	raw, err := callOpenAICompat(ctx, baseURL, req.Provider.APIKey, model, []map[string]any{
		{"role": "system", "content": sys},
		{"role": "user", "content": user},
	})
	if err != nil {
		return nil, fmt.Errorf("inkgrid.ai.provider_error: %w", err)
	}
	var res FormulaResult
	if err := json.Unmarshal([]byte(extractJSON(raw)), &res); err != nil {
		return nil, fmt.Errorf("inkgrid.ai.invalid_generation: 无法解析模型公式返回: %w", err)
	}
	if _, err := expr.Parse(res.Formula); err != nil {
		return nil, fmt.Errorf("inkgrid.ai.invalid_generation: 生成的公式语法无效 (%s): %w", res.Formula, err)
	}
	return &res, nil
}

func buildUserPrompt(req GenerateRequest) string {
	var sb strings.Builder
	mode := req.Mode
	if mode == "" {
		mode = schema.ModeGrid
	}
	fmt.Fprintf(&sb, "目标模式：%s\n", mode)
	if req.Paper != "" {
		fmt.Fprintf(&sb, "目标纸张：%s\n", req.Paper)
	}
	if len(req.DatasetSchema) > 0 {
		b, _ := json.Marshal(req.DatasetSchema)
		fmt.Fprintf(&sb, "可用数据集字段：%s\n", string(b))
	}
	if req.CurrentTemplate != nil {
		b, _ := json.Marshal(req.CurrentTemplate)
		fmt.Fprintf(&sb, "当前画布已有模板（请在此基础上按要求修改并返回完整 JSON）：\n%s\n", string(b))
	}
	fmt.Fprintf(&sb, "用户需求：%s\n", req.Prompt)
	if req.ImageDataURI != "" {
		sb.WriteString("请仔细识别上传图片中的版式结构、表头层级、静态文字与动态数据槽位，精准还原为可编辑的 .ig.json 模板。\n")
	}
	return sb.String()
}

func callOpenAICompat(ctx context.Context, baseURL, apiKey, model string, messages []map[string]any) (string, error) {
	payload := map[string]any{
		"model":       model,
		"messages":    messages,
		"temperature": 0.2,
	}
	body, _ := json.Marshal(payload)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, baseURL+"/chat/completions", bytes.NewReader(body))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+apiKey)

	client := &http.Client{Timeout: 90 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()

	respBytes, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return "", err
	}
	if resp.StatusCode >= 400 {
		return "", fmt.Errorf("HTTP %d: %s", resp.StatusCode, string(respBytes))
	}
	var parsed struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
	}
	if err := json.Unmarshal(respBytes, &parsed); err != nil {
		return "", err
	}
	if len(parsed.Choices) == 0 {
		return "", fmt.Errorf("模型未返回任何内容")
	}
	return parsed.Choices[0].Message.Content, nil
}

func extractJSON(s string) string {
	s = strings.TrimSpace(s)
	if idx := strings.Index(s, "```json"); idx >= 0 {
		s = s[idx+7:]
		if end := strings.Index(s, "```"); end >= 0 {
			s = s[:end]
		}
	} else if idx := strings.Index(s, "```"); idx >= 0 {
		s = s[idx+3:]
		if end := strings.Index(s, "```"); end >= 0 {
			s = s[:end]
		}
	}
	start := strings.IndexByte(s, '{')
	end := strings.LastIndexByte(s, '}')
	if start >= 0 && end > start {
		return strings.TrimSpace(s[start : end+1])
	}
	return strings.TrimSpace(s)
}
