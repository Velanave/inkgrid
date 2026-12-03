package datasource

import (
	"context"
	"database/sql"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strings"
	"syscall"
	"time"

	_ "github.com/go-sql-driver/mysql"
	_ "github.com/jackc/pgx/v5/stdlib"
	_ "modernc.org/sqlite"

	"github.com/inkgrid/inkgrid/pkg/plugin"
)

const (
	DefaultQueryTimeout = 15 * time.Second
	DefaultMaxRows      = 100000
)

type Config struct {
	ID       string         `json:"id"`
	Name     string         `json:"name"`
	Type     string         `json:"type"` // sqlite | mysql | postgres | http | csv
	Settings map[string]any `json:"settings"`
}

type Manager struct {
	customDrivers map[string]plugin.DataSourceDriver
	allowCIDRs    []*net.IPNet
}

func NewManager() *Manager {
	m := &Manager{customDrivers: make(map[string]plugin.DataSourceDriver)}
	if raw := os.Getenv("INKGRID_HTTP_ALLOW_CIDRS"); raw != "" {
		for _, part := range strings.Split(raw, ",") {
			if _, ipnet, err := net.ParseCIDR(strings.TrimSpace(part)); err == nil {
				m.allowCIDRs = append(m.allowCIDRs, ipnet)
			}
		}
	}
	return m
}

func (m *Manager) RegisterDriver(d plugin.DataSourceDriver) {
	m.customDrivers[strings.ToLower(d.Type())] = d
}

// ValidateReadOnlySQL enforces D04 §2 strict read-only SELECT/WITH sandbox.
func ValidateReadOnlySQL(query string) error {
	cleaned := stripSQLCommentsAndStrings(query)
	trimmed := strings.TrimSpace(cleaned)
	if trimmed == "" {
		return fmt.Errorf("inkgrid.datasource.readonly_violation: SQL 查询不能为空")
	}
	upper := strings.ToUpper(trimmed)
	if !strings.HasPrefix(upper, "SELECT") && !strings.HasPrefix(upper, "WITH") {
		return fmt.Errorf("inkgrid.datasource.readonly_violation: 只允许执行 SELECT 或 WITH 只读查询")
	}
	// Block stacked statements (semicolon followed by non-whitespace)
	if semi := strings.IndexByte(trimmed, ';'); semi >= 0 {
		rest := strings.TrimSpace(trimmed[semi+1:])
		if rest != "" {
			return fmt.Errorf("inkgrid.datasource.readonly_violation: 禁止执行多条 SQL 语句")
		}
	}
	forbidden := []string{
		"INSERT", "UPDATE", "DELETE", "DROP", "ALTER", "TRUNCATE",
		"GRANT", "REVOKE", "CREATE", "REPLACE", "EXEC", "EXECUTE",
		"CALL", "OUTFILE", "DUMPFILE", "ATTACH", "DETACH", "PRAGMA",
	}
	tokens := regexp.MustCompile(`[A-Z_]+`).FindAllString(upper, -1)
	for _, tok := range tokens {
		for _, bad := range forbidden {
			if tok == bad {
				return fmt.Errorf("inkgrid.datasource.readonly_violation: 检测到禁止的关键字 %s", bad)
			}
		}
	}
	return nil
}

// stripSQLCommentsAndStrings blanks string literals and comments so keyword scanning has zero false positives.
func stripSQLCommentsAndStrings(q string) string {
	var sb strings.Builder
	i := 0
	for i < len(q) {
		if q[i] == '-' && i+1 < len(q) && q[i+1] == '-' {
			for i < len(q) && q[i] != '\n' {
				i++
			}
			sb.WriteByte(' ')
			continue
		}
		if q[i] == '/' && i+1 < len(q) && q[i+1] == '*' {
			i += 2
			for i+1 < len(q) && !(q[i] == '*' && q[i+1] == '/') {
				i++
			}
			i += 2
			sb.WriteByte(' ')
			continue
		}
		if q[i] == '\'' {
			i++
			for i < len(q) {
				if q[i] == '\'' {
					if i+1 < len(q) && q[i+1] == '\'' {
						i += 2
						continue
					}
					i++
					break
				}
				i++
			}
			sb.WriteString("''")
			continue
		}
		sb.WriteByte(q[i])
		i++
	}
	return sb.String()
}

var namedParamRe = regexp.MustCompile(`:([a-zA-Z_][a-zA-Z0-9_]*)`)

// BindNamedParams rewrites :paramName into driver placeholders (? or $1) safely skipping string literals.
func BindNamedParams(query string, driver string, params map[string]any) (string, []any) {
	var args []any
	var sb strings.Builder
	argIdx := 0
	i := 0
	for i < len(query) {
		if query[i] == '\'' {
			sb.WriteByte(query[i])
			i++
			for i < len(query) {
				sb.WriteByte(query[i])
				if query[i] == '\'' {
					i++
					break
				}
				i++
			}
			continue
		}
		// Avoid PostgreSQL ::cast syntax
		if query[i] == ':' && i+1 < len(query) && query[i+1] == ':' {
			sb.WriteString("::")
			i += 2
			continue
		}
		if query[i] == ':' {
			loc := namedParamRe.FindStringSubmatchIndex(query[i:])
			if len(loc) >= 4 && loc[0] == 0 {
				name := query[i+loc[2] : i+loc[3]]
				argIdx++
				if driver == "postgres" || driver == "pgx" {
					fmt.Fprintf(&sb, "$%d", argIdx)
				} else {
					sb.WriteByte('?')
				}
				args = append(args, params[name])
				i += loc[1]
				continue
			}
		}
		sb.WriteByte(query[i])
		i++
	}
	return sb.String(), args
}

func (m *Manager) Test(ctx context.Context, cfg Config) error {
	if drv, ok := m.customDrivers[strings.ToLower(cfg.Type)]; ok {
		return drv.Test(ctx, cfg.Settings)
	}
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()

	switch strings.ToLower(cfg.Type) {
	case "sqlite", "mysql", "postgres":
		db, err := openSQL(cfg)
		if err != nil {
			return err
		}
		defer db.Close()
		return db.PingContext(ctx)
	case "http":
		rawURL, _ := cfg.Settings["url"].(string)
		if rawURL == "" {
			return fmt.Errorf("inkgrid.datasource.connection_failed: 缺少 url 配置")
		}
		_, err := m.queryHTTP(ctx, cfg, "", nil)
		return err
	case "csv":
		return nil
	default:
		return fmt.Errorf("inkgrid.datasource.unsupported_type: 不支持的数据源类型 %s", cfg.Type)
	}
}

func (m *Manager) Introspect(ctx context.Context, cfg Config) (*plugin.SchemaInfo, error) {
	if drv, ok := m.customDrivers[strings.ToLower(cfg.Type)]; ok {
		return drv.Introspect(ctx, cfg.Settings)
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()

	switch strings.ToLower(cfg.Type) {
	case "sqlite":
		db, err := openSQL(cfg)
		if err != nil {
			return nil, err
		}
		defer db.Close()
		rows, err := db.QueryContext(ctx, "SELECT name FROM sqlite_master WHERE type IN ('table','view') AND name NOT LIKE 'sqlite_%' ORDER BY name")
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		info := &plugin.SchemaInfo{}
		for rows.Next() {
			var tbl string
			if err := rows.Scan(&tbl); err != nil {
				continue
			}
			ti := plugin.TableInfo{Name: tbl}
			crows, err := db.QueryContext(ctx, fmt.Sprintf("PRAGMA table_info(%q)", tbl))
			if err == nil {
				for crows.Next() {
					var cid int
					var name, ctype string
					var notnull, pk int
					var dflt any
					if crows.Scan(&cid, &name, &ctype, &notnull, &dflt, &pk) == nil {
						ti.Columns = append(ti.Columns, plugin.ColumnInfo{Name: name, Type: ctype})
					}
				}
				crows.Close()
			}
			info.Tables = append(info.Tables, ti)
		}
		return info, nil
	case "mysql", "postgres":
		db, err := openSQL(cfg)
		if err != nil {
			return nil, err
		}
		defer db.Close()
		q := "SELECT table_name, column_name, data_type FROM information_schema.columns WHERE table_schema = 'public' ORDER BY table_name, ordinal_position"
		if strings.ToLower(cfg.Type) == "mysql" {
			q = "SELECT table_name, column_name, data_type FROM information_schema.columns WHERE table_schema = DATABASE() ORDER BY table_name, ordinal_position"
		}
		rows, err := db.QueryContext(ctx, q)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		byTable := map[string]*plugin.TableInfo{}
		var order []string
		for rows.Next() {
			var tbl, col, typ string
			if rows.Scan(&tbl, &col, &typ) == nil {
				ti, ok := byTable[tbl]
				if !ok {
					ti = &plugin.TableInfo{Name: tbl}
					byTable[tbl] = ti
					order = append(order, tbl)
				}
				ti.Columns = append(ti.Columns, plugin.ColumnInfo{Name: col, Type: typ})
			}
		}
		info := &plugin.SchemaInfo{}
		for _, k := range order {
			info.Tables = append(info.Tables, *byTable[k])
		}
		return info, nil
	default:
		return &plugin.SchemaInfo{}, nil
	}
}

func (m *Manager) Query(ctx context.Context, cfg Config, query string, jsonPath string, params map[string]any, limit int) ([]map[string]any, error) {
	if drv, ok := m.customDrivers[strings.ToLower(cfg.Type)]; ok {
		return drv.Query(ctx, cfg.Settings, query, params)
	}
	if limit <= 0 || limit > DefaultMaxRows {
		limit = DefaultMaxRows
	}
	ctx, cancel := context.WithTimeout(ctx, DefaultQueryTimeout)
	defer cancel()

	switch strings.ToLower(cfg.Type) {
	case "sqlite", "mysql", "postgres":
		if err := ValidateReadOnlySQL(query); err != nil {
			return nil, err
		}
		db, err := openSQL(cfg)
		if err != nil {
			return nil, err
		}
		defer db.Close()

		rewritten, args := BindNamedParams(query, strings.ToLower(cfg.Type), params)
		rows, err := db.QueryContext(ctx, rewritten, args...)
		if err != nil {
			return nil, fmt.Errorf("inkgrid.datasource.query_failed: %w", err)
		}
		defer rows.Close()

		cols, err := rows.Columns()
		if err != nil {
			return nil, err
		}
		var result []map[string]any
		for rows.Next() {
			if len(result) >= limit {
				break
			}
			vals := make([]any, len(cols))
			ptrs := make([]any, len(cols))
			for i := range vals {
				ptrs[i] = &vals[i]
			}
			if err := rows.Scan(ptrs...); err != nil {
				return nil, err
			}
			rowMap := make(map[string]any, len(cols))
			for i, col := range cols {
				if b, ok := vals[i].([]byte); ok {
					rowMap[col] = string(b)
				} else {
					rowMap[col] = vals[i]
				}
			}
			result = append(result, rowMap)
		}
		return result, rows.Err()

	case "http":
		return m.queryHTTP(ctx, cfg, jsonPath, params)

	case "csv":
		raw, _ := cfg.Settings["csvData"].(string)
		return ParseCSV(strings.NewReader(raw))

	default:
		return nil, fmt.Errorf("inkgrid.datasource.unsupported_type: 不支持的数据源类型 %s", cfg.Type)
	}
}

func openSQL(cfg Config) (*sql.DB, error) {
	dsn, _ := cfg.Settings["dsn"].(string)
	switch strings.ToLower(cfg.Type) {
	case "sqlite":
		if dsn == "" {
			dsn, _ = cfg.Settings["path"].(string)
		}
		if dsn == "" {
			return nil, fmt.Errorf("inkgrid.datasource.connection_failed: SQLite 缺少 path/dsn")
		}
		if !strings.Contains(dsn, "?") {
			dsn += "?_pragma=query_only(1)"
		}
		return sql.Open("sqlite", dsn)
	case "mysql":
		return sql.Open("mysql", dsn)
	case "postgres":
		return sql.Open("pgx", dsn)
	default:
		return nil, fmt.Errorf("unsupported sql driver %s", cfg.Type)
	}
}

// queryHTTP fetches JSON from an HTTP endpoint with strict SSRF protection (D04 §3).
func (m *Manager) queryHTTP(ctx context.Context, cfg Config, jsonPath string, params map[string]any) ([]map[string]any, error) {
	rawURL, _ := cfg.Settings["url"].(string)
	method, _ := cfg.Settings["method"].(string)
	if method == "" {
		method = http.MethodGet
	}
	parsed, err := url.Parse(rawURL)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") {
		return nil, fmt.Errorf("inkgrid.datasource.ssrf_blocked: 无效的 HTTP/HTTPS URL")
	}

	dialer := &net.Dialer{
		Timeout: 5 * time.Second,
		Control: func(network, address string, c syscall.RawConn) error {
			host, _, err := net.SplitHostPort(address)
			if err != nil {
				return err
			}
			ip := net.ParseIP(host)
			if ip == nil {
				return fmt.Errorf("inkgrid.datasource.ssrf_blocked: 无法解析目标 IP")
			}
			if m.isBlockedIP(ip) {
				return fmt.Errorf("inkgrid.datasource.ssrf_blocked: 禁止访问内网/回环地址 %s", ip.String())
			}
			return nil
		},
	}

	client := &http.Client{
		Timeout:   10 * time.Second,
		Transport: &http.Transport{DialContext: dialer.DialContext},
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 3 {
				return fmt.Errorf("too many redirects")
			}
			return nil
		},
	}

	req, err := http.NewRequestWithContext(ctx, method, rawURL, nil)
	if err != nil {
		return nil, err
	}
	if headers, ok := cfg.Settings["headers"].(map[string]any); ok {
		for k, v := range headers {
			req.Header.Set(k, fmt.Sprintf("%v", v))
		}
	}

	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("inkgrid.datasource.connection_failed: %w", err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, 20<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode >= 400 {
		return nil, fmt.Errorf("inkgrid.datasource.connection_failed: HTTP %d", resp.StatusCode)
	}

	var raw any
	dec := json.NewDecoder(strings.NewReader(string(body)))
	dec.UseNumber()
	if err := dec.Decode(&raw); err != nil {
		return nil, fmt.Errorf("inkgrid.datasource.invalid_json: %w", err)
	}

	target := extractSimpleJSONPath(raw, jsonPath)
	return normalizeToRows(target), nil
}

func (m *Manager) isBlockedIP(ip net.IP) bool {
	for _, allowed := range m.allowCIDRs {
		if allowed.Contains(ip) {
			return false
		}
	}
	if ip.IsLoopback() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsPrivate() || ip.IsUnspecified() {
		return true
	}
	return false
}

func extractSimpleJSONPath(data any, path string) any {
	p := strings.TrimSpace(path)
	p = strings.TrimPrefix(p, "$")
	p = strings.TrimPrefix(p, ".")
	if p == "" {
		return data
	}
	cur := data
	for _, part := range strings.Split(p, ".") {
		if m, ok := cur.(map[string]any); ok {
			cur = m[part]
		} else {
			return nil
		}
	}
	return cur
}

func normalizeToRows(v any) []map[string]any {
	switch x := v.(type) {
	case []any:
		out := make([]map[string]any, 0, len(x))
		for _, item := range x {
			if m, ok := item.(map[string]any); ok {
				out = append(out, m)
			}
		}
		return out
	case map[string]any:
		return []map[string]any{x}
	default:
		return nil
	}
}

func ParseCSV(r io.Reader) ([]map[string]any, error) {
	cr := csv.NewReader(r)
	records, err := cr.ReadAll()
	if err != nil {
		return nil, err
	}
	if len(records) < 2 {
		return nil, nil
	}
	headers := records[0]
	out := make([]map[string]any, 0, len(records)-1)
	for _, row := range records[1:] {
		m := make(map[string]any, len(headers))
		for i, h := range headers {
			if i < len(row) {
				m[strings.TrimSpace(h)] = row[i]
			}
		}
		out = append(out, m)
	}
	return out, nil
}
