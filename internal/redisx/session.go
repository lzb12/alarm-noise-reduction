package redisx

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

// SessionPayload is stored under saa:session:{token}.
type SessionPayload struct {
	UserID    string    `json:"user_id"`
	CreatedAt time.Time `json:"created_at"`
}

// SessionStore persists bearer tokens in Redis with TTL (default 8h).
type SessionStore struct {
	c   *Client
	ttl time.Duration
}

func NewSessionStore(c *Client, ttl time.Duration) *SessionStore {
	if ttl <= 0 {
		ttl = 8 * time.Hour
	}
	return &SessionStore{c: c, ttl: ttl}
}

func (s *SessionStore) TTL() time.Duration { return s.ttl }

func (s *SessionStore) Create(ctx context.Context, token, userID string) error {
	if s == nil || s.c == nil {
		return fmt.Errorf("redis session store unavailable")
	}
	token = strings.TrimSpace(token)
	userID = strings.TrimSpace(userID)
	if token == "" || userID == "" {
		return fmt.Errorf("empty token or user")
	}
	payload, _ := json.Marshal(SessionPayload{UserID: userID, CreatedAt: time.Now()})
	pipe := s.c.rdb.TxPipeline()
	pipe.Set(ctx, s.c.Key("session", token), payload, s.ttl)
	pipe.SAdd(ctx, s.c.Key("user_sessions", userID), token)
	pipe.Expire(ctx, s.c.Key("user_sessions", userID), s.ttl*2) // index outlives one session
	_, err := pipe.Exec(ctx)
	return err
}

func (s *SessionStore) Get(ctx context.Context, token string) (SessionPayload, error) {
	if s == nil || s.c == nil {
		return SessionPayload{}, fmt.Errorf("redis session store unavailable")
	}
	token = strings.TrimSpace(token)
	if token == "" {
		return SessionPayload{}, fmt.Errorf("empty token")
	}
	raw, err := s.c.rdb.Get(ctx, s.c.Key("session", token)).Bytes()
	if err != nil {
		return SessionPayload{}, fmt.Errorf("未登录或会话已过期")
	}
	var p SessionPayload
	if err := json.Unmarshal(raw, &p); err != nil || p.UserID == "" {
		return SessionPayload{}, fmt.Errorf("未登录或会话已过期")
	}
	// sliding renewal optional — keep fixed TTL from create for predictability
	return p, nil
}

func (s *SessionStore) Delete(ctx context.Context, token string) {
	if s == nil || s.c == nil || strings.TrimSpace(token) == "" {
		return
	}
	key := s.c.Key("session", token)
	raw, err := s.c.rdb.Get(ctx, key).Bytes()
	_ = s.c.rdb.Del(ctx, key).Err()
	if err == nil {
		var p SessionPayload
		if json.Unmarshal(raw, &p) == nil && p.UserID != "" {
			_ = s.c.rdb.SRem(ctx, s.c.Key("user_sessions", p.UserID), token).Err()
		}
	}
}

// DeleteUserSessions revokes every token for a user (password change / disable / delete).
func (s *SessionStore) DeleteUserSessions(ctx context.Context, userID string) {
	if s == nil || s.c == nil || strings.TrimSpace(userID) == "" {
		return
	}
	idx := s.c.Key("user_sessions", userID)
	tokens, err := s.c.rdb.SMembers(ctx, idx).Result()
	if err != nil {
		return
	}
	if len(tokens) > 0 {
		keys := make([]string, 0, len(tokens))
		for _, t := range tokens {
			keys = append(keys, s.c.Key("session", t))
		}
		_ = s.c.rdb.Del(ctx, keys...).Err()
	}
	_ = s.c.rdb.Del(ctx, idx).Err()
}
