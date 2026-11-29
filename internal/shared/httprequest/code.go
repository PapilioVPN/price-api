package httprequest

import (
	"net/http"
	"net/url"
	"strings"
	"unicode/utf8"

	"github.com/PapilioVPN/price-api/internal/shared/httpresponse"
	"github.com/go-chi/chi/v5"
)

// Code reads one exact code, unescaping an encoded path segment only once.
func Code(w http.ResponseWriter, r *http.Request, param string) (string, bool) {
	code := chi.URLParam(r, param)
	if r.URL.RawPath != "" {
		var err error
		code, err = url.PathUnescape(code)
		if err != nil {
			httpresponse.Invalid(w, "code", "Invalid code")
			return "", false
		}
	}
	if !validCode(code) {
		httpresponse.Invalid(w, "code", "Invalid code")
		return "", false
	}
	return code, true
}

// Codes accepts repeated codes query parameters. Missing members are omitted
// from the returned price set; exact spelling and case are never normalized.
func Codes(w http.ResponseWriter, r *http.Request, max int) ([]string, bool) {
	codes := r.URL.Query()["codes"]
	if len(codes) == 0 || len(codes) > max {
		httpresponse.Invalid(w, "codes", "Invalid code set size")
		return nil, false
	}
	unique := make([]string, 0, len(codes))
	seen := make(map[string]bool, len(codes))
	for _, code := range codes {
		if !validCode(code) {
			httpresponse.Invalid(w, "code", "Invalid code")
			return nil, false
		}
		if !seen[code] {
			unique = append(unique, code)
			seen[code] = true
		}
	}
	return unique, true
}

func validCode(code string) bool {
	return utf8.ValidString(code) && strings.TrimSpace(code) != "" && utf8.RuneCountInString(code) <= 55
}
