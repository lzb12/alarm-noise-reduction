package datasource

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"smart-alert-aggregator/internal/model"
)

// TestSource probes a Prometheus endpoint (used for unsaved form too).
func TestSource(src model.Datasource) (TestResult, error) {
	start := time.Now()
	client := &http.Client{Timeout: 8 * time.Second}

	buildURL := strings.TrimRight(src.URL, "/") + "/api/v1/status/buildinfo"
	req, err := http.NewRequestWithContext(context.Background(), http.MethodGet, buildURL, nil)
	if err != nil {
		return TestResult{OK: false, Message: err.Error()}, nil
	}
	if src.Username != "" {
		req.SetBasicAuth(src.Username, src.Password)
	}
	resp, err := client.Do(req)
	if err != nil {
		return TestResult{OK: false, Message: "连接失败: " + err.Error(), LatencyMS: time.Since(start).Milliseconds()}, nil
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
	if resp.StatusCode >= 300 {
		return TestResult{
			OK: false, Message: fmt.Sprintf("HTTP %d: %s", resp.StatusCode, truncate(string(body), 200)),
			LatencyMS: time.Since(start).Milliseconds(),
		}, nil
	}

	version := ""
	var build struct {
		Status string `json:"status"`
		Data   struct {
			Version string `json:"version"`
		} `json:"data"`
	}
	if json.Unmarshal(body, &build) == nil && build.Data.Version != "" {
		version = build.Data.Version
	}

	alertCount := 0
	rulesURL := strings.TrimRight(src.URL, "/") + "/api/v1/rules?type=alert"
	rreq, err := http.NewRequestWithContext(context.Background(), http.MethodGet, rulesURL, nil)
	if err == nil {
		if src.Username != "" {
			rreq.SetBasicAuth(src.Username, src.Password)
		}
		if rresp, err := client.Do(rreq); err == nil {
			defer rresp.Body.Close()
			rbody, _ := io.ReadAll(io.LimitReader(rresp.Body, 8<<20))
			if rresp.StatusCode < 300 {
				alertCount = countAlertRules(rbody)
			}
		}
	}

	msg := "连接成功"
	if version != "" {
		msg = "连接成功 · Prometheus " + version
	}
	return TestResult{
		OK: true, Message: msg, Version: version,
		AlertRules: alertCount, LatencyMS: time.Since(start).Milliseconds(),
	}, nil
}

func countAlertRules(body []byte) int {
	var payload struct {
		Data struct {
			Groups []struct {
				Rules []struct {
					Type string `json:"type"`
				} `json:"rules"`
			} `json:"groups"`
		} `json:"data"`
	}
	if json.Unmarshal(body, &payload) != nil {
		return 0
	}
	n := 0
	for _, g := range payload.Data.Groups {
		for _, r := range g.Rules {
			if r.Type == "alerting" || r.Type == "" {
				n++
			}
		}
	}
	return n
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "..."
}
