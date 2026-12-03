package main

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"
)

const agentVersion = "0.1.0"

type Calibration struct {
	OffsetXMm float64 `json:"offsetXMm"`
	OffsetYMm float64 `json:"offsetYMm"`
}

type PrinterInfo struct {
	Name        string      `json:"name"`
	IsDefault   bool        `json:"isDefault"`
	Status      string      `json:"status"`
	Calibration Calibration `json:"calibration"`
}

type AgentConfig struct {
	AllowedOrigins map[string]string      `json:"allowedOrigins"` // origin -> token
	Calibrations   map[string]Calibration `json:"calibrations"`   // printerName -> mm offset
}

type PrintJob struct {
	ID        string `json:"jobId"`
	Printer   string `json:"printer"`
	Copies    int    `json:"copies"`
	Status    string `json:"status"`
	Error     string `json:"error,omitempty"`
	CreatedAt string `json:"createdAt"`
}

type Agent struct {
	mu      sync.RWMutex
	cfgPath string
	cfg     AgentConfig
	jobs    map[string]*PrintJob
}

func newAgent() *Agent {
	home, _ := os.UserHomeDir()
	dir := filepath.Join(home, ".inkgrid-agent")
	_ = os.MkdirAll(dir, 0755)
	cfgPath := filepath.Join(dir, "config.json")
	a := &Agent{
		cfgPath: cfgPath,
		cfg: AgentConfig{
			AllowedOrigins: map[string]string{},
			Calibrations:   map[string]Calibration{},
		},
		jobs: map[string]*PrintJob{},
	}
	if raw, err := os.ReadFile(cfgPath); err == nil {
		_ = json.Unmarshal(raw, &a.cfg)
		if a.cfg.AllowedOrigins == nil {
			a.cfg.AllowedOrigins = map[string]string{}
		}
		if a.cfg.Calibrations == nil {
			a.cfg.Calibrations = map[string]Calibration{}
		}
	}
	return a
}

func (a *Agent) saveCfg() {
	raw, _ := json.MarshalIndent(a.cfg, "", "  ")
	_ = os.WriteFile(a.cfgPath, raw, 0600)
}

func (a *Agent) listSystemPrinters() []PrinterInfo {
	var printers []PrinterInfo
	if runtime.GOOS == "windows" {
		out, err := exec.Command("powershell", "-NoProfile", "-Command",
			"Get-Printer | Select-Object Name, PrinterStatus | ConvertTo-Json -Compress").Output()
		if err == nil && len(out) > 0 {
			var list []struct {
				Name          string `json:"Name"`
				PrinterStatus any    `json:"PrinterStatus"`
			}
			if err := json.Unmarshal(out, &list); err != nil {
				var single struct {
					Name          string `json:"Name"`
					PrinterStatus any    `json:"PrinterStatus"`
				}
				if json.Unmarshal(out, &single) == nil && single.Name != "" {
					list = append(list, single)
				}
			}
			for i, p := range list {
				printers = append(printers, PrinterInfo{
					Name:        p.Name,
					IsDefault:   i == 0,
					Status:      "ready",
					Calibration: a.cfg.Calibrations[p.Name],
				})
			}
		}
	} else {
		// macOS / Linux / 信创统信麒麟 CUPS
		out, err := exec.Command("lpstat", "-p").Output()
		if err == nil {
			for idx, line := range strings.Split(string(out), "\n") {
				fields := strings.Fields(line)
				if len(fields) >= 2 && (fields[0] == "printer" || fields[0] == "打印机") {
					name := fields[1]
					printers = append(printers, PrinterInfo{
						Name:        name,
						IsDefault:   idx == 0,
						Status:      "ready",
						Calibration: a.cfg.Calibrations[name],
					})
				}
			}
		}
	}
	return printers
}

func (a *Agent) submitPDF(printer string, copies int, pdfBytes []byte) error {
	if copies <= 0 {
		copies = 1
	}
	tmp, err := os.CreateTemp("", "inkgrid-print-*.pdf")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	_, _ = tmp.Write(pdfBytes)
	_ = tmp.Close()
	// Clean up asynchronously after spooling
	go func() {
		time.Sleep(30 * time.Second)
		_ = os.Remove(tmpPath)
	}()

	if runtime.GOOS == "windows" {
		// Native Windows print verb (supports default or named printer silently)
		script := fmt.Sprintf(`Start-Process -FilePath %q -Verb Print -WindowStyle Hidden`, tmpPath)
		if printer != "" {
			script = fmt.Sprintf(`Start-Process -FilePath %q -Verb PrintTo -ArgumentList %q -WindowStyle Hidden`, tmpPath, printer)
		}
		return exec.Command("powershell", "-NoProfile", "-Command", script).Run()
	}

	// macOS / Linux / 信创 CUPS 1:1 no-scaling silent print
	args := []string{"-n", fmt.Sprintf("%d", copies), "-o", "fit-to-page=false"}
	if printer != "" {
		args = append([]string{"-d", printer}, args...)
	}
	args = append(args, tmpPath)
	return exec.Command("lp", args...).Run()
}

func main() {
	addr := flag.String("addr", "127.0.0.1:19527", "Local loopback listen address")
	flag.Parse()

	ag := newAgent()
	mux := http.NewServeMux()

	mux.HandleFunc("GET /v1/health", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 200, map[string]any{
			"status":   "ok",
			"agent":    "inkgrid-agent",
			"version":  agentVersion,
			"platform": runtime.GOOS + "/" + runtime.GOARCH,
		})
	})

	mux.HandleFunc("POST /v1/pair", func(w http.ResponseWriter, r *http.Request) {
		origin := r.Header.Get("Origin")
		if origin == "" {
			origin = "local"
		}
		b := make([]byte, 16)
		_, _ = rand.Read(b)
		tok := "iga_" + hex.EncodeToString(b)
		ag.mu.Lock()
		ag.cfg.AllowedOrigins[origin] = tok
		ag.saveCfg()
		ag.mu.Unlock()
		writeJSON(w, 200, map[string]any{"token": tok, "origin": origin})
	})

	mux.HandleFunc("GET /v1/printers", func(w http.ResponseWriter, r *http.Request) {
		ag.mu.RLock()
		list := ag.listSystemPrinters()
		ag.mu.RUnlock()
		writeJSON(w, 200, map[string]any{"printers": list})
	})

	mux.HandleFunc("PUT /v1/printers/{name}/calibration", func(w http.ResponseWriter, r *http.Request) {
		name := r.PathValue("name")
		var cal Calibration
		if err := json.NewDecoder(r.Body).Decode(&cal); err != nil {
			writeJSON(w, 400, map[string]any{"error": err.Error()})
			return
		}
		ag.mu.Lock()
		ag.cfg.Calibrations[name] = cal
		ag.saveCfg()
		ag.mu.Unlock()
		writeJSON(w, 200, map[string]any{"printer": name, "calibration": cal})
	})

	mux.HandleFunc("POST /v1/print/pdf", func(w http.ResponseWriter, r *http.Request) {
		printer := r.URL.Query().Get("printer")
		copies := 1
		if c := r.URL.Query().Get("copies"); c != "" {
			fmt.Sscanf(c, "%d", &copies)
		}
		pdfBytes, err := io.ReadAll(io.LimitReader(r.Body, 50<<20))
		if err != nil || len(pdfBytes) == 0 {
			writeJSON(w, 400, map[string]any{"error": "空 PDF 负载"})
			return
		}
		b := make([]byte, 6)
		_, _ = rand.Read(b)
		jobID := "job_" + hex.EncodeToString(b)
		job := &PrintJob{
			ID: jobID, Printer: printer, Copies: copies, Status: "printing",
			CreatedAt: time.Now().UTC().Format(time.RFC3339),
		}
		ag.mu.Lock()
		ag.jobs[jobID] = job
		ag.mu.Unlock()

		if err := ag.submitPDF(printer, copies, pdfBytes); err != nil {
			ag.mu.Lock()
			job.Status = "failed"
			job.Error = err.Error()
			ag.mu.Unlock()
			writeJSON(w, 500, job)
			return
		}
		ag.mu.Lock()
		job.Status = "completed"
		ag.mu.Unlock()
		writeJSON(w, 200, job)
	})

	mux.HandleFunc("GET /v1/jobs/{id}", func(w http.ResponseWriter, r *http.Request) {
		ag.mu.RLock()
		job, ok := ag.jobs[r.PathValue("id")]
		ag.mu.RUnlock()
		if !ok {
			writeJSON(w, 404, map[string]any{"error": "job not found"})
			return
		}
		writeJSON(w, 200, job)
	})

	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		origin := r.Header.Get("Origin")
		if origin != "" {
			w.Header().Set("Access-Control-Allow-Origin", origin)
		} else {
			w.Header().Set("Access-Control-Allow-Origin", "*")
		}
		w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, OPTIONS")
		w.Header().Set("Access-Control-Allow-Headers", "Content-Type, X-Agent-Token")
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		mux.ServeHTTP(w, r)
	})

	fmt.Printf("  墨格本地静默打印代理 inkgrid-agent v%s 已启动 (%s)\n", agentVersion, *addr)
	fmt.Printf("  ➜  替代 Lodop · 跨平台零水印 · 本机回环监听\n")
	log.Fatal(http.ListenAndServe(*addr, handler))
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
