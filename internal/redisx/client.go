// Package redisx wraps go-redis with project key prefix helpers.
package redisx

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/redis/go-redis/v9"

	"smart-alert-aggregator/internal/config"
)

// Client is the shared Redis accessor used by auth sessions and notify cooldown.
type Client struct {
	rdb    *redis.Client
	prefix string
}

// New dials Redis and pings once. Redis is required when cfg.Enabled.
func New(cfg config.RedisConfig) (*Client, error) {
	if !cfg.Enabled {
		return nil, fmt.Errorf("redis is disabled")
	}
	addr := strings.TrimSpace(cfg.Addr)
	if addr == "" {
		addr = "127.0.0.1:6379"
	}
	prefix := strings.TrimSpace(cfg.KeyPrefix)
	if prefix == "" {
		prefix = "saa:"
	}
	if !strings.HasSuffix(prefix, ":") {
		prefix += ":"
	}

	rdb := redis.NewClient(&redis.Options{
		Addr:         addr,
		Password:     cfg.Password,
		DB:           cfg.DB,
		DialTimeout:  3 * time.Second,
		ReadTimeout:  2 * time.Second,
		WriteTimeout: 2 * time.Second,
		PoolSize:     20,
		MinIdleConns: 2,
	})
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if err := rdb.Ping(ctx).Err(); err != nil {
		_ = rdb.Close()
		return nil, fmt.Errorf("redis ping %s: %w", addr, err)
	}
	return &Client{rdb: rdb, prefix: prefix}, nil
}

// NewFromRedis builds a Client around an existing go-redis client (tests).
func NewFromRedis(rdb *redis.Client, prefix string) *Client {
	if prefix == "" {
		prefix = "saa:"
	}
	if !strings.HasSuffix(prefix, ":") {
		prefix += ":"
	}
	return &Client{rdb: rdb, prefix: prefix}
}

func (c *Client) RDB() *redis.Client {
	if c == nil {
		return nil
	}
	return c.rdb
}

func (c *Client) Prefix() string {
	if c == nil {
		return "saa:"
	}
	return c.prefix
}

// Key joins prefix with parts: Key("session", tok) => saa:session:{tok}
func (c *Client) Key(parts ...string) string {
	clean := make([]string, 0, len(parts))
	for _, p := range parts {
		p = strings.Trim(strings.TrimSpace(p), ":")
		if p != "" {
			clean = append(clean, p)
		}
	}
	return c.Prefix() + strings.Join(clean, ":")
}

func (c *Client) Close() error {
	if c == nil || c.rdb == nil {
		return nil
	}
	return c.rdb.Close()
}

func (c *Client) Ping(ctx context.Context) error {
	if c == nil || c.rdb == nil {
		return fmt.Errorf("redis not configured")
	}
	return c.rdb.Ping(ctx).Err()
}
