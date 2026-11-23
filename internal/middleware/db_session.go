package middleware

import (
	"net/http"

	"database-manager/internal/services"

	"github.com/gin-gonic/gin"
)

const ContextSessionKey = "active_db_session"

// RequireDBSession ensures the requested connection (:connID) is connected and stores it in Gin context.
func RequireDBSession(pool *services.PoolManager) gin.HandlerFunc {
	return func(c *gin.Context) {
		connID := c.Param("connID")
		if connID == "" {
			c.AbortWithStatusJSON(http.StatusBadRequest, gin.H{"error": "missing connection ID"})
			return
		}
		sess, err := pool.GetSession(c.Request.Context(), connID)
		if err != nil {
			if c.GetHeader("HX-Request") == "true" {
				c.Data(http.StatusBadGateway, "text/html; charset=utf-8",
					[]byte(`<div class="p-4 m-4 rounded-lg bg-rose-950/80 border border-rose-700 text-rose-200 text-sm"><strong>Connection Error:</strong> `+err.Error()+`</div>`))
				c.Abort()
				return
			}
			c.Redirect(http.StatusFound, "/?error="+err.Error())
			c.Abort()
			return
		}
		c.Set(ContextSessionKey, sess)
		c.Next()
	}
}

// GetActiveSession retrieves the *services.ActiveSession from the Gin context.
func GetActiveSession(c *gin.Context) *services.ActiveSession {
	if v, ok := c.Get(ContextSessionKey); ok {
		if sess, ok := v.(*services.ActiveSession); ok {
			return sess
		}
	}
	return nil
}
