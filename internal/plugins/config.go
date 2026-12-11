package plugins

import (
	"fmt"
	"net/url"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

const maxConfigValueLength = 2048

type ConfigField struct {
	Key      string `json:"key"`
	Label    string `json:"label"`
	Type     string `json:"type"`
	Required bool   `json:"required"`
}

var configKeyPattern = regexp.MustCompile(`^[a-z][a-z0-9_]{0,31}$`)

func validateConfigFields(fields []ConfigField) error {
	if len(fields) > 16 {
		return fmt.Errorf("a plugin can declare at most 16 configuration fields")
	}
	seen := make(map[string]bool, len(fields))
	for _, field := range fields {
		if !configKeyPattern.MatchString(field.Key) || seen[field.Key] {
			return fmt.Errorf("invalid or duplicate configuration key %q", field.Key)
		}
		seen[field.Key] = true
		label := strings.TrimSpace(field.Label)
		if label == "" || utf8.RuneCountInString(label) > 40 || strings.IndexFunc(label, unicode.IsControl) >= 0 {
			return fmt.Errorf("configuration field %q has an invalid label", field.Key)
		}
		switch field.Type {
		case "text", "secret", "url":
		default:
			return fmt.Errorf("configuration field %q has an unsupported type", field.Key)
		}
	}
	return nil
}

// NormalizeConfig checks values against the plugin's declared fields.
// Text and URL values are trimmed; secrets preserve intentional spaces.
func NormalizeConfig(fields []ConfigField, input map[string]string) (map[string]string, error) {
	if len(fields) == 0 {
		return nil, fmt.Errorf("此插件没有可保存的配置")
	}
	allowed := make(map[string]ConfigField, len(fields))
	for _, field := range fields {
		allowed[field.Key] = field
	}
	for key := range input {
		if _, ok := allowed[key]; !ok {
			return nil, fmt.Errorf("不能保存未声明的配置项")
		}
	}
	values := make(map[string]string, len(fields))
	for _, field := range fields {
		value := input[field.Key]
		if field.Type != "secret" {
			value = strings.TrimSpace(value)
		}
		if value == "" {
			if field.Required {
				return nil, fmt.Errorf("请填写%s", strings.TrimSpace(field.Label))
			}
			continue
		}
		if utf8.RuneCountInString(value) > maxConfigValueLength || strings.IndexFunc(value, unicode.IsControl) >= 0 {
			return nil, fmt.Errorf("%s过长或包含无法保存的字符", strings.TrimSpace(field.Label))
		}
		if field.Type == "url" {
			parsed, err := url.ParseRequestURI(value)
			if err != nil || parsed.Host == "" || (parsed.Scheme != "https" && parsed.Scheme != "http") {
				return nil, fmt.Errorf("%s必须是 http 或 https 地址", strings.TrimSpace(field.Label))
			}
		}
		values[field.Key] = value
	}
	return values, nil
}
