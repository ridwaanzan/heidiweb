package handlers

import (
	"encoding/json"
	"fmt"
	"html/template"
	"io/fs"
	"net/url"
	"strings"
	"time"

	"database-manager/internal/i18n"
	"database-manager/internal/models"

	"github.com/gin-gonic/gin"
)

// TemplateFuncs returns the custom helper functions available in all .tmpl templates.
func TemplateFuncs() template.FuncMap {
	return template.FuncMap{
		"formatBytes": func(b int64) string {
			if b <= 0 {
				return "0 B"
			}
			const unit = 1024
			if b < unit {
				return fmt.Sprintf("%d B", b)
			}
			div, exp := int64(unit), 0
			for n := b / unit; n >= unit; n /= unit {
				div *= unit
				exp++
			}
			return fmt.Sprintf("%.1f %ciB", float64(b)/float64(div), "KMGTPE"[exp])
		},
		"json": func(v any) string {
			b, err := json.Marshal(v)
			if err != nil {
				return "{}"
			}
			return string(b)
		},
		"prettyJSON": func(v any) string {
			b, err := json.MarshalIndent(v, "", "  ")
			if err != nil {
				return "{}"
			}
			return string(b)
		},
		"buildPKJSON": func(pks []string, rowMap map[string]string) string {
			if len(pks) == 0 || len(rowMap) == 0 {
				return "{}"
			}
			m := make(map[string]string, len(pks))
			for _, pk := range pks {
				m[pk] = rowMap[pk]
			}
			b, err := json.Marshal(m)
			if err != nil {
				return "{}"
			}
			return string(b)
		},
		"truncate": func(s string, max int) string {
			if max <= 0 || len(s) <= max {
				return s
			}
			return s[:max] + "..."
		},
		"add": func(a, b int) int { return a + b },
		"sub": func(a, b int) int { return a - b },
		"mul": func(a, b int) int { return a * b },
		"seq": func(start, end int) []int {
			if end < start {
				return nil
			}
			out := make([]int, 0, end-start+1)
			for i := start; i <= end; i++ {
				out = append(out, i)
			}
			return out
		},
		"dict": func(values ...any) map[string]any {
			m := make(map[string]any, len(values)/2)
			for i := 0; i+1 < len(values); i += 2 {
				if k, ok := values[i].(string); ok {
					m[k] = values[i+1]
				}
			}
			return m
		},
		"contains": func(slice []string, item string) bool {
			for _, s := range slice {
				if s == item {
					return true
				}
			}
			return false
		},
		"hasRole": func(roles []models.Role, roleID string) bool {
			for _, r := range roles {
				if r.ID == roleID || r.Slug == roleID {
					return true
				}
			}
			return false
		},
		"hasPerm": func(perms []models.Permission, permID string) bool {
			for _, p := range perms {
				if p.ID == permID || p.Code == permID {
					return true
				}
			}
			return false
		},
		"formatTime": func(t time.Time) string {
			if t.IsZero() {
				return "-"
			}
			return t.Format("2006-01-02 15:04:05")
		},
		"formatTimePtr": func(t *time.Time) string {
			if t == nil || t.IsZero() {
				return "-"
			}
			return t.Format("2006-01-02 15:04:05")
		},
		"statusBadgeClass": func(status models.UserStatus) string {
			switch status {
			case models.StatusActive:
				return "bg-emerald-500/20 text-emerald-300 border-emerald-500/40"
			case models.StatusPending:
				return "bg-amber-500/20 text-amber-300 border-amber-500/40"
			case models.StatusSuspended:
				return "bg-rose-500/20 text-rose-300 border-rose-500/40"
			case models.StatusRejected:
				return "bg-slate-700 text-slate-400 border-slate-600"
			default:
				return "bg-slate-800 text-slate-300 border-slate-700"
			}
		},
		"urlQuery": func(s string) string {
			return url.QueryEscape(s)
		},
		"safeHTML": func(s string) template.HTML {
			return template.HTML(s)
		},
		"defaultStr": func(val, fallback string) string {
			if strings.TrimSpace(val) == "" {
				return fallback
			}
			return val
		},
		"defaultInt": func(val, fallback int) int {
			if val == 0 {
				return fallback
			}
			return val
		},
		"dbLabel": func(dt models.DatabaseType) string {
			return dt.Label()
		},
		"dbBadgeClass": func(dt models.DatabaseType) string {
			switch dt {
			case models.DBPostgres:
				return "bg-sky-500/15 text-sky-300 border-sky-500/30"
			case models.DBMySQL, models.DBMariaDB:
				return "bg-amber-500/15 text-amber-300 border-amber-500/30"
			case models.DBOracle:
				return "bg-rose-500/15 text-rose-300 border-rose-500/30"
			case models.DBSQLite:
				return "bg-emerald-500/15 text-emerald-300 border-emerald-500/30"
			case models.DBMongoDB:
				return "bg-purple-500/15 text-purple-300 border-purple-500/30"
			default:
				return "bg-slate-500/15 text-slate-300 border-slate-500/30"
			}
		},
		"colorDotClass": func(color string) string {
			switch color {
			case "blue":
				return "bg-sky-400"
			case "amber":
				return "bg-amber-400"
			case "rose":
				return "bg-rose-400"
			case "purple":
				return "bg-purple-400"
			case "slate":
				return "bg-slate-400"
			default:
				return "bg-emerald-400"
			}
		},
		"t": func(args ...any) string {
			if len(args) == 0 {
				return ""
			}
			if len(args) >= 2 {
				langStr, isLang := args[0].(string)
				if isLang && (i18n.IsSupported(langStr) || langStr == "") {
					keyStr := fmt.Sprintf("%v", args[1])
					return i18n.T(langStr, keyStr, args[2:]...)
				}
			}
			keyStr := fmt.Sprintf("%v", args[0])
			return i18n.T(i18n.DefaultLang, keyStr, args[1:]...)
		},
		"supportedLangs": func() []i18n.Language {
			return i18n.SupportedLanguages
		},
		"langName": func(code string) string {
			return i18n.GetLanguageName(code)
		},
		"langFlag": func(code string) string {
			return i18n.GetLanguageFlag(code)
		},
	}
}

// RenderHTML wraps c.HTML to ensure language and context metadata are automatically injected.
func RenderHTML(c *gin.Context, code int, name string, obj gin.H) {
	if obj == nil {
		obj = gin.H{}
	}
	lang := i18n.GetLang(c)
	obj["Lang"] = lang
	obj["CurrentLang"] = lang
	obj["CurrentLangName"] = i18n.GetLanguageName(lang)
	obj["CurrentLangFlag"] = i18n.GetLanguageFlag(lang)
	obj["Languages"] = i18n.SupportedLanguages
	c.HTML(code, name, obj)
}

// LoadTemplates parses all .tmpl files from the embedded filesystem.
func LoadTemplates(webFS fs.FS) (*template.Template, error) {
	tmpl := template.New("").Funcs(TemplateFuncs())
	patterns := []string{
		"templates/layouts/*.tmpl",
		"templates/pages/*.tmpl",
		"templates/partials/*.tmpl",
		"templates/components/*.tmpl",
	}
	for _, pattern := range patterns {
		matches, err := fs.Glob(webFS, pattern)
		if err != nil {
			return nil, err
		}
		if len(matches) > 0 {
			if _, err := tmpl.ParseFS(webFS, pattern); err != nil {
				return nil, fmt.Errorf("parse templates %s: %w", pattern, err)
			}
		}
	}
	return tmpl, nil
}
