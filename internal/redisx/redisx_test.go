package redisx

import (
	"context"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"
)

func testClient(t *testing.T) (*Client, *miniredis.Miniredis) {
	t.Helper()
	mr, err := miniredis.Run()
	if err != nil {
		t.Fatal(err)
	}
	rdb := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	t.Cleanup(func() {
		_ = rdb.Close()
		mr.Close()
	})
	return NewFromRedis(rdb, "saa:"), mr
}

func TestSessionStoreTTL(t *testing.T) {
	c, mr := testClient(t)
	s := NewSessionStore(c, time.Hour)
	ctx := context.Background()

	if err := s.Create(ctx, "tok-1", "user-1"); err != nil {
		t.Fatal(err)
	}
	p, err := s.Get(ctx, "tok-1")
	if err != nil || p.UserID != "user-1" {
		t.Fatalf("get: %+v err=%v", p, err)
	}
	if mr.TTL(c.Key("session", "tok-1")) <= 0 {
		t.Fatal("session key should have TTL")
	}

	s.DeleteUserSessions(ctx, "user-1")
	if _, err := s.Get(ctx, "tok-1"); err == nil {
		t.Fatal("expected session revoked")
	}
}

func TestCooldownStoreDedupe(t *testing.T) {
	c, mr := testClient(t)
	cd := NewCooldownStore(c)
	ctx := context.Background()
	rk := "rule:DiskLatency"
	site := "172.16.91.61:9100"

	ok, err := cd.InCooldown(ctx, rk, site)
	if err != nil || ok {
		t.Fatalf("want not in cooldown, ok=%v err=%v", ok, err)
	}

	if err := cd.MarkNotified(ctx, rk, []string{site}, time.Hour); err != nil {
		t.Fatal(err)
	}
	ok, err = cd.InCooldown(ctx, rk, site)
	if err != nil || !ok {
		t.Fatalf("want in cooldown, ok=%v err=%v", ok, err)
	}
	all, err := cd.AllSitesInCooldown(ctx, rk, []string{site})
	if err != nil || !all {
		t.Fatalf("want all in cooldown")
	}
	// new site not cooling
	all, err = cd.AllSitesInCooldown(ctx, rk, []string{site, "172.16.91.62:9100"})
	if err != nil || all {
		t.Fatalf("new site must break cooldown gate")
	}
	if mr.TTL(c.Key("cd", rk)) <= 0 {
		t.Fatal("cooldown hash should have TTL")
	}

	if err := cd.ClearSites(ctx, rk, []string{site}); err != nil {
		t.Fatal(err)
	}
	was, err := cd.WasNotified(ctx, rk)
	if err != nil || was {
		t.Fatalf("after clear expect empty, was=%v err=%v", was, err)
	}
}

func TestNotifyLock(t *testing.T) {
	c, _ := testClient(t)
	cd := NewCooldownStore(c)
	ctx := context.Background()
	won, err := cd.TryAcquireLock(ctx, "rule:X", "a", time.Minute)
	if err != nil || !won {
		t.Fatalf("first lock should win")
	}
	won2, err := cd.TryAcquireLock(ctx, "rule:X", "a", time.Minute)
	if err != nil || won2 {
		t.Fatalf("second lock should fail")
	}
	cd.ReleaseLock(ctx, "rule:X", "a")
	won3, err := cd.TryAcquireLock(ctx, "rule:X", "a", time.Minute)
	if err != nil || !won3 {
		t.Fatalf("after release should win")
	}
}
