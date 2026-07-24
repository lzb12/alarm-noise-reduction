package alertrule

import (
	"crypto/sha1"
	"encoding/hex"
	"fmt"
	"log"
	"smart-alert-aggregator/internal/model"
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

// RuleProvider supplies enabled rules and receives runtime eval status updates
// (implemented by service.RuleService).
type RuleProvider interface {
	Enabled() []model.AlertRule
	UpdateEvalStatus(id string, state string, firing int, errMsg string)
}

// SourceProvider resolves a datasource with its real credentials
// (implemented by service.DatasourceService).
type SourceProvider interface {
	GetFull(id string) (model.Datasource, bool)
}

type seriesState struct {
	pendingSince time.Time
	firing       bool
	lastSeen     time.Time
	metric       map[string]string
}

type hostNameCache struct {
	fetchedAt  time.Time
	byInstance map[string]string // instance (with/without port) -> hostname
}

// Evaluator periodically runs PromQL against datasources and ingests alerts.
type Evaluator struct {
	rules  RuleProvider
	ds     SourceProvider
	ingest Ingester

	interval time.Duration
	stop     chan struct{}

	mu     sync.Mutex
	series map[string]map[string]*seriesState // ruleID -> seriesKey -> state

	hostMu    sync.Mutex
	hostCache map[string]*hostNameCache // datasourceID -> cache
}

func NewEvaluator(rules RuleProvider, ds SourceProvider, ingest Ingester, interval time.Duration) *Evaluator {
	// interval is the scheduler tick; per-rule eval_interval controls query cadence.
	if interval <= 0 || interval > 5*time.Second {
		interval = 5 * time.Second
	}
	return &Evaluator{
		rules:     rules,
		ds:        ds,
		ingest:    ingest,
		interval:  interval,
		stop:      make(chan struct{}),
		series:    make(map[string]map[string]*seriesState),
		hostCache: make(map[string]*hostNameCache),
	}
}

func (e *Evaluator) Start() {
	go e.loop()
	log.Printf("alert rule evaluator started (tick=%s, default rule interval=30s)", e.interval)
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

// EvaluateOnce runs enabled rules whose eval_interval has elapsed.
func (e *Evaluator) EvaluateOnce() {
	rules := e.rules.Enabled()
	now := time.Now()
	var batch []alert.Alert
	for _, rule := range rules {
		iv := ParseEvalInterval(rule.EvalInterval)
		if rule.LastEvalAt != nil && now.Sub(*rule.LastEvalAt) < iv {
			continue
		}
		batch = append(batch, e.evalRule(rule)...)
	}
	if len(batch) > 0 && e.ingest != nil {
		e.ingest.Ingest(batch)
	}
	e.cleanupDisabled(rules)
}

func (e *Evaluator) cleanupDisabled(enabled []model.AlertRule) {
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

func (e *Evaluator) evalRule(rule model.AlertRule) []alert.Alert {
	src, ok := e.ds.GetFull(rule.DatasourceID)
	if !ok {
		e.rules.UpdateEvalStatus(rule.ID, "error", 0, "数据源不存在")
		return nil
	}
	if !src.Enabled {
		e.rules.UpdateEvalStatus(rule.ID, "error", 0, "数据源已停用")
		return nil
	}

	samples, err := datasource.NewClient(src).InstantQuery(rule.PromQL, nil)
	if err != nil {
		e.rules.UpdateEvalStatus(rule.ID, "error", 0, err.Error())
		log.Printf("alertrule %s (%s): query error: %v", rule.Name, rule.ID, err)
		return nil
	}

	forDur, _ := time.ParseDuration(strings.TrimSpace(rule.For))
	if forDur < 0 {
		forDur = 0
	}
	now := time.Now()

	// series 身份只用原始指标标签；hostname 在 buildAlert 时再补，避免 key 抖动导致重复告警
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
	var resolvedMetrics []map[string]string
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
		out = append(out, e.buildAlert(rule, sm, "firing", now))
	}

	// resolve series that disappeared
	for key, st := range stMap {
		if _, ok := activeKeys[key]; ok {
			continue
		}
		if st.firing {
			resolvedMetrics = append(resolvedMetrics, cloneMetric(st.metric))
		}
		delete(stMap, key)
	}
	e.mu.Unlock()

	for _, metric := range resolvedMetrics {
		out = append(out, e.buildAlert(rule, datasource.Sample{Metric: metric}, "resolved", now))
	}

	state := "ok"
	if firing > 0 {
		state = "firing"
	} else if pending > 0 {
		state = "pending"
	}
	e.rules.UpdateEvalStatus(rule.ID, state, firing, "")
	return out
}

func (e *Evaluator) buildAlert(rule model.AlertRule, sm datasource.Sample, status string, now time.Time) alert.Alert {
	labels := map[string]string{}
	for k, v := range sm.Metric {
		labels[k] = v
	}
	for k, v := range rule.Labels {
		labels[k] = v
	}
	// fingerprint 用补主机名前的标签，保证重复评估身份稳定
	fp := fingerprint(rule.ID, labels)

	// 统一补齐 hostname（不影响 series / fingerprint）
	if strings.TrimSpace(labels["hostname"]) == "" {
		if hn := strings.TrimSpace(labels["nodename"]); hn != "" {
			labels["hostname"] = hn
		} else if hn := strings.TrimSpace(labels["host"]); hn != "" {
			labels["hostname"] = hn
		} else if hn := e.lookupHostname(rule.DatasourceID, labels["instance"]); hn != "" {
			labels["hostname"] = hn
		}
	}
	labels["alertname"] = rule.Name
	labels["severity"] = rule.Severity
	labels["saa_rule_id"] = rule.ID
	labels["saa_source"] = "alertrule"
	if ds := strings.TrimSpace(rule.DatasourceID); ds != "" {
		labels["saa_datasource_id"] = ds
	}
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

func (e *Evaluator) lookupHostname(dsID, instance string) string {
	dsID = strings.TrimSpace(dsID)
	instance = strings.TrimSpace(instance)
	if dsID == "" || instance == "" {
		return ""
	}

	e.hostMu.Lock()
	cache := e.hostCache[dsID]
	if cache != nil && time.Since(cache.fetchedAt) < 5*time.Minute {
		hn := hostnameFromCache(cache, instance)
		e.hostMu.Unlock()
		return hn
	}
	e.hostMu.Unlock()

	src, ok := e.ds.GetFull(dsID)
	if !ok || !src.Enabled {
		return ""
	}
	samples, err := datasource.NewClient(src).InstantQuery("node_uname_info", nil)
	if err != nil {
		log.Printf("alertrule: node_uname_info via %s failed: %v", dsID, err)
		// 缓存空结果，避免每次评估都打挂掉的查询
		e.hostMu.Lock()
		e.hostCache[dsID] = &hostNameCache{fetchedAt: time.Now(), byInstance: map[string]string{}}
		e.hostMu.Unlock()
		return ""
	}

	byInst := make(map[string]string, len(samples))
	for _, sm := range samples {
		inst := strings.TrimSpace(sm.Metric["instance"])
		hn := strings.TrimSpace(sm.Metric["nodename"])
		if hn == "" {
			hn = strings.TrimSpace(sm.Metric["hostname"])
		}
		if inst == "" || hn == "" {
			continue
		}
		byInst[inst] = hn
		// 同时索引去端口形式，兼容 instance 带/不带端口
		if i := strings.LastIndex(inst, ":"); i > 0 && strings.Count(inst, ":") == 1 {
			byInst[inst[:i]] = hn
		}
	}

	e.hostMu.Lock()
	e.hostCache[dsID] = &hostNameCache{fetchedAt: time.Now(), byInstance: byInst}
	hn := hostnameFromCache(e.hostCache[dsID], instance)
	e.hostMu.Unlock()
	return hn
}

func hostnameFromCache(cache *hostNameCache, instance string) string {
	if cache == nil || cache.byInstance == nil {
		return ""
	}
	if hn := cache.byInstance[instance]; hn != "" {
		return hn
	}
	if i := strings.LastIndex(instance, ":"); i > 0 && strings.Count(instance, ":") == 1 {
		return cache.byInstance[instance[:i]]
	}
	return ""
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
// at is an optional evaluation timestamp (Prometheus instant query "time").
func PreviewQuery(ds SourceProvider, datasourceID, promQL string, at *time.Time) ([]datasource.Sample, error) {
	src, ok := ds.GetFull(datasourceID)
	if !ok {
		return nil, fmt.Errorf("数据源不存在")
	}
	if !src.Enabled {
		return nil, fmt.Errorf("数据源已停用")
	}
	return datasource.NewClient(src).InstantQuery(promQL, at)
}

// PreviewRangeQuery runs a range PromQL query for charting.
func PreviewRangeQuery(ds SourceProvider, datasourceID, promQL string, start, end time.Time, step time.Duration) ([]datasource.Series, error) {
	src, ok := ds.GetFull(datasourceID)
	if !ok {
		return nil, fmt.Errorf("数据源不存在")
	}
	if !src.Enabled {
		return nil, fmt.Errorf("数据源已停用")
	}
	return datasource.NewClient(src).RangeQuery(promQL, start, end, step)
}
