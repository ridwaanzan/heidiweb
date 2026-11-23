package i18n

import (
	"fmt"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
)

const (
	CookieName  = "dbm_lang"
	DefaultLang = "id"
)

type Language struct {
	Code string `json:"code"`
	Name string `json:"name"`
	Flag string `json:"flag"`
}

var SupportedLanguages = []Language{
	{Code: "en", Name: "English", Flag: "🇬🇧"},
	{Code: "id", Name: "Bahasa Indonesia", Flag: "🇮🇩"},
	{Code: "pt", Name: "Português", Flag: "🇵🇹"},
	{Code: "nl", Name: "Nederlands", Flag: "🇳🇱"},
	{Code: "ru", Name: "Русский", Flag: "🇷🇺"},
}

// IsSupported checks if a language code is supported.
func IsSupported(code string) bool {
	code = strings.ToLower(strings.TrimSpace(code))
	for _, l := range SupportedLanguages {
		if l.Code == code {
			return true
		}
	}
	return false
}

// NormalizeCode normalizes language code or returns DefaultLang.
func NormalizeCode(code string) string {
	code = strings.ToLower(strings.TrimSpace(code))
	if IsSupported(code) {
		return code
	}
	return DefaultLang
}

// GetLanguageName returns the display name for a code.
func GetLanguageName(code string) string {
	code = NormalizeCode(code)
	for _, l := range SupportedLanguages {
		if l.Code == code {
			return l.Name
		}
	}
	return "Bahasa Indonesia"
}

// GetLanguageFlag returns the emoji flag for a code.
func GetLanguageFlag(code string) string {
	code = NormalizeCode(code)
	for _, l := range SupportedLanguages {
		if l.Code == code {
			return l.Flag
		}
	}
	return "🇮🇩"
}

// GetLang resolves the active language from query, cookie, or header.
func GetLang(c *gin.Context) string {
	if c == nil {
		return DefaultLang
	}

	// 1. Check query parameter ?lang=...
	if qLang := c.Query("lang"); qLang != "" && IsSupported(qLang) {
		SetLangCookie(c, qLang)
		return qLang
	}

	// 2. Check Cookie
	if cookie, err := c.Cookie(CookieName); err == nil && IsSupported(cookie) {
		return cookie
	}

	// 3. Check Accept-Language Header
	if al := c.GetHeader("Accept-Language"); al != "" {
		al = strings.ToLower(al)
		if strings.HasPrefix(al, "en") {
			return "en"
		} else if strings.HasPrefix(al, "pt") {
			return "pt"
		} else if strings.HasPrefix(al, "nl") {
			return "nl"
		} else if strings.HasPrefix(al, "ru") {
			return "ru"
		} else if strings.HasPrefix(al, "id") {
			return "id"
		}
	}

	return DefaultLang
}

// SetLangCookie persists the language selection in a cookie.
func SetLangCookie(c *gin.Context, lang string) {
	lang = NormalizeCode(lang)
	isHTTPS := c.Request != nil && (c.Request.TLS != nil || c.GetHeader("X-Forwarded-Proto") == "https")
	c.SetSameSite(http.SameSiteLaxMode)
	c.SetCookie(CookieName, lang, 365*24*3600, "/", "", isHTTPS, false)
}

// Middleware injects "lang" into gin.Context and handles language switching.
func Middleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		lang := GetLang(c)
		c.Set("lang", lang)
		c.Next()
	}
}

// SetLanguageHandler handles /set-lang route.
func SetLanguageHandler(c *gin.Context) {
	lang := c.DefaultQuery("lang", c.PostForm("lang"))
	if lang == "" || !IsSupported(lang) {
		lang = DefaultLang
	}
	SetLangCookie(c, lang)

	ref := c.DefaultQuery("ref", c.GetHeader("Referer"))
	if ref == "" || strings.Contains(ref, "/set-lang") {
		ref = "/"
	}
	c.Redirect(http.StatusFound, ref)
}

// T translates a key into the given language with optional format args.
func T(lang, key string, args ...any) string {
	lang = NormalizeCode(lang)

	dict, ok := messages[lang]
	if !ok {
		dict = messages[DefaultLang]
	}

	val, found := dict[key]
	if !found {
		// Fallback to English, then Indonesian, then key
		if fbDict, ok := messages["en"]; ok {
			if fbVal, ok := fbDict[key]; ok {
				val = fbVal
				found = true
			}
		}
		if !found {
			if idDict, ok := messages["id"]; ok {
				if idVal, ok := idDict[key]; ok {
					val = idVal
					found = true
				}
			}
		}
		if !found {
			val = key
		}
	}

	if len(args) > 0 {
		return fmt.Sprintf(val, args...)
	}
	return val
}
