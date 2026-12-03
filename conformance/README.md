# InkGrid Conformance & POC Test Suite

InkGrid uses automated unit, integration, and benchmark tests to enforce core invariants `R1`–`R8`:

- **R1 (Zero Headless Chrome)** & **R2 (Single Layout IR)**: `internal/render/pdf/pdf_test.go` — verifies pure-Go vector PDF + CJK font subsetting + vector Code128/QRCode + diagonal header + offset calibration without Chromium.
- **R3 (Decimal Financial Precision)**: `internal/expr/expr_test.go` — verifies `0.1 + 0.2 == 0.3`, 18-digit financial rounding, and《支付结算办法》`RMB()` Chinese uppercase conversion.
- **Parent-Child Expansion & Cross-Tab (POC-1)**: `internal/grid/expander_test.go` — verifies LeftParent/TopParent DAG cycle detection, dynamic multi-level grouping, cross-tab intersection, scoped `SUM()` subtotals, and 10,000-row expansion latency.
- **Native Excel Export (POC-3)**: `internal/render/excel/excel_test.go` — verifies 10,000-row `.xlsx` export with merged cells, accounting formats, and PrintTitles.
- **End-to-End Server & Security**: `internal/server/server_test.go` — verifies all 6 built-in Chinese templates render to IR/PDF/XLSX, multi-order batch PDF merge, and SQL read-only sandbox injection blocking.

Run the entire suite:

```bash
go test -v ./...
```
