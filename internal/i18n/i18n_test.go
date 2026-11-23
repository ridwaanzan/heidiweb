package i18n_test

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"database-manager/internal/i18n"
	"github.com/gin-gonic/gin"
)

func TestI18nLanguagesAndTranslations(t *testing.T) {
	gin.SetMode(gin.TestMode)

	// Verify all 5 required languages exist
	expected := []string{"en", "id", "pt", "nl", "ru"}
	for _, code := range expected {
		if !i18n.IsSupported(code) {
			t.Errorf("expected language '%s' to be supported", code)
		}
	}

	// Test T() helper with all languages
	tests := []struct {
		lang     string
		key      string
		expected string
	}{
		{"en", "brand.name", "HeidiWeb"},
		{"en", "common.save", "Save"},
		{"id", "common.save", "Simpan"},
		{"pt", "common.save", "Salvar"},
		{"nl", "common.save", "Opslaan"},
		{"ru", "common.save", "Сохранить"},
		{"ru", "common.login", "Войти"},
		{"pt", "common.login", "Entrar"},
		{"nl", "common.login", "Inloggen"},
	}

	for _, tc := range tests {
		got := i18n.T(tc.lang, tc.key)
		if got != tc.expected {
			t.Errorf("T(%s, %s) = '%s', expected '%s'", tc.lang, tc.key, got, tc.expected)
		}
	}

	// Test fallback for invalid lang
	fallback := i18n.T("invalid_code", "common.save")
	if fallback == "" {
		t.Errorf("expected fallback translation for invalid code")
	}

	// Test format arguments
	formatted := i18n.T("en", "modal_conn.edit_title", "MyPostgres")
	if formatted != "Edit Connection: MyPostgres" {
		t.Errorf("unexpected formatted string: %s", formatted)
	}
}

func TestSetLanguageHandler(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(i18n.Middleware())
	r.GET("/set-lang", i18n.SetLanguageHandler)

	// Test switching to Portuguese
	req := httptest.NewRequest(http.MethodGet, "/set-lang?lang=pt", nil)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	if w.Code != http.StatusFound {
		t.Fatalf("expected 302 redirect, got %d", w.Code)
	}

	cookies := w.Result().Cookies()
	var foundCookie *http.Cookie
	for _, c := range cookies {
		if c.Name == i18n.CookieName {
			foundCookie = c
			break
		}
	}

	if foundCookie == nil || foundCookie.Value != "pt" {
		t.Fatalf("expected cookie dbm_lang=pt, got %+v", foundCookie)
	}
}
