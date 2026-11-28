package middleware

import (
	"crypto/subtle"
	"net/http"
	"strings"

	"github.com/KiRy6A/Prices_drop_prediction/internal/domain"
	"github.com/KiRy6A/Prices_drop_prediction/internal/security"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

const (
	ContextUserIDKey   = "auth_user_id"
	ContextUserRoleKey = "auth_user_role"
)

// RequireAuth validates the Bearer JWT and injects the authenticated user ID and role.
func RequireAuth(jwtMgr *security.TokenManager) gin.HandlerFunc {
	return func(c *gin.Context) {
		authHeader := c.GetHeader("Authorization")
		if authHeader == "" {
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "missing authorization header"})
			return
		}
		parts := strings.SplitN(authHeader, " ", 2)
		if len(parts) != 2 || !strings.EqualFold(parts[0], "Bearer") || strings.TrimSpace(parts[1]) == "" {
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "invalid authorization header"})
			return
		}

		claims, err := jwtMgr.ParseAccessToken(strings.TrimSpace(parts[1]))
		if err != nil {
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "invalid or expired token"})
			return
		}
		userID, err := uuid.Parse(claims.Subject)
		if err != nil {
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "invalid token subject"})
			return
		}

		c.Set(ContextUserIDKey, userID)
		c.Set(ContextUserRoleKey, claims.Role)
		c.Next()
	}
}

// RequireInternalAPIKey protects internal endpoints (e.g., Python ML ingestion) using constant-time key comparison.
func RequireInternalAPIKey(expectedKey string) gin.HandlerFunc {
	return func(c *gin.Context) {
		if expectedKey == "" {
			c.AbortWithStatusJSON(http.StatusServiceUnavailable, gin.H{"error": "internal api key is not configured"})
			return
		}
		provided := c.GetHeader("X-Internal-API-Key")
		if len(provided) != len(expectedKey) || subtle.ConstantTimeCompare([]byte(provided), []byte(expectedKey)) != 1 {
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "invalid internal api key"})
			return
		}
		c.Next()
	}
}

// GetUserID extracts the authenticated user UUID from the Gin context.
func GetUserID(c *gin.Context) (uuid.UUID, bool) {
	val, ok := c.Get(ContextUserIDKey)
	if !ok {
		return uuid.Nil, false
	}
	id, ok := val.(uuid.UUID)
	return id, ok && id != uuid.Nil
}

// GetUserRole extracts the authenticated user role from the Gin context.
func GetUserRole(c *gin.Context) domain.UserRole {
	val, ok := c.Get(ContextUserRoleKey)
	if !ok {
		return ""
	}
	role, _ := val.(domain.UserRole)
	return role
}
