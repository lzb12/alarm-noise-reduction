package redisx

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"
)

// CooldownStore deduplicates notifications in Redis.
//
// Key layout:
//
//	saa:cd:{ruleKey}           HASH  field=siteToken value=unixSent
//	                           TTL  = repeat-alert / cooldown duration
//
// Before notify: if HEXISTS(site) → skip (still cooling down).
// After successful notify: HSET site + EXPIRE ttl (refresh window).
// On recovery for a site: HDEL; empty hash is removed.
type CooldownStore struct {
	c *Client
}

func NewCooldownStore(c *Client) *CooldownStore {
	return &CooldownStore{c: c}
}

func (s *CooldownStore) hashKey(ruleKey string) string {
	ruleKey = strings.TrimSpace(ruleKey)
	if ruleKey == "" {
		ruleKey = "rule:_unknown"
	}
	return s.c.Key("cd", ruleKey)
}

// InCooldown reports whether this rule+site was notified and the key has not expired.
func (s *CooldownStore) InCooldown(ctx context.Context, ruleKey, site string) (bool, error) {
	if s == nil || s.c == nil {
		return false, nil
	}
	site = strings.TrimSpace(site)
	if site == "" {
		return false, nil
	}
	n, err := s.c.rdb.HExists(ctx, s.hashKey(ruleKey), site).Result()
	if err != nil {
		return false, err
	}
	return n, nil
}

// AllSitesInCooldown is true when every non-empty site is still cooling down.
func (s *CooldownStore) AllSitesInCooldown(ctx context.Context, ruleKey string, sites []string) (bool, error) {
	if s == nil || s.c == nil {
		return false, nil
	}
	clean := make([]string, 0, len(sites))
	for _, site := range sites {
		site = strings.TrimSpace(site)
		if site != "" {
			clean = append(clean, site)
		}
	}
	if len(clean) == 0 {
		// no stable site identity — treat as cooling if the rule hash exists
		n, err := s.c.rdb.Exists(ctx, s.hashKey(ruleKey)).Result()
		return n > 0, err
	}
	for _, site := range clean {
		ok, err := s.InCooldown(ctx, ruleKey, site)
		if err != nil {
			return false, err
		}
		if !ok {
			return false, nil
		}
	}
	return true, nil
}

// MarkNotified records sites after a successful send and sets/refreshes TTL = cooldown.
func (s *CooldownStore) MarkNotified(ctx context.Context, ruleKey string, sites []string, ttl time.Duration) error {
	if s == nil || s.c == nil {
		return fmt.Errorf("redis cooldown store unavailable")
	}
	if ttl <= 0 {
		ttl = 2 * time.Hour
	}
	key := s.hashKey(ruleKey)
	now := strconv.FormatInt(time.Now().Unix(), 10)
	fields := make(map[string]interface{})
	for _, site := range sites {
		site = strings.TrimSpace(site)
		if site == "" {
			continue
		}
		fields[site] = now
	}
	if len(fields) == 0 {
		// still plant a sentinel so "was notified" works for target-less alerts
		fields["_"] = now
	}
	pipe := s.c.rdb.TxPipeline()
	pipe.HSet(ctx, key, fields)
	pipe.Expire(ctx, key, ttl)
	_, err := pipe.Exec(ctx)
	return err
}

// ClearSites removes recovered targets from the cooldown hash.
func (s *CooldownStore) ClearSites(ctx context.Context, ruleKey string, sites []string) error {
	if s == nil || s.c == nil {
		return nil
	}
	fields := make([]string, 0, len(sites))
	for _, site := range sites {
		site = strings.TrimSpace(site)
		if site != "" {
			fields = append(fields, site)
		}
	}
	if len(fields) == 0 {
		return nil
	}
	key := s.hashKey(ruleKey)
	if err := s.c.rdb.HDel(ctx, key, fields...).Err(); err != nil {
		return err
	}
	n, err := s.c.rdb.HLen(ctx, key).Result()
	if err != nil {
		return err
	}
	if n == 0 {
		return s.c.rdb.Del(ctx, key).Err()
	}
	return nil
}

// WasNotified reports whether this rule still has any cooling-down site (for recovery gating).
func (s *CooldownStore) WasNotified(ctx context.Context, ruleKey string) (bool, error) {
	if s == nil || s.c == nil {
		return false, nil
	}
	n, err := s.c.rdb.Exists(ctx, s.hashKey(ruleKey)).Result()
	return n > 0, err
}

// TryAcquireLock sets a short-lived notify lock to avoid multi-instance double send.
// Returns true if this instance won the lock.
func (s *CooldownStore) TryAcquireLock(ctx context.Context, ruleKey, site string, ttl time.Duration) (bool, error) {
	if s == nil || s.c == nil {
		return true, nil
	}
	if ttl <= 0 {
		ttl = 2 * time.Minute
	}
	site = strings.TrimSpace(site)
	if site == "" {
		site = "_"
	}
	return s.c.rdb.SetNX(ctx, s.c.Key("lock", "notify", ruleKey, site), "1", ttl).Result()
}

func (s *CooldownStore) ReleaseLock(ctx context.Context, ruleKey, site string) {
	if s == nil || s.c == nil {
		return
	}
	site = strings.TrimSpace(site)
	if site == "" {
		site = "_"
	}
	_ = s.c.rdb.Del(ctx, s.c.Key("lock", "notify", ruleKey, site)).Err()
}
