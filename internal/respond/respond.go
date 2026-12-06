// Package respond writes JSON responses in one consistent format.
package respond

import (
	"encoding/json"
	"net/http"
)

type errorDetail struct {
	Code      string            `json:"code"`
	Message   string            `json:"message"`
	RequestID string            `json:"request_id,omitempty"`
	Fields    map[string]string `json:"fields,omitempty"`
}

type errorBody struct {
	Error errorDetail `json:"error"`
}

// JSON writes v as a JSON body with the given status.
func JSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if v != nil {
		_ = json.NewEncoder(w).Encode(v)
	}
}

// Error writes the standard error body. The request ID comes from the response
// header set by the RequestID middleware, so a user report can be matched to a log line.
func Error(w http.ResponseWriter, status int, code, message string) {
	ErrorFields(w, status, code, message, nil)
}

// ErrorFields is Error plus per-field validation messages.
func ErrorFields(w http.ResponseWriter, status int, code, message string, fields map[string]string) {
	JSON(w, status, errorBody{Error: errorDetail{
		Code:      code,
		Message:   message,
		RequestID: w.Header().Get("X-Request-ID"),
		Fields:    fields,
	}})
}
