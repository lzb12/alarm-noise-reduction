// Package target discovers monitored hosts and blackbox domains from
// Prometheus datasources so they can be selected and tagged in the UI.
package target

import (
	"log"
	"smart-alert-aggregator/internal/model"
	"sort"
	"strings"

	"smart-alert-aggregator/internal/alert"
	"smart-alert-aggregator/internal/datasource"
)

// Kind classifies a discovered target.
const (
	KindHost   = "host"
	KindDomain = "domain"
)

// Target is one discovered monitoring object.
type Target struct {
	Token      string `json:"token"`      // canonical identity token used for tag matching
	Kind       string `json:"kind"`       // host | domain
	Display    string `json:"display"`    // human-friendly value (instance / url)
	Instance   string `json:"instance"`   // raw instance label
	Job        string `json:"job"`        // Prometheus job label
	Datasource string `json:"datasource"` // source name that reported it
}

// SourceLister supplies enabled datasources (with credentials) for a group.
// Implemented by service.DatasourceService.
type SourceLister interface {
	ListFullByGroup(groupID string) []model.Datasource
}

// Discoverer enumerates targets from datasources scoped to a business group.
type Discoverer struct {
	ds SourceLister
}

func New(ds SourceLister) *Discoverer {
	return &Discoverer{ds: ds}
}

// hostQuery lists node/exporter up series (excluding blackbox probe jobs).
const hostQuery = `up`

// domainQuery lists blackbox probe targets.
const domainQuery = `probe_success`

// Discover returns hosts + domains found across the group's enabled datasources.
func (d *Discoverer) Discover(groupID string) ([]Target, error) {
	if d == nil || d.ds == nil {
		return nil, nil
	}
	sources := d.ds.ListFullByGroup(groupID)
	byToken := map[string]Target{}
	order := make([]string, 0)

	remember := func(t Target) {
		if t.Token == "" {
			return
		}
		if _, ok := byToken[t.Token]; ok {
			return
		}
		byToken[t.Token] = t
		order = append(order, t.Token)
	}

	for _, src := range sources {
		// Hosts: `up` series, excluding blackbox/probe jobs (those are domains).
		if samples, err := datasource.NewClient(src).InstantQuery(hostQuery, nil); err != nil {
			log.Printf("target: host discovery via %s failed: %v", src.Name, err)
		} else {
			for _, sm := range samples {
				inst := strings.TrimSpace(sm.Metric["instance"])
				job := strings.TrimSpace(sm.Metric["job"])
				if inst == "" {
					continue
				}
				if isBlackboxJob(job) || alert.IsProbeTargetValue(inst) {
					continue
				}
				remember(Target{
					Token:      alert.CanonicalTargetToken(inst),
					Kind:       KindHost,
					Display:    inst,
					Instance:   inst,
					Job:        job,
					Datasource: src.Name,
				})
			}
		}

		// Domains: blackbox probe targets.
		if samples, err := datasource.NewClient(src).InstantQuery(domainQuery, nil); err != nil {
			log.Printf("target: domain discovery via %s failed: %v", src.Name, err)
		} else {
			for _, sm := range samples {
				inst := strings.TrimSpace(sm.Metric["instance"])
				job := strings.TrimSpace(sm.Metric["job"])
				if inst == "" {
					continue
				}
				remember(Target{
					Token:      alert.CanonicalTargetToken(inst),
					Kind:       KindDomain,
					Display:    alert.NormalizeProbeTarget(inst),
					Instance:   inst,
					Job:        job,
					Datasource: src.Name,
				})
			}
		}
	}

	out := make([]Target, 0, len(order))
	for _, tok := range order {
		out = append(out, byToken[tok])
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Kind != out[j].Kind {
			return out[i].Kind < out[j].Kind // domain before host
		}
		return out[i].Display < out[j].Display
	})
	return out, nil
}

func isBlackboxJob(job string) bool {
	job = strings.ToLower(job)
	return strings.Contains(job, "blackbox") || strings.Contains(job, "probe")
}
