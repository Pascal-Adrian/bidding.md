package httpx

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
)

// Error is the body of every error response: {"error": {"code": ..., "message": ...}}.
// Code is stable and meant for the frontend (switch on it); Message is for people.
type Error struct {
	Code    string            `json:"code"`
	Message string            `json:"message"`
	Fields  map[string]string `json:"fields,omitempty"` // validation errors per JSON field
}

// WriteError writes e as {"error": e} with the given status.
func WriteError(w http.ResponseWriter, status int, e Error) {
	WriteJSON(w, status, struct {
		Error Error `json:"error"`
	}{e})
}

// maxBodyBytes caps JSON request bodies; nothing the API accepts as JSON comes close.
const maxBodyBytes = 1 << 20 // 1 MiB

// DecodeJSON reads exactly one JSON object from the request body into dst. Unknown fields,
// trailing data and bodies over 1 MiB are errors, so typos in field names don't pass silently.
// On error the caller answers 400 with ErrBadJSON.
func DecodeJSON(w http.ResponseWriter, r *http.Request, dst any) error {
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBodyBytes))
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		return fmt.Errorf("httpx: decode JSON body: %w", err)
	}
	if err := dec.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		return errors.New("httpx: decode JSON body: more than one JSON value")
	}
	return nil
}

// ErrBadJSON is the response for a body DecodeJSON rejected.
var ErrBadJSON = Error{Code: "bad_request", Message: "request body must be one JSON object with known fields"}
