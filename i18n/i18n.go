// Package i18n provides an English-source-key translation engine (gettext style)
// with system language resolution and thread-safe runtime language switching.
package i18n

import (
	"fmt"
	"maps"
	"strings"
	"sync/atomic"
	"time"
)

const (
	// System follows the OS language preferences.
	System  = "system"
	English = "en"
	Chinese = "zh-CN"
)

// LanguageOption describes a selectable UI language in its own autonym.
type LanguageOption struct {
	Code string
	Name string
}

// Languages lists the supported UI languages.
var Languages = []LanguageOption{
	{Code: English, Name: "English"},
	{Code: Chinese, Name: "简体中文"},
}

// NormalizeSetting maps legacy or variant language settings to System, English, or Chinese.
// Empty or unknown values resolve to System.
func NormalizeSetting(setting string) string {
	switch strings.ToLower(strings.TrimSpace(strings.ReplaceAll(setting, "_", "-"))) {
	case "en", "en-us", "en-gb":
		return English
	case "zh", "zh-cn", "zh-hans", "zh-sg":
		return Chinese
	case "system", "":
		return System
	default:
		return System
	}
}

// Resolve picks the concrete active language (English or Chinese) from a user
// setting and the OS preferred language tags. Legacy "zh" is accepted as Chinese.
func Resolve(setting string, preferred []string) string {
	switch NormalizeSetting(setting) {
	case English:
		return English
	case Chinese:
		return Chinese
	}
	for _, tag := range preferred {
		base, _, _ := strings.Cut(strings.ToLower(strings.ReplaceAll(tag, "_", "-")), "-")
		switch base {
		case "zh":
			return Chinese
		case "en":
			return English
		}
	}
	return English
}

// Catalog holds an application's English -> zh-CN translation table and its
// active language. Every method is safe for concurrent use.
type Catalog struct {
	zhCN map[string]string
	lang atomic.Pointer[string]
}

// New creates a Catalog backed by a defensive copy of zhCN.
func New(zhCN map[string]string) *Catalog {
	c := &Catalog{zhCN: make(map[string]string, len(zhCN))}
	maps.Copy(c.zhCN, zhCN)
	c.SetLanguage(English)
	return c
}

// SetLanguage switches the active language. "zh" and "zh-CN" select Chinese;
// any other value falls back to English.
func (c *Catalog) SetLanguage(code string) {
	norm := strings.ToLower(strings.TrimSpace(strings.ReplaceAll(code, "_", "-")))
	resolved := English
	if norm == "zh" || norm == "zh-cn" || norm == "zh-hans" {
		resolved = Chinese
	}
	c.lang.Store(&resolved)
}

// Language returns the active language code (English or Chinese).
func (c *Catalog) Language() string {
	if p := c.lang.Load(); p != nil {
		return *p
	}
	return English
}

// Has reports whether key exists in the zh-CN translation map.
func (c *Catalog) Has(key string) bool {
	_, ok := c.zhCN[key]
	return ok
}

// T translates an English source string into the active language.
func (c *Catalog) T(text string) string {
	return c.Translate(c.Language(), text)
}

// TC translates an English source string disambiguated by context ("text|context").
func (c *Catalog) TC(text, context string) string {
	return c.TranslateContext(c.Language(), text, context)
}

// Translate translates text for an explicit language code ("zh", "zh-CN", "en", etc.)
// without mutating the catalog's active language.
func (c *Catalog) Translate(lang, text string) string {
	if isChineseCode(lang) {
		if zh, ok := c.zhCN[text]; ok {
			return zh
		}
	}
	return text
}

// TranslateContext translates text with context for an explicit language code.
func (c *Catalog) TranslateContext(lang, text, context string) string {
	if isChineseCode(lang) {
		if zh, ok := c.zhCN[text+"|"+context]; ok {
			return zh
		}
	}
	return text
}

func isChineseCode(code string) bool {
	norm := strings.ToLower(strings.TrimSpace(strings.ReplaceAll(code, "_", "-")))
	return norm == "zh" || norm == "zh-cn" || norm == "zh-hans"
}

// Tf translates format and formats args with fmt.Sprintf.
func (c *Catalog) Tf(format string, args ...any) string {
	return fmt.Sprintf(c.T(format), args...)
}

// N marks a literal for deferred translation and returns it unchanged.
func (c *Catalog) N(text string) string { return text }

// Ago formats a relative timestamp using the active language.
func (c *Catalog) Ago(t, now time.Time) string {
	d := now.Sub(t)
	switch {
	case d < time.Minute:
		return c.T("just now")
	case d < 2*time.Minute:
		return c.T("a minute ago")
	case d < time.Hour:
		return c.Tf("%d minutes ago", int(d/time.Minute))
	case d < 2*time.Hour:
		return c.T("an hour ago")
	case d < 24*time.Hour:
		return c.Tf("%d hours ago", int(d/time.Hour))
	case d < 48*time.Hour:
		return c.T("yesterday")
	case d < 30*24*time.Hour:
		return c.Tf("%d days ago", int(d/(24*time.Hour)))
	}
	if t.Year() == now.Year() {
		return c.Date(t)
	}
	return t.Format("2006-01-02")
}

// Date formats month and day in the active language.
func (c *Catalog) Date(t time.Time) string {
	if c.Language() == Chinese {
		return fmt.Sprintf("%d月%d日", t.Month(), t.Day())
	}
	return fmt.Sprintf("%s %d", t.Month(), t.Day())
}

// Today formats month, day, and weekday for page headers.
func (c *Catalog) Today(t time.Time) string {
	if c.Language() == Chinese {
		weekdays := [...]string{"星期日", "星期一", "星期二", "星期三", "星期四", "星期五", "星期六"}
		return fmt.Sprintf("%d月%d日 %s", t.Month(), t.Day(), weekdays[t.Weekday()])
	}
	return fmt.Sprintf("%s, %s %d", t.Weekday(), t.Month(), t.Day())
}
