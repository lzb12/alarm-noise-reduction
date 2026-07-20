package auth

import (
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
)

const (
	CtxUser  = "auth_user"
	CtxPerms = "auth_perms"
)

func bearerToken(c *gin.Context) string {
	h := c.GetHeader("Authorization")
	if h == "" {
		return ""
	}
	const prefix = "Bearer "
	if strings.HasPrefix(h, prefix) {
		return strings.TrimSpace(h[len(prefix):])
	}
	return ""
}

// Middleware authenticates Bearer tokens and injects user/perms.
func (s *Store) Middleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		token := bearerToken(c)
		if token == "" {
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "未登录"})
			return
		}
		user, perms, err := s.ResolveSession(token)
		if err != nil {
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": err.Error()})
			return
		}
		c.Set(CtxUser, user)
		c.Set(CtxPerms, perms)
		c.Next()
	}
}

// RequirePerm ensures the current user has one of the listed permissions.
func RequirePerm(keys ...string) gin.HandlerFunc {
	return func(c *gin.Context) {
		raw, ok := c.Get(CtxPerms)
		if !ok {
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "未登录"})
			return
		}
		perms, _ := raw.([]string)
		for _, need := range keys {
			if HasPerm(perms, need) {
				c.Next()
				return
			}
		}
		c.AbortWithStatusJSON(http.StatusForbidden, gin.H{"error": "权限不足"})
	}
}

func CurrentUser(c *gin.Context) (PublicUser, bool) {
	raw, ok := c.Get(CtxUser)
	if !ok {
		return PublicUser{}, false
	}
	u, ok := raw.(PublicUser)
	return u, ok
}

func CurrentPerms(c *gin.Context) []string {
	raw, ok := c.Get(CtxPerms)
	if !ok {
		return nil
	}
	perms, _ := raw.([]string)
	return perms
}

func CurrentToken(c *gin.Context) string {
	return bearerToken(c)
}
