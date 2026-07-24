package datasource

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"smart-alert-aggregator/internal/model"
)

// Client talks to a Prometheus HTTP API.
type Client struct {
	URL      string
	Username string
	Password string
}

// NewClient builds a client from a persisted datasource.
func NewClient(ds model.Datasource) Client {
	return Client{URL: ds.URL, Username: ds.Username, Password: ds.Password}
}

// Sample is one Prometheus instant-query result.
type Sample struct {
	Metric map[string]string `json:"metric"`
	Value  string            `json:"value"`
	TS     float64           `json:"ts"`
}

// Point is a timestamped value in a range series.
type Point struct {
	TS    float64 `json:"ts"`
	Value string  `json:"value"`
}

// Series is one Prometheus range-query result.
type Series struct {
	Metric map[string]string `json:"metric"`
	Values []Point           `json:"values"`
}

// AlertRuleRemote is an alerting rule from Prometheus /api/v1/rules.
type AlertRuleRemote struct {
	Name        string            `json:"name"`
	Query       string            `json:"query"`
	Duration    float64           `json:"duration"` // seconds
	Labels      map[string]string `json:"labels"`
	Annotations map[string]string `json:"annotations"`
	Health      string            `json:"health"`
	State       string            `json:"state"`
	Group       string            `json:"group"`
	File        string            `json:"file"`
}

func (s Client) doGET(path string, q url.Values) ([]byte, error) {
	return s.doGETTimeout(path, q, 15*time.Second)
}

func (s Client) doGETTimeout(path string, q url.Values, timeout time.Duration) ([]byte, error) {
	base := strings.TrimRight(s.URL, "/")
	u := base + path
	if len(q) > 0 {
		u += "?" + q.Encode()
	}
	if timeout <= 0 {
		timeout = 15 * time.Second
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	if s.Username != "" {
		req.SetBasicAuth(s.Username, s.Password)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 32<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode >= 300 {
		return nil, fmt.Errorf("prometheus HTTP %d: %s", resp.StatusCode, truncate(string(body), 300))
	}
	return body, nil
}

// InstantQuery runs PromQL against /api/v1/query.
// If at is non-nil, it is sent as the Prometheus "time" evaluation timestamp.
func (s Client) InstantQuery(promQL string, at *time.Time) ([]Sample, error) {
	promQL = strings.TrimSpace(promQL)
	if promQL == "" {
		return nil, fmt.Errorf("查询语句不能为空")
	}
	q := url.Values{}
	q.Set("query", promQL)
	if at != nil && !at.IsZero() {
		q.Set("time", strconv.FormatFloat(float64(at.UnixNano())/1e9, 'f', -1, 64))
	}
	body, err := s.doGET("/api/v1/query", q)
	if err != nil {
		return nil, err
	}
	var payload struct {
		Status string `json:"status"`
		Data   struct {
			ResultType string `json:"resultType"`
			Result     []struct {
				Metric map[string]string `json:"metric"`
				Value  []interface{}     `json:"value"`
			} `json:"result"`
		} `json:"data"`
		Error string `json:"error"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		return nil, fmt.Errorf("parse query response: %w", err)
	}
	if payload.Status != "success" {
		msg := payload.Error
		if msg == "" {
			msg = "query failed"
		}
		return nil, fmt.Errorf("%s", msg)
	}
	out := make([]Sample, 0, len(payload.Data.Result))
	for _, r := range payload.Data.Result {
		sm := Sample{Metric: r.Metric}
		if len(r.Value) >= 2 {
			if ts, ok := r.Value[0].(float64); ok {
				sm.TS = ts
			}
			sm.Value = fmt.Sprint(r.Value[1])
		}
		out = append(out, sm)
	}
	return out, nil
}

// RangeQuery runs PromQL against /api/v1/query_range.
func (s Client) RangeQuery(promQL string, start, end time.Time, step time.Duration) ([]Series, error) {
	promQL = strings.TrimSpace(promQL)
	if promQL == "" {
		return nil, fmt.Errorf("查询语句不能为空")
	}
	if !end.After(start) {
		return nil, fmt.Errorf("时间范围无效")
	}
	if step <= 0 {
		step = 30 * time.Second
	}
	q := url.Values{}
	q.Set("query", promQL)
	q.Set("start", strconv.FormatFloat(float64(start.Unix())+float64(start.Nanosecond())/1e9, 'f', -1, 64))
	q.Set("end", strconv.FormatFloat(float64(end.Unix())+float64(end.Nanosecond())/1e9, 'f', -1, 64))
	q.Set("step", formatStep(step))
	body, err := s.doGETTimeout("/api/v1/query_range", q, 45*time.Second)
	if err != nil {
		return nil, err
	}
	var payload struct {
		Status string `json:"status"`
		Data   struct {
			ResultType string `json:"resultType"`
			Result     []struct {
				Metric map[string]string `json:"metric"`
				Values [][]interface{}   `json:"values"`
			} `json:"result"`
		} `json:"data"`
		Error string `json:"error"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		return nil, fmt.Errorf("parse range response: %w", err)
	}
	if payload.Status != "success" {
		msg := payload.Error
		if msg == "" {
			msg = "query_range failed"
		}
		return nil, fmt.Errorf("%s", msg)
	}
	out := make([]Series, 0, len(payload.Data.Result))
	for _, r := range payload.Data.Result {
		ser := Series{Metric: r.Metric, Values: make([]Point, 0, len(r.Values))}
		for _, pair := range r.Values {
			if len(pair) < 2 {
				continue
			}
			pt := Point{Value: fmt.Sprint(pair[1])}
			if ts, ok := pair[0].(float64); ok {
				pt.TS = ts
			}
			ser.Values = append(ser.Values, pt)
		}
		out = append(out, ser)
	}
	return out, nil
}

func formatStep(d time.Duration) string {
	if d%time.Hour == 0 && d >= time.Hour {
		return strconv.Itoa(int(d/time.Hour)) + "h"
	}
	if d%time.Minute == 0 && d >= time.Minute {
		return strconv.Itoa(int(d/time.Minute)) + "m"
	}
	sec := int(d / time.Second)
	if sec < 1 {
		sec = 1
	}
	return strconv.Itoa(sec) + "s"
}

// FetchAlertRules loads alerting rules from Prometheus.
func (s Client) FetchAlertRules() ([]AlertRuleRemote, error) {
	q := url.Values{}
	q.Set("type", "alert")
	body, err := s.doGET("/api/v1/rules", q)
	if err != nil {
		return nil, err
	}
	var payload struct {
		Status string `json:"status"`
		Data   struct {
			Groups []struct {
				Name  string `json:"name"`
				File  string `json:"file"`
				Rules []struct {
					Name        string            `json:"name"`
					Query       string            `json:"query"`
					Duration    float64           `json:"duration"`
					Labels      map[string]string `json:"labels"`
					Annotations map[string]string `json:"annotations"`
					Health      string            `json:"health"`
					State       string            `json:"state"`
					Type        string            `json:"type"`
				} `json:"rules"`
			} `json:"groups"`
		} `json:"data"`
		Error string `json:"error"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		return nil, fmt.Errorf("parse rules response: %w", err)
	}
	if payload.Status != "success" {
		msg := payload.Error
		if msg == "" {
			msg = "rules query failed"
		}
		return nil, fmt.Errorf("%s", msg)
	}
	out := make([]AlertRuleRemote, 0)
	for _, g := range payload.Data.Groups {
		for _, r := range g.Rules {
			if r.Type != "" && r.Type != "alerting" {
				continue
			}
			out = append(out, AlertRuleRemote{
				Name: r.Name, Query: r.Query, Duration: r.Duration,
				Labels: r.Labels, Annotations: r.Annotations,
				Health: r.Health, State: r.State, Group: g.Name, File: g.File,
			})
		}
	}
	return out, nil
}

// LabelValues lists values for a Prometheus label (e.g. __name__ for metric names).
func (s Client) LabelValues(label string) ([]string, error) {
	label = strings.TrimSpace(label)
	if label == "" {
		label = "__name__"
	}
	body, err := s.doGET("/api/v1/label/"+url.PathEscape(label)+"/values", nil)
	if err != nil {
		return nil, err
	}
	var payload struct {
		Status string   `json:"status"`
		Data   []string `json:"data"`
		Error  string   `json:"error"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		return nil, fmt.Errorf("parse label values: %w", err)
	}
	if payload.Status != "success" {
		msg := payload.Error
		if msg == "" {
			msg = "label values failed"
		}
		return nil, fmt.Errorf("%s", msg)
	}
	return payload.Data, nil
}

// DurationSeconds formats prometheus rule duration for "for" field.
func DurationSeconds(sec float64) string {
	if sec <= 0 {
		return "0s"
	}
	d := time.Duration(sec * float64(time.Second))
	// prefer compact form
	if d%time.Minute == 0 {
		return strconv.Itoa(int(d/time.Minute)) + "m"
	}
	return d.Round(time.Second).String()
}
