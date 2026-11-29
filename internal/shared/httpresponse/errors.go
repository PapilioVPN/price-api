package httpresponse

import (
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
)

// MessageCode is a stable frontend key, independent of the display message.
type MessageCode string

const (
	InvalidInput         MessageCode = "invalid_input"
	ServerError          MessageCode = "server_error"
	NotFound             MessageCode = "not_found"
	RouteNotFound        MessageCode = "route_not_found"
	MethodNotAllowed     MessageCode = "method_not_allowed"
	MissingToken         MessageCode = "missing_token"
	InvalidToken         MessageCode = "invalid_token"
	TokenExpired         MessageCode = "token_expired"
	PermissionRequired   MessageCode = "admin_permission_required"
	RequestTimeout       MessageCode = "request_timeout"
	QueueUnavailable     MessageCode = "queue_unavailable"
	UnsupportedMediaType MessageCode = "unsupported_media_type"
	BodyTooLarge         MessageCode = "request_entity_too_large"
)

type ErrorDetail struct {
	MessageCode MessageCode `json:"message_code"`
	Message     string      `json:"message"`
}

// ValidationError matches Core's validation output. RawMessage represents JSON
// protocol values, including mixed string/index locations, without erasing DTOs.
type ValidationError struct {
	ErrorDetail
	Loc    []json.RawMessage          `json:"loc"`
	Input  json.RawMessage            `json:"input"`
	Ctx    map[string]json.RawMessage `json:"ctx"`
	Errors []ValidationError          `json:"errors"`
}

type ErrorResponse[E any] struct {
	Success bool `json:"success"`
	Error   E    `json:"error"`
}

func Error(w http.ResponseWriter, status int, code MessageCode, message string) {
	write(w, status, ErrorResponse[ErrorDetail]{Error: ErrorDetail{MessageCode: code, Message: message}})
}

// Invalid reports the owning field path, including native batch indexes.
func Invalid(w http.ResponseWriter, field, message string) {
	loc := make([]json.RawMessage, 0)
	for _, part := range strings.FieldsFunc(field, func(r rune) bool { return r == '.' || r == '[' || r == ']' }) {
		if index, err := strconv.ParseUint(part, 10, 64); err == nil {
			loc = append(loc, json.RawMessage(strconv.FormatUint(index, 10)))
		} else {
			loc = append(loc, json.RawMessage(strconv.Quote(part)))
		}
	}
	write(w, http.StatusBadRequest, ErrorResponse[ValidationError]{Error: ValidationError{ErrorDetail: ErrorDetail{MessageCode: InvalidInput, Message: message}, Loc: loc}})
}
