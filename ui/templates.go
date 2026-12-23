package ui

import (
	"embed"
	"html/template"
	"net/url"
	"strconv"
	"strings"

	banktx "github.com/muly/bank-tx"
)

//go:embed templates/*.html
var templateFS embed.FS

var funcs = template.FuncMap{
	"amount": func(v float64) string { return strconv.FormatFloat(v, 'f', 2, 64) },
	"neg":    func(v float64) bool { return v < 0 },
	"listURL": func(source, q string) string {
		v := url.Values{}
		if source != "" {
			v.Set("source", source)
		}
		if q != "" {
			v.Set("q", q)
		}
		if len(v) == 0 {
			return "/tx"
		}
		return "/tx?" + v.Encode()
	},
}

func parseTemplates(name string, files ...string) *template.Template {
	paths := make([]string, len(files))
	for i, f := range files {
		paths[i] = "templates/" + f
	}
	return template.Must(template.New(name).Funcs(funcs).ParseFS(templateFS, paths...))
}

func banktxSource(s string) banktx.Source { return banktx.Source(strings.TrimSpace(s)) }
