package middleware

import (
	"net/http"
	"strings"

	"database-manager/internal/models"
	"database-manager/internal/services"

	"github.com/gin-gonic/gin"
)

const SessionCookieName = "dbm_session"

// AuthMiddleware validates user session from cookie for all protected routes.
func AuthMiddleware(authSvc *services.AuthService) gin.HandlerFunc {
	return func(c *gin.Context) {
		c.Header("X-Content-Type-Options", "nosniff")
		c.Header("X-Frame-Options", "SAMEORIGIN")

		path := c.Request.URL.Path

		// Public endpoints that do not require authentication
		if path == "/login" || path == "/healthz" || strings.HasPrefix(path, "/static/") {
			c.Next()
			return
		}

		rawToken, err := c.Cookie(SessionCookieName)
		if err != nil || strings.TrimSpace(rawToken) == "" {
			handleUnauthenticated(c)
			return
		}

		user, sess, err := authSvc.ValidateSession(rawToken)
		if err != nil || user == nil {
			isHTTPS := c.Request.TLS != nil || c.GetHeader("X-Forwarded-Proto") == "https"
			c.SetSameSite(http.SameSiteLaxMode)
			c.SetCookie(SessionCookieName, "", -1, "/", "", isHTTPS, true)
			handleUnauthenticated(c)
			return
		}

		// Inject current user and session into gin.Context
		c.Set("currentUser", user)
		c.Set("currentSession", sess)

		c.Next()
	}
}

func handleUnauthenticated(c *gin.Context) {
	if c.GetHeader("HX-Request") == "true" {
		c.Header("HX-Redirect", "/login")
		c.AbortWithStatus(http.StatusUnauthorized)
		return
	}
	c.Redirect(http.StatusFound, "/login")
	c.Abort()
}

// GetCurrentUser returns the authenticated user from the gin.Context or nil.
func GetCurrentUser(c *gin.Context) *models.User {
	val, exists := c.Get("currentUser")
	if !exists || val == nil {
		return nil
	}
	u, ok := val.(*models.User)
	if !ok {
		return nil
	}
	return u
}

// RequireAdmin verifies that the current user is a superadmin or possesses one of the required permissions.
func RequireAdmin(rbacSvc *services.RBACService, requiredPerm ...string) gin.HandlerFunc {
	return func(c *gin.Context) {
		user := GetCurrentUser(c)
		if user == nil {
			handleUnauthenticated(c)
			return
		}

		if user.IsSuperAdmin {
			c.Next()
			return
		}

		for _, perm := range requiredPerm {
			if rbacSvc.CheckPermission(user, perm) {
				c.Next()
				return
			}
		}

		if c.GetHeader("HX-Request") == "true" {
			c.Header("HX-Reswap", "none")
			c.String(http.StatusForbidden, "Akses ditolak: Anda tidak memiliki izin untuk tindakan ini.")
			c.Abort()
			return
		}

		c.Redirect(http.StatusFound, "/?error=Akses+ditolak:+Hanya+SuperAdmin+atau+administrator+yang+dapat+mengakses+menu+ini.")
		c.Abort()
	}
}
