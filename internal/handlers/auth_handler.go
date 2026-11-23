package handlers

import (
	"net/http"
	"strings"
	"time"

	"database-manager/internal/middleware"
	"database-manager/internal/services"

	"github.com/gin-gonic/gin"
)

type AuthHandler struct {
	authSvc *services.AuthService
	rbacSvc *services.RBACService
}

func NewAuthHandler(authSvc *services.AuthService, rbacSvc *services.RBACService) *AuthHandler {
	return &AuthHandler{
		authSvc: authSvc,
		rbacSvc: rbacSvc,
	}
}

// LoginPage renders the login form or redirects to / if already logged in.
func (h *AuthHandler) LoginPage(c *gin.Context) {
	if token, err := c.Cookie(middleware.SessionCookieName); err == nil && token != "" {
		if u, _, err := h.authSvc.ValidateSession(token); err == nil && u != nil {
			c.Redirect(http.StatusFound, "/")
			return
		}
	}

	RenderHTML(c, http.StatusOK, "login.tmpl", gin.H{
		"Title":   "Masuk — HeidiWeb Database Manager",
		"Error":   c.Query("error"),
		"Message": c.Query("msg"),
	})
}

// Login verifies user credentials and creates a persistent session cookie.
func (h *AuthHandler) Login(c *gin.Context) {
	username := strings.TrimSpace(c.PostForm("username"))
	password := c.PostForm("password")

	if username == "" || password == "" {
		RenderHTML(c, http.StatusBadRequest, "login.tmpl", gin.H{
			"Title": "Masuk — HeidiWeb Database Manager",
			"Error": "Username/Email dan kata sandi wajib diisi",
		})
		return
	}

	user, err := h.authSvc.Authenticate(username, password)
	if err != nil {
		RenderHTML(c, http.StatusUnauthorized, "login.tmpl", gin.H{
			"Title": "Masuk — HeidiWeb Database Manager",
			"Error": err.Error(),
		})
		return
	}

	rawToken, _, err := h.authSvc.CreateSession(user.ID, c.ClientIP(), c.Request.UserAgent(), 24*time.Hour)
	if err != nil {
		RenderHTML(c, http.StatusInternalServerError, "login.tmpl", gin.H{
			"Title": "Masuk — HeidiWeb Database Manager",
			"Error": "Gagal membuat sesi: " + err.Error(),
		})
		return
	}

	isHTTPS := c.Request.TLS != nil || c.GetHeader("X-Forwarded-Proto") == "https"
	c.SetSameSite(http.SameSiteLaxMode)
	c.SetCookie(middleware.SessionCookieName, rawToken, int((24 * time.Hour).Seconds()), "/", "", isHTTPS, true)

	_ = h.rbacSvc.LogAudit(user.ID, user.Username, c.ClientIP(), c.Request.UserAgent(), "AUTH_LOGIN", "user", user.ID, map[string]string{"method": "password"}, "SUCCESS", 0)

	if c.GetHeader("HX-Request") == "true" {
		c.Header("HX-Redirect", "/")
		c.Status(http.StatusOK)
		return
	}
	c.Redirect(http.StatusFound, "/")
}

// Logout terminates the current session and clears the cookie.
func (h *AuthHandler) Logout(c *gin.Context) {
	if token, err := c.Cookie(middleware.SessionCookieName); err == nil && token != "" {
		_ = h.authSvc.RevokeSession(token)
	}

	isHTTPS := c.Request.TLS != nil || c.GetHeader("X-Forwarded-Proto") == "https"
	c.SetSameSite(http.SameSiteLaxMode)
	c.SetCookie(middleware.SessionCookieName, "", -1, "/", "", isHTTPS, true)

	c.Redirect(http.StatusFound, "/login?msg=Anda+telah+berhasil+keluar.")
}
