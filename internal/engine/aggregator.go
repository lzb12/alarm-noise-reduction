package engine

import (
	"context"
	"log"
	"sort"
	"strings"
	"sync"
	"time"

	"smart-alert-aggregator/internal/alert"
	"smart-alert-aggregator/internal/config"
	"smart-alert-aggregator/internal/history"
	"smart-alert-aggregator/internal/model"
	"smart-alert-aggregator/internal/notifier"
	"smart-alert-aggregator/internal/redisx"
	"smart-alert-aggregator/internal/template"
)

type ruleState struct {
	sentAt   time.Time
	targets  []string
	keys     map[string]time.Time
	cooldown time.Duration // per-rule cooldown used when last notified; 0 = global
}

// HistoryEvent is kept as an alias for API compatibility.
type HistoryEvent = history.Event

// MuteMatcher matches alerts/incidents against active mute rules
// (implemented by service.MuteService).
type MuteMatcher interface {
	Match(a alert.Alert) *model.MuteRule
	MatchIncident(alerts []alert.Alert, source string) *model.MuteRule
	CountActive() int
}

// GroupGetter resolves a business group by ID (implemented by service.GroupService).
type GroupGetter interface {
	Get(id string) (model.Group, bool)
}

// TagMatcher returns the tags for a business group (implemented by service.TagService).
type TagMatcher interface {
	MatchByGroup(groupID string) []model.Tag
}

// Aggregator keeps a live view of firing alerts and only notifies when the
// aggregated picture for a rule (alertname / blackbox) changes.
type Aggregator struct {
	cfg       *config.Config
	analyzer  *Analyzer
	severity  *SeverityEngine
	notifiers []notifier.Notifier
	renderer  *template.Renderer
	mutes     MuteMatcher
	history   *history.Store
	groups    GroupGetter
	tags      TagMatcher
	// cdStore is Redis-backed notify dedupe (TTL = repeat-alert / cooldown).
	// When nil (unit tests), falls back to in-memory lastByRule.
	cdStore *redisx.CooldownStore

	mu sync.Mutex

	active map[string]alert.Alert

	buffer          []alert.Alert
	pendingResolved []alert.Alert
	timer           *time.Timer
	maxTimer        *time.Timer
	started         bool
	windowAt        time.Time

	// per-rule cooldown mirror (tests / Redis fallback): "rule:HostOomKillDetected"
	lastByRule map[string]*ruleState

	stats Stats
}

// Stats are runtime counters for the dashboard.
type Stats struct {
	ReceivedTotal   int64 `json:"received_total"`
	NotifiedTotal   int64 `json:"notified_total"`
	MutedTotal      int64 `json:"muted_total"`
	SuppressedTotal int64 `json:"suppressed_total"`
	RecoveredTotal  int64 `json:"recovered_total"`
}

func NewAggregator(cfg *config.Config, notifiers []notifier.Notifier, mutes MuteMatcher, hist *history.Store, cd *redisx.CooldownStore) *Aggregator {
	return &Aggregator{
		cfg:             cfg,
		analyzer:        NewAnalyzer(cfg),
		severity:        NewSeverityEngine(cfg),
		notifiers:       notifiers,
		renderer:        template.NewRenderer(cfg.Notification.Cluster, cfg.Notification.MaxItems),
		mutes:           mutes,
		history:         hist,
		cdStore:         cd,
		active:          make(map[string]alert.Alert),
		buffer:          make([]alert.Alert, 0),
		pendingResolved: make([]alert.Alert, 0),
		lastByRule:      make(map[string]*ruleState),
	}
}

func (a *Aggregator) redisCtx() (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.Background(), 800*time.Millisecond)
}

func (a *Aggregator) SetGroups(g GroupGetter) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.groups = g
}

// SetTags installs the tag matcher used for level-based tag aggregation.
func (a *Aggregator) SetTags(t TagMatcher) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.tags = t
}

// Snapshot for the UI.
type Snapshot struct {
	ActiveCount  int         `json:"active_count"`
	BufferCount  int         `json:"buffer_count"`
	WindowOpen   bool        `json:"window_open"`
	WindowAt     *time.Time  `json:"window_at,omitempty"`
	MuteActive   int         `json:"mute_active"`
	Cooldown     string      `json:"cooldown"`
	Cluster      string      `json:"cluster"`
	Stats        Stats       `json:"stats"`
	Notifiers    []string    `json:"notifiers"`
	ActiveAlerts []AlertView `json:"active_alerts"`
}

// AlertView is a UI-friendly alert row.
type AlertView struct {
	Fingerprint string            `json:"fingerprint"`
	Status      string            `json:"status"`
	AlertName   string            `json:"alertname"`
	Severity    string            `json:"severity"`
	Instance    string            `json:"instance"`
	Hostname    string            `json:"hostname"`
	Job         string            `json:"job"`
	GroupID     string            `json:"group_id,omitempty"`
	Labels      map[string]string `json:"labels"`
	Annotations map[string]string `json:"annotations"`
	StartsAt    time.Time         `json:"starts_at"`
	Muted       bool              `json:"muted"`
	MuteID      string            `json:"mute_id,omitempty"`
	Description string            `json:"description"`
	Value       string            `json:"value"`
}

func (a *Aggregator) Snapshot() Snapshot {
	a.mu.Lock()
	defer a.mu.Unlock()

	active := make([]AlertView, 0, len(a.active))
	for _, al := range a.active {
		gid := strings.TrimSpace(al.Labels["saa_group_id"])
		view := AlertView{
			Fingerprint: al.Fingerprint,
			Status:      al.Status,
			AlertName:   al.AlertName(),
			Severity:    al.Severity(),
			Instance:    al.Instance(),
			Hostname:    al.Hostname(),
			Job:         al.Job(),
			GroupID:     gid,
			Labels:      al.Labels,
			Annotations: al.Annotations,
			StartsAt:    al.StartsAt,
			Description: al.Description(),
			Value:       al.Value(),
		}
		if a.mutes != nil {
			if m := a.mutes.Match(al); m != nil {
				view.Muted = true
				view.MuteID = m.ID
			}
		}
		active = append(active, view)
	}
	sort.Slice(active, func(i, j int) bool {
		if active[i].AlertName != active[j].AlertName {
			return active[i].AlertName < active[j].AlertName
		}
		return active[i].Instance < active[j].Instance
	})

	names := make([]string, 0, len(a.notifiers))
	for _, n := range a.notifiers {
		names = append(names, n.Name())
	}

	var windowAt *time.Time
	if a.started {
		t := a.windowAt
		windowAt = &t
	}
	muteActive := 0
	if a.mutes != nil {
		muteActive = a.mutes.CountActive()
	}

	return Snapshot{
		ActiveCount:  len(a.active),
		BufferCount:  len(a.buffer),
		WindowOpen:   a.started,
		WindowAt:     windowAt,
		MuteActive:   muteActive,
		Cooldown:     a.cooldown().String(),
		Cluster:      a.cfg.Notification.Cluster,
		Stats:        a.stats,
		Notifiers:    names,
		ActiveAlerts: active,
	}
}

func (a *Aggregator) History(limit int) []HistoryEvent {
	events, _ := a.HistoryPage(limit, 0)
	return events
}

func (a *Aggregator) HistoryPage(limit, offset int) ([]HistoryEvent, int) {
	if a.history == nil {
		return nil, 0
	}
	events, total, err := a.history.List(limit, offset)
	if err != nil {
		log.Printf("history: list error: %v", err)
		return nil, 0
	}
	return events, total
}

func (a *Aggregator) pushHistoryLocked(ev HistoryEvent) {
	if ev.Time.IsZero() {
		ev.Time = time.Now()
	}
	if a.history == nil {
		return
	}
	// Persist outside critical path delay: copy and write under unlock preferred,
	// but we are already locked; Append is fast enough for SQLite single writer.
	if err := a.history.Append(ev); err != nil {
		log.Printf("history: append error: %v", err)
	}
}

func historyDetail(msg alert.Message) string {
	title := strings.TrimSpace(msg.Title)
	body := strings.TrimSpace(msg.RawText)
	if title == "" {
		return body
	}
	if body == "" {
		return title
	}
	if strings.HasPrefix(body, title) {
		return body
	}
	return title + "\n\n" + body
}

// ApplyNotification updates runtime notification settings and rebuilds notifiers.
func (a *Aggregator) ApplyNotification(n config.NotificationConfig) []string {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.cfg.Notification = n
	a.renderer = template.NewRenderer(n.Cluster, n.MaxItems)
	a.notifiers = notifier.BuildNotifiers(a.cfg)
	names := make([]string, 0, len(a.notifiers))
	for _, ntf := range a.notifiers {
		names = append(names, ntf.Name())
	}
	return names
}

// ApplyAggregation updates runtime aggregation window settings.
func (a *Aggregator) ApplyAggregation(agg config.AggregationConfig) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if agg.WaitTime.Duration <= 0 {
		agg.WaitTime = config.Duration{Duration: 30 * time.Second}
	}
	if agg.MaxWait.Duration <= 0 {
		agg.MaxWait = config.Duration{Duration: 3 * agg.WaitTime.Duration}
	}
	if agg.ResolveWait.Duration <= 0 {
		agg.ResolveWait = config.Duration{Duration: 90 * time.Second}
	}
	a.cfg.Aggregation = agg
}

func (a *Aggregator) Ingest(alerts []alert.Alert) {
	a.mu.Lock()
	defer a.mu.Unlock()

	now := time.Now()
	a.purgeRuleStateLocked(now)
	a.stats.ReceivedTotal += int64(len(alerts))

	var (
		firing         []alert.Alert
		resolvedAlerts []alert.Alert
		newKeys        int
	)

	for _, al := range alerts {
		key := alertDedupeKey(al)
		if !al.IsFiring() {
			delete(a.active, key)
			resolvedAlerts = append(resolvedAlerts, al)
			continue
		}
		firing = append(firing, al)
		if _, existed := a.active[key]; !existed {
			newKeys++
		}
		a.active[key] = al
	}

	needFlush := false

	if len(resolvedAlerts) > 0 {
		log.Printf("aggregator: recv resolved=%d rules=%v", len(resolvedAlerts), summarizeRules(resolvedAlerts))
		// Queue all recoveries; per-group send_resolved is applied at flush time.
		a.pendingResolved = append(a.pendingResolved, resolvedAlerts...)
		needFlush = true
	}

	if len(firing) > 0 {
		log.Printf("aggregator: recv firing=%d new_keys=%d active_total=%d rules=%v",
			len(firing), newKeys, len(a.active), summarizeRules(firing))

		// 重复告警时间内、无新增对象的已发送告警不再进入聚合缓冲
		kept, dropped := a.filterCooldownFiringLocked(firing, now)
		if dropped > 0 {
			log.Printf("aggregator: DROP %d firing alert(s) within repeat cooldown (kept=%d)", dropped, len(kept))
		}
		if len(kept) > 0 {
			a.buffer = append(a.buffer, kept...)
			needFlush = true
		}
	}

	if !needFlush {
		if len(firing) == 0 && len(resolvedAlerts) == 0 {
			log.Printf("aggregator: nothing to process")
		}
		return
	}
	resolvedOnly := len(a.pendingResolved) > 0 && len(a.buffer) == 0
	a.scheduleFlushLocked(now, resolvedOnly)
}

// filterCooldownFiringLocked drops alerts whose rule was already notified and is
// still inside cooldown with no new targets. Returns kept alerts and drop count.
func (a *Aggregator) filterCooldownFiringLocked(firing []alert.Alert, now time.Time) ([]alert.Alert, int) {
	byRule := map[string][]alert.Alert{}
	order := make([]string, 0)
	for _, al := range firing {
		rk := ruleKeyOfAlert(al)
		if _, ok := byRule[rk]; !ok {
			order = append(order, rk)
		}
		byRule[rk] = append(byRule[rk], al)
	}

	kept := make([]alert.Alert, 0, len(firing))
	dropped := 0
	for _, rk := range order {
		als := byRule[rk]
		if a.ruleInCooldownLocked(rk, als, now) {
			dropped += len(als)
			log.Printf("aggregator: skip ingest rule=%s count=%d (within repeat cooldown, no new targets)", rk, len(als))
			continue
		}
		kept = append(kept, als...)
	}
	return kept, dropped
}

// ruleInCooldownLocked reports whether this rule's alerts should be ignored because
// we already notified recently and there is no new target/fingerprint.
func (a *Aggregator) ruleInCooldownLocked(rk string, als []alert.Alert, now time.Time) bool {
	sites := make([]string, 0, len(als))
	keys := make([]string, 0, len(als))
	for _, al := range als {
		if t := siteOf(al); t != "" {
			sites = appendUnique(sites, t)
		}
		keys = append(keys, alertDedupeKey(al))
	}

	if a.cdStore != nil {
		ctx, cancel := a.redisCtx()
		defer cancel()
		ok, err := a.cdStore.AllSitesInCooldown(ctx, rk, sites)
		if err != nil {
			log.Printf("aggregator: redis cooldown check failed rule=%s: %v (fallback memory)", rk, err)
		} else {
			return ok
		}
	}

	st := a.lastByRule[rk]
	if st == nil {
		return false
	}
	cd := a.cooldownOf(als, st)
	if cd <= 0 || now.Sub(st.sentAt) >= cd {
		return false
	}
	if !isSubset(sites, st.targets) {
		return false
	}
	for _, k := range keys {
		if _, ok := st.keys[k]; ok {
			continue
		}
		// 新 fingerprint：仅当其 site 已在已通知目标集合内时仍视为重复
		site := ""
		if al, ok := a.active[k]; ok {
			site = siteOf(al)
		}
		if site == "" || !containsString(st.targets, site) {
			return false
		}
	}
	return true
}

func (a *Aggregator) shouldIgnoreLocked(firing []alert.Alert, now time.Time) bool {
	// Deprecated path kept for tests; prefer filterCooldownFiringLocked.
	kept, _ := a.filterCooldownFiringLocked(firing, now)
	return len(kept) == 0 && len(firing) > 0
}

func (a *Aggregator) scheduleFlushLocked(now time.Time, resolvedOnly bool) {
	// Single fixed aggregation window (default 60s): once the window opens on the
	// first alert, collect everything that arrives during it, then flush once.
	// Later alerts in the same window do NOT reset the timer.
	if a.started {
		return
	}
	wait := a.cfg.Aggregation.WaitTime.Duration
	if wait <= 0 {
		wait = 60 * time.Second
	}
	// Prefer the first pending alert's group wait_time when configured.
	sample := a.buffer
	if len(sample) == 0 {
		sample = a.pendingResolved
	}
	if d := a.waitTimeOfGroup(groupIDOfAlerts(sample)); d > 0 {
		wait = d
	}
	a.started = true
	a.windowAt = now
	a.timer = time.AfterFunc(wait, a.flush)
	log.Printf("aggregator: window opened window=%s resolved_only=%v", wait, resolvedOnly)
}

func (a *Aggregator) flush() {
	a.mu.Lock()
	if a.timer != nil {
		a.timer.Stop()
		a.timer = nil
	}
	if a.maxTimer != nil {
		a.maxTimer.Stop()
		a.maxTimer = nil
	}
	a.started = false
	a.buffer = nil

	batch := make([]alert.Alert, 0, len(a.active))
	for _, al := range a.active {
		batch = append(batch, al)
	}
	resolvedBatch := dedupeAlerts(a.pendingResolved)
	a.pendingResolved = nil
	a.purgeRuleStateLocked(time.Now())
	a.mu.Unlock()

	// 1) Recovery notifications first (resolved webhooks; filtered per group).
	if len(resolvedBatch) > 0 {
		a.flushResolved(resolvedBatch)
	}

	if len(batch) == 0 {
		log.Printf("aggregator: flush skipped firing, no active alerts")
		return
	}

	batch = dedupeAlerts(batch)
	log.Printf("aggregator: flushing active=%d", len(batch))

	// Route by business group so each channel set gets its own aggregated messages
	// when multiple alertnames land in the same wait window.
	byGroup := map[string][]alert.Alert{}
	for _, al := range batch {
		gid := strings.TrimSpace(al.Labels["saa_group_id"])
		if gid == "" {
			gid = "_default"
		}
		byGroup[gid] = append(byGroup[gid], al)
	}
	gids := make([]string, 0, len(byGroup))
	for g := range byGroup {
		gids = append(gids, g)
	}
	sort.Strings(gids)

	for _, gid := range gids {
		a.emitFiringForGroup(gid, byGroup[gid])
	}
}

// emitFiringForGroup partitions a group's firing alerts into tag buckets and an
// untagged remainder, then emits notifications: tags merge by 标签分组 using the
// highest alert-rule severity, while untagged alerts keep per-alertname aggregation.
func (a *Aggregator) emitFiringForGroup(gid string, groupBatch []alert.Alert) {
	dispatchGID := gid
	if dispatchGID == "_default" {
		dispatchGID = groupIDOfAlerts(groupBatch)
	}

	var tags []model.Tag
	if a.tags != nil {
		tags = a.tags.MatchByGroup(dispatchGID)
	}

	tagBuckets := map[string][]alert.Alert{}
	tagByID := map[string]model.Tag{}
	untagged := make([]alert.Alert, 0, len(groupBatch))
	for _, al := range groupBatch {
		matched := matchTagsForAlert(al, tags)
		if len(matched) == 0 {
			untagged = append(untagged, al)
			continue
		}
		for _, t := range matched {
			tagBuckets[t.ID] = append(tagBuckets[t.ID], al)
			tagByID[t.ID] = t
		}
	}

	// Untagged: legacy per-alertname aggregation + digest.
	if len(untagged) > 0 {
		incidents := a.analyzer.Analyze(untagged)
		log.Printf("aggregator: group=%s untagged produced %d incident(s)", dispatchGID, len(incidents))
		eligible := a.filterEligibleIncidents(incidents)
		for _, inc := range collapseFiringIncidents(eligible) {
			a.emitIncident(inc, dispatchGID)
		}
	}

	// Tagged: one bucket per tag.
	tagIDs := make([]string, 0, len(tagBuckets))
	for id := range tagBuckets {
		tagIDs = append(tagIDs, id)
	}
	sort.Strings(tagIDs)

	for _, tid := range tagIDs {
		t := tagByID[tid]
		incidents := a.analyzer.Analyze(tagBuckets[tid])
		eligible := a.filterEligibleIncidents(incidents)
		if len(eligible) == 0 {
			continue
		}
		alertCount := 0
		for _, inc := range eligible {
			alertCount += len(inc.Alerts)
		}
		topSev := highestAlertSeverity(eligible)
		log.Printf("aggregator: tag=%q group=%s alerts=%d severity=%s", t.Name, dispatchGID, alertCount, topSev)
		// Always aggregate by 标签分组 so the notification carries one clear group context.
		a.emitIncident(mergeTagIncident(t, topSev, eligible), dispatchGID)
	}
}

// filterEligibleIncidents elevates severity, strips targets already in cooldown,
// and drops muted / fully-cooling incidents. Only *new* sites remain for notify.
func (a *Aggregator) filterEligibleIncidents(incidents []alert.Incident) []alert.Incident {
	var eligible []alert.Incident
	for i := range incidents {
		inc := incidents[i]
		inc.Severity = a.severity.Elevate(inc)
		inc.Resolved = false
		rk := ruleKeyOfIncident(inc)
		targets := targetsOfIncident(inc)

		if a.mutes != nil {
			if m := a.mutes.MatchIncident(inc.Alerts, firstNonEmpty(inc.Source, inc.Status, inc.Title)); m != nil {
				log.Printf("aggregator: MUTED firing rule=%s mute=%s reason=%q targets=%v", rk, m.ID, m.Reason, targets)
				a.mu.Lock()
				a.stats.MutedTotal++
				a.mu.Unlock()
				continue
			}
		}

		fresh, dropped, ok := a.trimCooldownFromIncident(inc)
		if !ok {
			log.Printf("aggregator: SUPPRESS firing rule=%s targets=%v (all in repeat cooldown)", rk, targets)
			a.mu.Lock()
			a.stats.SuppressedTotal++
			a.mu.Unlock()
			continue
		}
		if dropped > 0 {
			log.Printf("aggregator: delta-only rule=%s dropped_cooling=%d keep=%d targets=%v",
				rk, dropped, len(fresh.Alerts), sitesOfAlerts(fresh.Alerts))
		}
		eligible = append(eligible, fresh)
	}
	return eligible
}

// trimCooldownFromIncident keeps only alerts whose site has not been notified
// within the repeat-alert window. Already-sent targets are excluded so a new
// host triggers a notify of *just the new ones*, not a re-digest of the old set.
func (a *Aggregator) trimCooldownFromIncident(inc alert.Incident) (alert.Incident, int, bool) {
	if len(inc.Alerts) == 0 {
		return alert.Incident{}, 0, false
	}
	fresh := make([]alert.Alert, 0, len(inc.Alerts))
	dropped := 0
	for _, al := range inc.Alerts {
		ark := ruleKeyOfAlert(al)
		if a.siteInCooldown(ark, siteOf(al)) {
			dropped++
			continue
		}
		fresh = append(fresh, al)
	}
	if len(fresh) == 0 {
		return alert.Incident{}, dropped, false
	}
	if dropped == 0 {
		return inc, 0, true
	}

	rebuilt := a.analyzer.Analyze(fresh)
	if len(rebuilt) == 0 {
		return alert.Incident{}, dropped, false
	}
	if len(rebuilt) == 1 {
		out := rebuilt[0]
		out.TagName = inc.TagName
		out.Level = inc.Level
		out.Resolved = false
		out.Severity = a.severity.Elevate(out)
		if severityRank(inc.Severity) > severityRank(out.Severity) {
			out.Severity = inc.Severity
		}
		return out, dropped, true
	}

	// Tag-merged digests may still span multiple alertnames after stripping.
	out := inc
	out.Alerts = fresh
	out.Count = len(fresh)
	out.Anomalies = sitesOfAlerts(fresh)
	if len(out.Anomalies) == 0 {
		for _, al := range fresh {
			if t := affectedTarget(al); t != "" {
				out.Anomalies = appendUnique(out.Anomalies, t)
			}
		}
	}
	out.Hostname, out.Host = "", ""
	if len(out.Anomalies) == 1 {
		out.Hostname, out.Host = hostIdentity(fresh)
		if out.Host == "" {
			out.Host = out.Anomalies[0]
		}
	}
	out.Resolved = false
	return out, dropped, true
}

// siteInCooldown reports whether this rule+site was already notified and is still
// inside the repeat-alert TTL (Redis first, in-memory fallback).
func (a *Aggregator) siteInCooldown(rk, site string) bool {
	if a.cdStore != nil {
		ctx, cancel := a.redisCtx()
		defer cancel()
		if strings.TrimSpace(site) == "" {
			ok, err := a.cdStore.WasNotified(ctx, rk)
			if err != nil {
				log.Printf("aggregator: redis WasNotified failed rule=%s: %v", rk, err)
			} else {
				return ok
			}
		} else {
			ok, err := a.cdStore.InCooldown(ctx, rk, site)
			if err != nil {
				log.Printf("aggregator: redis InCooldown failed rule=%s site=%s: %v", rk, site, err)
			} else {
				return ok
			}
		}
	}

	a.mu.Lock()
	defer a.mu.Unlock()
	st := a.lastByRule[rk]
	if st == nil {
		return false
	}
	cd := st.cooldown
	if cd <= 0 {
		cd = a.cooldown()
	}
	if time.Since(st.sentAt) >= cd {
		return false
	}
	if strings.TrimSpace(site) == "" {
		return true
	}
	return containsString(st.targets, site)
}

// emitIncident renders and dispatches one firing incident, recording cooldown +
// history only when it is actually sent.
func (a *Aggregator) emitIncident(inc alert.Incident, dispatchGID string) {
	// Race-safe: drop any target that entered cooldown since filterEligible.
	var dropped int
	var ok bool
	inc, dropped, ok = a.trimCooldownFromIncident(inc)
	if !ok {
		log.Printf("aggregator: skip emit (all targets entered cooldown)")
		return
	}
	if dropped > 0 {
		log.Printf("aggregator: emit trimmed %d cooling target(s), keep=%d", dropped, len(inc.Alerts))
	}

	targets := sitesOfAlerts(inc.Alerts)
	if len(targets) == 0 {
		targets = targetsOfIncident(inc)
	}
	rk := ruleKeyOfIncident(inc)

	// Multi-instance guard: win a short Redis lock before send.
	if a.cdStore != nil {
		ctx, cancel := a.redisCtx()
		lockSite := strings.Join(targets, ",")
		won, err := a.cdStore.TryAcquireLock(ctx, rk, lockSite, 2*time.Minute)
		cancel()
		if err != nil {
			log.Printf("aggregator: redis notify lock failed rule=%s: %v", rk, err)
		} else if !won {
			log.Printf("aggregator: skip emit rule=%s (another instance holds notify lock)", rk)
			return
		} else {
			defer func() {
				ctx, cancel := a.redisCtx()
				defer cancel()
				a.cdStore.ReleaseLock(ctx, rk, lockSite)
			}()
		}
		// Re-trim after lock in case another instance just notified the same sites.
		inc, _, ok = a.trimCooldownFromIncident(inc)
		if !ok {
			log.Printf("aggregator: SUPPRESS firing rule=%s targets=%v (redis cooldown after lock)", rk, targets)
			a.mu.Lock()
			a.stats.SuppressedTotal++
			a.mu.Unlock()
			return
		}
		targets = sitesOfAlerts(inc.Alerts)
		if len(targets) == 0 {
			targets = targetsOfIncident(inc)
		}
	}

	log.Printf("aggregator: emit type=%s title=%s source=%s level=%s severity=%s count=%d targets=%v",
		inc.Type, inc.Title, inc.Source, inc.Level, inc.Severity, inc.Count, targets)

	msg := a.renderForGroup(inc, dispatchGID)
	log.Printf("aggregator: message:\n----------\n%s\n----------", msg.RawText)
	if a.dispatch(msg, dispatchGID) {
		a.markIncidentRulesNotified(inc)
		a.mu.Lock()
		a.stats.NotifiedTotal++
		a.pushHistoryLocked(HistoryEvent{
			Action:    "notified",
			AlertName: firstNonEmpty(inc.Source, inc.Title),
			Severity:  inc.Severity,
			Count:     inc.Count,
			Targets:   targets,
			Detail:    historyDetail(msg),
		})
		a.mu.Unlock()
	}
}

// matchTagsForAlert returns tags whose target set contains the alert
// (empty target set = match all targets in the group).
func matchTagsForAlert(al alert.Alert, tags []model.Tag) []model.Tag {
	tokens := al.TargetTokens()
	var out []model.Tag
	for _, t := range tags {
		if len(t.Targets) > 0 && !tokensIntersect(tokens, t.Targets) {
			continue
		}
		out = append(out, t)
	}
	return out
}

func tokensIntersect(tokens, targets []string) bool {
	if len(tokens) == 0 || len(targets) == 0 {
		return false
	}
	set := make(map[string]struct{}, len(targets))
	for _, t := range targets {
		set[strings.ToLower(strings.TrimSpace(t))] = struct{}{}
	}
	for _, tok := range tokens {
		if _, ok := set[strings.ToLower(strings.TrimSpace(tok))]; ok {
			return true
		}
	}
	return false
}

// highestAlertSeverity returns the most severe severity among incidents/alerts
// (critical > warning > info), taken from alert rule labels.
func highestAlertSeverity(incidents []alert.Incident) string {
	best := "info"
	bestRank := severityRank(best)
	for _, inc := range incidents {
		cands := []string{inc.Severity}
		for _, al := range inc.Alerts {
			cands = append(cands, al.Severity())
		}
		for _, s := range cands {
			if r := severityRank(s); r > bestRank {
				bestRank = r
				best = strings.ToLower(strings.TrimSpace(s))
			}
		}
	}
	return best
}

// mergeTagIncident collapses a tag group's incidents into one digest carrying the
// highest alert-rule severity, rule names, and the 标签分组 name.
func mergeTagIncident(t model.Tag, severity string, incidents []alert.Incident) alert.Incident {
	all := make([]alert.Alert, 0)
	names := make([]string, 0, len(incidents))
	for _, inc := range incidents {
		all = append(all, inc.Alerts...)
		names = appendUnique(names, firstNonEmpty(inc.Source, inc.Title))
	}
	sort.Strings(names)
	sev := strings.ToLower(strings.TrimSpace(severity))
	if sev == "" {
		sev = "warning"
	}
	title := "标签分组: " + t.Name
	// 把标签分组写入每条告警 labels，便于事件标签 / 屏蔽匹配展示
	for i := range all {
		if all[i].Labels == nil {
			all[i].Labels = map[string]string{}
		} else {
			cp := make(map[string]string, len(all[i].Labels)+2)
			for k, v := range all[i].Labels {
				cp[k] = v
			}
			all[i].Labels = cp
		}
		all[i].Labels["taggroup"] = t.Name
		all[i].Labels["saa_tag"] = t.Name
	}
	return alert.Incident{
		Type:      alert.IncidentRule,
		Title:     title,
		Source:    title,
		TagName:   t.Name,
		Severity:  sev,
		Anomalies: names,
		Count:     len(all),
		Alerts:    all,
		Resolved:  false,
	}
}

// collapseFiringIncidents merges multiple alertname incidents from the same wait
// window into one digest notification (mirrors recovery digest behaviour).
func collapseFiringIncidents(incidents []alert.Incident) []alert.Incident {
	if len(incidents) <= 1 {
		return incidents
	}
	all := make([]alert.Alert, 0)
	names := make([]string, 0, len(incidents))
	sev := "info"
	for _, inc := range incidents {
		all = append(all, inc.Alerts...)
		names = appendUnique(names, firstNonEmpty(inc.Source, inc.Title))
		if severityRank(inc.Severity) > severityRank(sev) {
			sev = inc.Severity
		}
	}
	sort.Strings(names)
	log.Printf("aggregator: FIRING digest rules=%d alerts=%d names=%v", len(names), len(all), names)
	return []alert.Incident{{
		Type:      alert.IncidentRule,
		Title:     "多条告警触发",
		Source:    "多条告警触发",
		Severity:  sev,
		Anomalies: names,
		Count:     len(all),
		Alerts:    all,
		Resolved:  false,
	}}
}

func sitesOfAlerts(alerts []alert.Alert) []string {
	out := make([]string, 0, len(alerts))
	for _, al := range alerts {
		if t := siteOf(al); t != "" {
			out = appendUnique(out, t)
		}
	}
	sort.Strings(out)
	return out
}

// markIncidentRulesNotified records cooldown state for every alertname in the message.
func (a *Aggregator) markIncidentRulesNotified(inc alert.Incident) {
	byRule := map[string][]alert.Alert{}
	for _, al := range inc.Alerts {
		rk := ruleKeyOfAlert(al)
		byRule[rk] = append(byRule[rk], al)
	}
	keys := make([]string, 0, len(byRule))
	for rk := range byRule {
		keys = append(keys, rk)
	}
	sort.Strings(keys)
	for _, rk := range keys {
		als := byRule[rk]
		targets := sitesOfAlerts(als)
		a.mu.Lock()
		st := a.lastByRule[rk]
		a.mu.Unlock()
		cd := a.cooldownOf(als, st)
		sub := alert.Incident{Alerts: als, Source: strings.TrimPrefix(rk, "rule:")}
		a.markRuleNotified(rk, sub, targets, cd)
	}
}

func (a *Aggregator) flushResolved(resolved []alert.Alert) {
	// Only notify recovery for rules we previously alerted on.
	byRule := map[string][]alert.Alert{}
	var eligible []alert.Alert
	for _, al := range resolved {
		rk := ruleKeyOfAlert(al)
		notified := false
		if a.cdStore != nil {
			ctx, cancel := a.redisCtx()
			ok, err := a.cdStore.WasNotified(ctx, rk)
			cancel()
			if err != nil {
				log.Printf("aggregator: redis WasNotified failed rule=%s: %v", rk, err)
			} else {
				notified = ok
			}
		}
		if !notified {
			a.mu.Lock()
			_, notified = a.lastByRule[rk]
			a.mu.Unlock()
		}
		if !notified {
			log.Printf("aggregator: skip recovery for %s (never notified firing)", rk)
			continue
		}
		byRule[rk] = append(byRule[rk], al)
		eligible = append(eligible, al)
	}
	if len(eligible) == 0 {
		return
	}

	// Route by business group so each channel set gets one (aggregated) recovery.
	byGroup := map[string][]alert.Alert{}
	for _, al := range eligible {
		gid := strings.TrimSpace(al.Labels["saa_group_id"])
		if gid == "" {
			gid = "_default"
		}
		byGroup[gid] = append(byGroup[gid], al)
	}
	gids := make([]string, 0, len(byGroup))
	for g := range byGroup {
		gids = append(gids, g)
	}
	sort.Strings(gids)

	for _, gid := range gids {
		batch := byGroup[gid]
		dispatchGID := gid
		if dispatchGID == "_default" {
			dispatchGID = groupIDOfAlerts(batch)
		}
		if !a.sendResolvedForGroup(dispatchGID) {
			log.Printf("aggregator: skip recovery group=%s (send_resolved=false)", dispatchGID)
			continue
		}

		var tags []model.Tag
		if a.tags != nil {
			tags = a.tags.MatchByGroup(dispatchGID)
		}
		tagBuckets := map[string][]alert.Alert{}
		tagByID := map[string]model.Tag{}
		untagged := make([]alert.Alert, 0, len(batch))
		for _, al := range batch {
			matched := matchTagsForAlert(al, tags)
			if len(matched) == 0 {
				untagged = append(untagged, al)
				continue
			}
			for _, tg := range matched {
				tagBuckets[tg.ID] = append(tagBuckets[tg.ID], al)
				tagByID[tg.ID] = tg
			}
		}

		var toSend []alert.Incident
		if len(untagged) > 0 {
			incidents := a.analyzer.Analyze(untagged)
			for i := range incidents {
				incidents[i].Resolved = true
				incidents[i].Severity = a.severity.Elevate(incidents[i])
			}
			if len(incidents) <= 1 {
				toSend = append(toSend, incidents...)
			} else {
				all := make([]alert.Alert, 0)
				names := make([]string, 0, len(incidents))
				sev := "info"
				for _, inc := range incidents {
					all = append(all, inc.Alerts...)
					names = appendUnique(names, firstNonEmpty(inc.Source, inc.Title))
					if severityRank(inc.Severity) > severityRank(sev) {
						sev = inc.Severity
					}
				}
				sort.Strings(names)
				toSend = append(toSend, alert.Incident{
					Type: alert.IncidentRule, Title: "多条告警已恢复", Source: "多条告警已恢复",
					Severity: sev, Anomalies: names, Count: len(all), Alerts: all, Resolved: true,
				})
			}
		}
		tagIDs := make([]string, 0, len(tagBuckets))
		for id := range tagBuckets {
			tagIDs = append(tagIDs, id)
		}
		sort.Strings(tagIDs)
		for _, tid := range tagIDs {
			tg := tagByID[tid]
			incidents := a.analyzer.Analyze(tagBuckets[tid])
			if len(incidents) == 0 {
				continue
			}
			for i := range incidents {
				incidents[i].Resolved = true
			}
			merged := mergeTagIncident(tg, highestAlertSeverity(incidents), incidents)
			merged.Resolved = true
			toSend = append(toSend, merged)
		}

		for _, inc := range toSend {
			targets := targetsOfIncident(inc)
			if len(targets) == 0 {
				targets = append([]string(nil), inc.Anomalies...)
			}
			log.Printf("aggregator: RECOVERY source=%s tag=%q count=%d targets=%v",
				inc.Source, inc.TagName, inc.Count, targets)

			if a.mutes != nil {
				if m := a.mutes.MatchIncident(inc.Alerts, firstNonEmpty(inc.Source, inc.Status, inc.Title)); m != nil {
					log.Printf("aggregator: MUTED recovery mute=%s", m.ID)
					a.clearRecoveredOverlap(byRule, batch)
					continue
				}
			}

			msg := a.renderForGroup(inc, dispatchGID)
			log.Printf("aggregator: recovery message:\n----------\n%s\n----------", msg.RawText)
			if a.dispatch(msg, dispatchGID) {
				a.clearRecoveredOverlap(byRule, batch)
				a.mu.Lock()
				a.stats.RecoveredTotal++
				a.pushHistoryLocked(HistoryEvent{
					Action:    "recovered",
					AlertName: firstNonEmpty(inc.Source, inc.Title),
					Severity:  inc.Severity,
					Count:     inc.Count,
					Targets:   targets,
					Detail:    historyDetail(msg),
					Resolved:  true,
				})
				a.mu.Unlock()
			}
		}
	}
}

func (a *Aggregator) clearRecoveredOverlap(byRule map[string][]alert.Alert, batch []alert.Alert) {
	inBatch := map[string]struct{}{}
	for _, al := range batch {
		inBatch[alertDedupeKey(al)] = struct{}{}
	}
	for rk, rb := range byRule {
		overlap := make([]alert.Alert, 0)
		for _, al := range rb {
			if _, ok := inBatch[alertDedupeKey(al)]; ok {
				overlap = append(overlap, al)
			}
		}
		if len(overlap) == 0 {
			continue
		}
		targets := make([]string, 0, len(overlap))
		for _, al := range overlap {
			if t := siteOf(al); t != "" {
				targets = appendUnique(targets, t)
			}
		}
		a.clearRecoveredTargets(rk, overlap, targets)
	}
}

func severityRank(s string) int {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "critical", "disaster", "error":
		return 3
	case "warning", "warn":
		return 2
	case "info", "information":
		return 1
	default:
		return 0
	}
}

func (a *Aggregator) clearRecoveredTargets(rk string, batch []alert.Alert, targets []string) {
	if a.cdStore != nil {
		ctx, cancel := a.redisCtx()
		if err := a.cdStore.ClearSites(ctx, rk, targets); err != nil {
			log.Printf("aggregator: redis ClearSites failed rule=%s: %v", rk, err)
		}
		cancel()
	}

	a.mu.Lock()
	defer a.mu.Unlock()
	st := a.lastByRule[rk]
	if st == nil {
		return
	}
	// Remove recovered alert keys.
	for _, al := range batch {
		delete(st.keys, alertDedupeKey(al))
	}
	// Remove recovered targets from cooldown set.
	remain := make([]string, 0, len(st.targets))
	remove := map[string]bool{}
	for _, t := range targets {
		remove[t] = true
	}
	for _, t := range st.targets {
		if !remove[t] {
			remain = append(remain, t)
		}
	}
	st.targets = remain
	if len(st.targets) == 0 && len(st.keys) == 0 {
		delete(a.lastByRule, rk)
		log.Printf("aggregator: cleared rule state %s after full recovery", rk)
	} else {
		log.Printf("aggregator: partial recovery rule=%s remain_targets=%v", rk, st.targets)
	}
}

func (a *Aggregator) shouldSuppressIncident(rk string, targets []string, cooldown time.Duration) bool {
	if a.cdStore != nil {
		ctx, cancel := a.redisCtx()
		defer cancel()
		ok, err := a.cdStore.AllSitesInCooldown(ctx, rk, targets)
		if err != nil {
			log.Printf("aggregator: redis suppress check failed rule=%s: %v (fallback memory)", rk, err)
		} else {
			return ok
		}
	}

	a.mu.Lock()
	defer a.mu.Unlock()
	st := a.lastByRule[rk]
	if st == nil {
		return false
	}
	if time.Since(st.sentAt) >= cooldown {
		return false
	}
	return isSubset(targets, st.targets)
}

func (a *Aggregator) markRuleNotified(rk string, inc alert.Incident, targets []string, cd time.Duration) {
	if a.cdStore != nil {
		ctx, cancel := a.redisCtx()
		if err := a.cdStore.MarkNotified(ctx, rk, targets, cd); err != nil {
			log.Printf("aggregator: redis MarkNotified failed rule=%s: %v", rk, err)
		} else {
			log.Printf("aggregator: redis cooldown set rule=%s targets=%v ttl=%s", rk, targets, cd)
		}
		cancel()
	}

	a.mu.Lock()
	defer a.mu.Unlock()
	now := time.Now()
	st := a.lastByRule[rk]
	if st == nil {
		st = &ruleState{keys: make(map[string]time.Time)}
		a.lastByRule[rk] = st
	}
	st.sentAt = now
	st.cooldown = cd
	st.targets = unionStrings(st.targets, targets)
	sort.Strings(st.targets)
	for _, al := range inc.Alerts {
		st.keys[alertDedupeKey(al)] = now
	}
	log.Printf("aggregator: notify committed rule=%s targets=%v cooldown=%s", rk, st.targets, cd)
}

func (a *Aggregator) dispatch(msg alert.Message, groupID string) bool {
	ns := a.notifiersFor(groupID)

	if len(ns) == 0 {
		// 无有效通道时不算发送成功，避免通知历史出现虚假「已通知」
		log.Printf("aggregator: no notifiers enabled (group=%s), skip notify (not recorded as notified)", groupID)
		return false
	}
	ok := true
	for _, n := range ns {
		log.Printf("aggregator: sending via %s (group=%s) ...", n.Name(), groupID)
		if err := n.Send(msg); err != nil {
			log.Printf("notifier %s FAILED: %v", n.Name(), err)
			ok = false
		} else {
			log.Printf("notifier %s OK", n.Name())
		}
	}
	return ok
}

func (a *Aggregator) notifiersFor(groupID string) []notifier.Notifier {
	a.mu.Lock()
	defer a.mu.Unlock()
	if groupID != "" && a.groups != nil {
		if g, ok := a.groups.Get(groupID); ok {
			ns := notifier.BuildFromChannels(g.Channels, a.cfg.Notification.Retry)
			if len(ns) > 0 {
				return ns
			}
		}
	}
	return append([]notifier.Notifier(nil), a.notifiers...)
}

func groupIDOfAlerts(alerts []alert.Alert) string {
	for _, al := range alerts {
		if g := strings.TrimSpace(al.Labels["saa_group_id"]); g != "" {
			return g
		}
	}
	return ""
}

func (a *Aggregator) FlushNow() {
	a.mu.Lock()
	if a.timer != nil {
		a.timer.Stop()
		a.timer = nil
	}
	if a.maxTimer != nil {
		a.maxTimer.Stop()
		a.maxTimer = nil
	}
	a.started = false
	a.mu.Unlock()
	a.flush()
}

func (a *Aggregator) cooldown() time.Duration {
	d := a.cfg.Notification.Cooldown.Duration
	if d <= 0 {
		return 2 * time.Hour
	}
	return d
}

// cooldownOf prefers alert label saa_cooldown, then stored ruleState cooldown,
// then the alert's business-group cooldown, then global.
func (a *Aggregator) cooldownOf(alerts []alert.Alert, st *ruleState) time.Duration {
	for _, al := range alerts {
		if s := strings.TrimSpace(al.Labels["saa_cooldown"]); s != "" {
			if d, err := time.ParseDuration(s); err == nil && d > 0 {
				return d
			}
		}
	}
	if st != nil && st.cooldown > 0 {
		return st.cooldown
	}
	if d := a.cooldownOfGroup(groupIDOfAlerts(alerts)); d > 0 {
		return d
	}
	return a.cooldown()
}

func (a *Aggregator) groupByID(groupID string) (model.Group, bool) {
	if a.groups == nil {
		return model.Group{}, false
	}
	gid := strings.TrimSpace(groupID)
	if gid == "" || gid == "_default" {
		return model.Group{}, false
	}
	return a.groups.Get(gid)
}

func (a *Aggregator) cooldownOfGroup(groupID string) time.Duration {
	g, ok := a.groupByID(groupID)
	if !ok {
		return 0
	}
	s := strings.TrimSpace(g.Cooldown)
	if s == "" {
		return 0
	}
	d, err := time.ParseDuration(s)
	if err != nil || d <= 0 {
		return 0
	}
	return d
}

func (a *Aggregator) waitTimeOfGroup(groupID string) time.Duration {
	g, ok := a.groupByID(groupID)
	if !ok {
		return 0
	}
	s := strings.TrimSpace(g.WaitTime)
	if s == "" {
		return 0
	}
	d, err := time.ParseDuration(s)
	if err != nil || d <= 0 {
		return 0
	}
	return d
}

func (a *Aggregator) maxItemsOfGroup(groupID string) int {
	g, ok := a.groupByID(groupID)
	if ok && g.MaxItems > 0 {
		return g.MaxItems
	}
	n := a.cfg.Notification.MaxItems
	if n <= 0 {
		return 10
	}
	return n
}

func (a *Aggregator) sendResolvedForGroup(groupID string) bool {
	g, ok := a.groupByID(groupID)
	if ok && g.SendResolved != nil {
		return *g.SendResolved
	}
	return a.cfg.Notification.SendResolved
}

func (a *Aggregator) renderForGroup(inc alert.Incident, groupID string) alert.Message {
	return template.NewRenderer(a.cfg.Notification.Cluster, a.maxItemsOfGroup(groupID)).Render(inc)
}

func (a *Aggregator) purgeRuleStateLocked(now time.Time) {
	for k, st := range a.lastByRule {
		cd := st.cooldown
		if cd <= 0 {
			cd = a.cooldown()
		}
		if now.Sub(st.sentAt) >= cd {
			delete(a.lastByRule, k)
		}
	}
}

func ruleKeyOfAlert(a alert.Alert) string {
	name := a.AlertName()
	if name == "" {
		name = "_unknown"
	}
	return "rule:" + name
}

func ruleKeyOfIncident(inc alert.Incident) string {
	if inc.Source != "" {
		return "rule:" + inc.Source
	}
	if inc.Status != "" {
		return "rule:" + inc.Status
	}
	return "rule:" + inc.Title
}

func targetsOfIncident(inc alert.Incident) []string {
	if len(inc.Anomalies) > 0 {
		return append([]string(nil), inc.Anomalies...)
	}
	if len(inc.Domains) > 0 {
		return append([]string(nil), inc.Domains...)
	}
	out := make([]string, 0, 2)
	if inc.Hostname != "" {
		out = append(out, inc.Hostname)
	}
	if inc.Host != "" && inc.Host != inc.Hostname {
		out = append(out, inc.Host)
	}
	return out
}

func summarizeRules(alerts []alert.Alert) []string {
	set := map[string]struct{}{}
	out := make([]string, 0)
	for _, a := range alerts {
		k := ruleKeyOfAlert(a)
		if _, ok := set[k]; ok {
			continue
		}
		set[k] = struct{}{}
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func appendUniqueMany(list []string, items ...string) []string {
	for _, item := range items {
		if item == "" {
			continue
		}
		found := false
		for _, v := range list {
			if v == item {
				found = true
				break
			}
		}
		if !found {
			list = append(list, item)
		}
	}
	return list
}

func dedupeAlerts(alerts []alert.Alert) []alert.Alert {
	seen := make(map[string]alert.Alert, len(alerts))
	order := make([]string, 0, len(alerts))
	for _, a := range alerts {
		key := alertDedupeKey(a)
		if _, ok := seen[key]; !ok {
			order = append(order, key)
		}
		seen[key] = a
	}
	out := make([]alert.Alert, 0, len(order))
	for _, k := range order {
		out = append(out, seen[k])
	}
	return out
}

func alertDedupeKey(a alert.Alert) string {
	if a.Fingerprint != "" {
		return "fp:" + a.Fingerprint
	}
	return strings.Join([]string{
		a.AlertName(),
		a.Instance(),
		a.Hostname(),
		a.Job(),
		a.Labels["target"],
		a.Labels["url"],
	}, "|")
}

func siteOf(a alert.Alert) string {
	// Cooldown identity prefers stable instance/probe URL so later hostname
	// enrichment does not look like a "new" target and re-notify.
	if inst := a.Instance(); inst != "" {
		if tok := alert.CanonicalTargetToken(inst); tok != "" {
			return tok
		}
	}
	for _, key := range []string{"target", "url", "domain"} {
		if v := a.Labels[key]; v != "" {
			if tok := alert.CanonicalTargetToken(v); tok != "" {
				return tok
			}
		}
	}
	if key := a.MachineKey(); key != "" {
		return key
	}
	return affectedTarget(a)
}

func isSubset(child, parent []string) bool {
	if len(child) == 0 {
		return true
	}
	set := make(map[string]struct{}, len(parent))
	for _, p := range parent {
		set[p] = struct{}{}
	}
	for _, c := range child {
		if _, ok := set[c]; !ok {
			return false
		}
	}
	return true
}

func containsString(list []string, v string) bool {
	for _, x := range list {
		if x == v {
			return true
		}
	}
	return false
}

func unionStrings(a, b []string) []string {
	set := make(map[string]struct{}, len(a)+len(b))
	out := make([]string, 0, len(a)+len(b))
	for _, xs := range [][]string{a, b} {
		for _, x := range xs {
			if x == "" {
				continue
			}
			if _, ok := set[x]; ok {
				continue
			}
			set[x] = struct{}{}
			out = append(out, x)
		}
	}
	return out
}
