package httpapi

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/geofence-tracker/backend/internal/domain"
)

// Timed is embedded (last) in every response body so the execution time is
// reported as the final "time_ns" field.
type Timed struct {
	TimeNS string `json:"time_ns"`
}

func (t *Timed) setTimeNS(ns string) { t.TimeNS = ns }

// Response is any JSON body that carries the execution time.
type Response interface{ setTimeNS(string) }

// handlerFunc is an endpoint: it returns the status code and body, and the
// adapter takes care of timing and encoding.
type handlerFunc func(r *http.Request) (int, Response)

// handle adapts a handlerFunc to http.HandlerFunc. Timing starts when the
// handler is entered and stops once the handler's work is done, right before
// the body is encoded, using Go's monotonic clock.
func handle(fn handlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		status, body := fn(r)
		writeTimed(w, status, body, start)
	}
}

func writeTimed(w http.ResponseWriter, status int, body Response, start time.Time) {
	body.setTimeNS(strconv.FormatInt(time.Since(start).Nanoseconds(), 10))
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}

// ErrorResponse is the body of every error.
type ErrorResponse struct {
	Error string `json:"error"`
	Field string `json:"field,omitempty"`
	Timed
}

func errorBody(msg string) *ErrorResponse { return &ErrorResponse{Error: msg} }

func badRequest(msg string) (int, Response) { return http.StatusBadRequest, errorBody(msg) }

func notFound(msg string) (int, Response) { return http.StatusNotFound, errorBody(msg) }

func internalError() (int, Response) {
	return http.StatusInternalServerError, errorBody("something went wrong on our side; please try again")
}

// validationError maps a domain.ValidationError to a 400 response.
func validationError(err error) (int, Response, bool) {
	var ve *domain.ValidationError
	if errors.As(err, &ve) {
		return http.StatusBadRequest, &ErrorResponse{Error: ve.Error(), Field: ve.Field}, true
	}
	return 0, nil, false
}

const maxBodyBytes = 1 << 20 // 1 MiB is plenty for a 5000-point polygon

// decodeJSON reads a single JSON object from the request body into dst and
// turns decoding failures into readable messages.
func decodeJSON(r *http.Request, dst any) error {
	dec := json.NewDecoder(http.MaxBytesReader(nil, r.Body, maxBodyBytes))
	if err := dec.Decode(dst); err != nil {
		var syntaxErr *json.SyntaxError
		var typeErr *json.UnmarshalTypeError
		var maxErr *http.MaxBytesError
		switch {
		case errors.Is(err, io.EOF):
			return errors.New("request body is empty; send a JSON object")
		case errors.As(err, &syntaxErr):
			return fmt.Errorf("request body is not valid JSON (at byte %d)", syntaxErr.Offset)
		case errors.As(err, &typeErr) && typeErr.Field != "":
			return fmt.Errorf("%s: expected a %s", typeErr.Field, typeErr.Type.String())
		case errors.As(err, &typeErr):
			return errors.New("request body must be a JSON object")
		case errors.As(err, &maxErr):
			return fmt.Errorf("request body must be at most %d bytes", maxBodyBytes)
		default:
			return errors.New("could not read request body: " + err.Error())
		}
	}
	if dec.More() {
		return errors.New("request body must contain a single JSON object")
	}
	return nil
}

// parsePage reads limit/offset query parameters. Limits above max are
// clamped to max.
func parsePage(r *http.Request, defaultLimit, maxLimit int) (domain.Page, error) {
	q := r.URL.Query()
	page := domain.Page{Limit: defaultLimit}
	if v := strings.TrimSpace(q.Get("limit")); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 {
			return page, errors.New("limit must be a positive integer")
		}
		page.Limit = min(n, maxLimit)
	}
	if v := strings.TrimSpace(q.Get("offset")); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 0 {
			return page, errors.New("offset must be a non-negative integer")
		}
		page.Offset = n
	}
	return page, nil
}

// Pagination is included in every list response.
type Pagination struct {
	TotalCount int `json:"total_count"`
	Limit      int `json:"limit"`
	Offset     int `json:"offset"`
}

func newPagination(total int, page domain.Page) Pagination {
	return Pagination{TotalCount: total, Limit: page.Limit, Offset: page.Offset}
}

func formatTime(t time.Time) string { return t.UTC().Format(time.RFC3339) }
