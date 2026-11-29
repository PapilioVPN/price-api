// Package httprequest provides shared HTTP decoding using the standard library.
package httprequest

import (
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"

	"github.com/PapilioVPN/price-api/internal/shared/httpresponse"
)

// DecodeJSON accepts exactly one JSON value, rejects unknown fields and bounds the body.
// It writes the HTTP error response and returns false when decoding fails.
func DecodeJSON[T any](w http.ResponseWriter, r *http.Request, maxBytes int64, target *T) bool {
	mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || mediaType != "application/json" {
		httpresponse.Error(w, http.StatusUnsupportedMediaType, httpresponse.UnsupportedMediaType, "Content-Type must be application/json")
		return false
	}
	body := http.MaxBytesReader(w, r.Body, maxBytes)
	defer body.Close()
	decoder := json.NewDecoder(body)
	decoder.DisallowUnknownFields()
	err = decoder.Decode(target)
	if err == nil {
		err = decoder.Decode(new(json.RawMessage))
		if errors.Is(err, io.EOF) {
			return true
		}
	}
	var tooLarge *http.MaxBytesError
	if errors.As(err, &tooLarge) {
		httpresponse.Error(w, http.StatusRequestEntityTooLarge, httpresponse.BodyTooLarge, "Request body exceeds the configured maximum")
	} else {
		httpresponse.Invalid(w, "", "Invalid JSON body")
	}
	return false
}
