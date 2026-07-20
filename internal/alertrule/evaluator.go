package alertrule

import (
	"crypto/sha1"
	"encoding/hex"
	"fmt"
	"log"
	"sort"
	"strings"
	"sync"
	"time"

	"smart-alert-aggregator/internal/alert"
	"smart-alert-aggregator/internal/datasource"
)

// Ingester receives evaluated alerts (typically Aggregator.Ingest).
type Ingester interface {
	Ingest(alerts []alert.Alert)
}

type seriesState struct {
	pendingSince time.Time
	firing       bool
	lastSeen     time.Time
	metric       map[string]string
}

// Evaluator periodically runs PromQL against datasources and ingests alerts.
type Evaluator struct {
	rules  *Store
	ds     *datasource.Store
	ingest Ingester

	interval time.Duration
	stop     chan struct{}

	mu     sync.Mutex
	series map[string]map[string]*seriesState // ruleID -> seriesKey -> state
}

func NewEvaluator(rules *Store, ds *datasource.Store, ingest Ingester, interval time.Duration) *Evaluator {
	if interval <= 0 {
		interval = 15 * time.Second
	}
	return &Evaluator{
		rules:    rules,
		ds:       ds,
		ingest:   ingest,
		interval: interval,
		stop:     make(chan struct{}),
		series:   make(map[string]map[string]*seriesState),
	}
}

func (e *Evaluator) Start() {
	go e.loop()
	log.Printf("alert rule evaluator started (interval=%s)", e.interval)
}

func (e *Evaluator) Stop() {
	select {
	case <-e.stop:
	default:
		close(e.stop)
	}
}

func (e *Evaluator) loop() {
	// first tick soon after start
	t := time.NewTimer(2 * time.Second)
	for {
		select {
		case <-e.stop:
			t.Stop()
			return
		case <-t.C:
			e.EvaluateOnce()
			t.Reset(e.interval)
		}
	}
}

// EvaluateOnce runs all enabled rules once (also used by API "立即评估").
func (e *Evaluator) EvaluateOnce() {
	rules := e.rules.Enabled()
	for _, rule := range rules {
		e.evalRule(rule)
	}
	e.cleanupDisabled(rules)
}

func (e *Evaluator) cleanupDisabled(enabled []Rule) {
	alive := make(map[string]struct{}, len(enabled))
	for _, r := range enabled {
		alive[r.ID] = struct{}{}
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	for id := range e.series {
		if _, ok := alive[id]; !ok {
			delete(e.series, id)
		}
	}
}

func (e *Evaluator) evalRule(rule Rule) {
	src, ok := e.ds.GetFull(rule.DatasourceID)
	if !ok {
		e.rules.UpdateEvalStatus(rule.ID, "error", 0, "数据源不存在")
		return
	}
	if !src.Enabled {
		e.rules.UpdateEvalStatus(rule.ID, "error", 0, "数据源已停用")
		return
	}

	samples, err := src.InstantQuery(rule.PromQL)
	if err != nil {
		e.rules.UpdateEvalStatus(rule.ID, "error", 0, err.Error())
		log.Printf("alertrule %s (%s): query error: %v", rule.Name, rule.ID, err)
		return
	}

	forDur, _ := time.ParseDuration(rule.For)
	now := time.Now()

	activeKeys := make(map[string]datasource.Sample, len(samples))
	for _, sm := range samples {
		key := seriesKey(sm.Metric)
		activeKeys[key] = sm
	}

	e.mu.Lock()
	stMap := e.series[rule.ID]
	if stMap == nil {
		stMap = make(map[string]*seriesState)
		e.series[rule.ID] = stMap
	}

	var out []alert.Alert
	pending := 0
	firing := 0

	for key, sm := range activeKeys {
		st := stMap[key]
		if st == nil {
			st = &seriesState{pendingSince: now, lastSeen: now, metric: cloneMetric(sm.Metric)}
			stMap[key] = st
		} else {
			st.lastSeen = now
			st.metric = cloneMetric(sm.Metric)
		}
		if !st.firing {
			if now.Sub(st.pendingSince) >= forDur {
				st.firing = true
			} else {
				pending++
				continue
			}
		}
		firing++
		out = append(out, buildAlert(rule, sm, "firing", now))
	}

	// resolve series that disappeared
	for key, st := range stMap {
		if _, ok := activeKeys[key]; ok {
			continue
		}
		if st.firing {
			out = append(out, buildAlert(rule, datasource.Sample{Metric: st.metric}, "resolved", now))
		}
		delete(stMap, key)
	}
	e.mu.Unlock()

	state := "ok"
	if firing > 0 {
		state = "firing"
	} else if pending > 0 {
		state = "pending"
	}
	e.rules.UpdateEvalStatus(rule.ID, state, firing, "")

	if len(out) > 0 && e.ingest != nil {
		e.ingest.Ingest(out)
	}
}

func buildAlert(rule Rule, sm datasource.Sample, status string, now time.Time) alert.Alert {
	labels := map[string]string{}
	for k, v := range sm.Metric {
		labels[k] = v
	}
	for k, v := range rule.Labels {
		labels[k] = v
	}
	labels["alertname"] = rule.Name
	labels["severity"] = rule.Severity
	labels["saa_rule_id"] = rule.ID
	labels["saa_source"] = "alertrule"
	if gid := strings.TrimSpace(rule.GroupID); gid != "" {
		labels["saa_group_id"] = gid
	}
	if cd := strings.TrimSpace(rule.Cooldown); cd != "" {
		labels["saa_cooldown"] = cd
	}

	annotations := map[string]string{}
	for k, v := range rule.Annotations {
		annotations[k] = v
	}
	if sm.Value != "" {
		annotations["value"] = sm.Value
	}
	if annotations["summary"] == "" {
		annotations["summary"] = rule.Name
	}
	if annotations["description"] == "" {
		if rule.Note != "" {
			annotations["description"] = rule.Note
		} else {
			annotations["description"] = fmt.Sprintf("PromQL: %s", rule.PromQL)
		}
	}

	fp := fingerprint(rule.ID, sm.Metric)
	al := alert.Alert{
		Status:      status,
		Labels:      labels,
		Annotations: annotations,
		StartsAt:    now,
		Fingerprint: fp,
	}
	if status == "resolved" {
		al.EndsAt = now
	}
	return al
}

func cloneMetric(m map[string]string) map[string]string {
	if len(m) == 0 {
		return map[string]string{}
	}
	out := make(map[string]string, len(m))
	for k, v := range m {
		out[k] = v
	}
	return out
}

func seriesKey(metric map[string]string) string {
	if len(metric) == 0 {
		return "{}"
	}
	keys := make([]string, 0, len(metric))
	for k := range metric {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var b strings.Builder
	for _, k := range keys {
		b.WriteString(k)
		b.WriteByte('=')
		b.WriteString(metric[k])
		b.WriteByte(',')
	}
	return b.String()
}

func fingerprint(ruleID string, metric map[string]string) string {
	h := sha1.New()
	_, _ = h.Write([]byte(ruleID))
	_, _ = h.Write([]byte("|"))
	_, _ = h.Write([]byte(seriesKey(metric)))
	return hex.EncodeToString(h.Sum(nil))[:16]
}

// PreviewQuery runs PromQL against a datasource without creating a rule.
func PreviewQuery(ds *datasource.Store, datasourceID, promQL string) ([]datasource.Sample, error) {
	src, ok := ds.GetFull(datasourceID)
	if !ok {
		return nil, fmt.Errorf("数据源不存在")
	}
	if !src.Enabled {
		return nil, fmt.Errorf("数据源已停用")
	}
	return src.InstantQuery(promQL)
}

// PreviewRangeQuery runs a range PromQL query for charting.
func PreviewRangeQuery(ds *datasource.Store, datasourceID, promQL string, start, end time.Time, step time.Duration) ([]datasource.Series, error) {
	src, ok := ds.GetFull(datasourceID)
	if !ok {
		return nil, fmt.Errorf("数据源不存在")
	}
	if !src.Enabled {
		return nil, fmt.Errorf("数据源已停用")
	}
	return src.RangeQuery(promQL, start, end, step)
}
