package httpconfig

import (
	"encoding/json"
	"fmt"
	"net/url"
	"text/template"
)

// ParseTemplate supplies the same encoding helpers to configuration validation and execution.
func ParseTemplate(value string) (*template.Template, error) {
	return template.New("request").Option("missingkey=error").Funcs(template.FuncMap{
		"json":  func(value any) (string, error) { data, err := json.Marshal(value); return string(data), err },
		"path":  func(value any) string { return url.PathEscape(fmt.Sprint(value)) },
		"query": func(value any) string { return url.QueryEscape(fmt.Sprint(value)) },
	}).Parse(value)
}
