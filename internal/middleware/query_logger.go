package middleware

import "github.com/gin-gonic/gin"

// QueryLoggerTrigger adds an HX-Trigger header on HTMX requests inside a workspace so the bottom SQL Log panel refreshes automatically.
func QueryLoggerTrigger() gin.HandlerFunc {
	return func(c *gin.Context) {
		if c.GetHeader("HX-Request") == "true" && c.Request.URL.Path != "" {
			c.Header("HX-Trigger", "sqlLogUpdated")
		}
		c.Next()
	}
}
