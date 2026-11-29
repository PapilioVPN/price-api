// Package httpresponse owns the API envelope shared with Core-API.
package httpresponse

import (
	"encoding/json"
	"net/http"
)

// Response keeps payload and metadata typed. Optional envelope members are
// omitted, matching Core's APIResponse; empty result arrays stay arrays.
type Response[T, M any] struct {
	Success     bool              `json:"success"`
	MessageCode MessageCode       `json:"message_code,omitempty"`
	Data        T                 `json:"data"`
	Meta        *M                `json:"meta,omitempty"`
	Errors      []ValidationError `json:"errors,omitempty"`
}

// Respond writes a typed success envelope, including an optional message code
// or partial validation errors when the owning operation supplies them.
func Respond[T, M any](w http.ResponseWriter, status int, value Response[T, M]) {
	write(w, status, value)
}

func Data[T any](w http.ResponseWriter, value T) {
	Respond(w, http.StatusOK, Response[T, struct{}]{Success: true, Data: value})
}

func WithMeta[T, M any](w http.ResponseWriter, value T, meta M) {
	Respond(w, http.StatusOK, Response[T, M]{Success: true, Data: value, Meta: &meta})
}

func Created[T any](w http.ResponseWriter, value T) {
	Respond(w, http.StatusCreated, Response[T, struct{}]{Success: true, Data: value})
}

func Accepted[T any](w http.ResponseWriter, value T) {
	Respond(w, http.StatusAccepted, Response[T, struct{}]{Success: true, Data: value})
}

func write[T any](w http.ResponseWriter, status int, value T) {
	data, err := json.Marshal(value)
	if err != nil {
		status = http.StatusInternalServerError
		data = []byte(`{"success":false,"error":{"message_code":"server_error","message":"Internal server error"}}`)
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_, _ = w.Write(data)
}
