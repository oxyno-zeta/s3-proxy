package log

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"time"

	"github.com/go-chi/chi/v5/middleware"
	"github.com/sirupsen/logrus"

	utils "github.com/oxyno-zeta/s3-proxy/pkg/s3-proxy/utils/generalutils"
)

// HTTPAddLoggerToContextMiddleware HTTP Middleware that will add request logger to request context.
func HTTPAddLoggerToContextMiddleware() func(next http.Handler) http.Handler {
	return func(h http.Handler) http.Handler {
		return http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
			// Get logger from request
			logger := getLogEntry(r)
			// Add logger to request context in order to keep it
			ctx := context.WithValue(r.Context(), loggerContextKey, logger)
			// Create new request with new context
			r = r.WithContext(ctx)

			// Next
			h.ServeHTTP(rw, r)
		})
	}
}

// Copied and modified from https://github.com/go-chi/chi/blob/master/_examples/logging/main.go

// NewStructuredLogger Generate a new structured logger.
func NewStructuredLogger(
	logger Logger,
	getTraceID func(r *http.Request) string,
	disableAccessLogs bool,
) func(next http.Handler) http.Handler {
	return middleware.RequestLogger(&StructuredLogger{
		Logger:            logger,
		GetTraceID:        getTraceID,
		DisableAccessLogs: disableAccessLogs,
	})
}

// StructuredLogger structured logger.
type StructuredLogger struct {
	Logger            Logger
	GetTraceID        func(r *http.Request) string
	DisableAccessLogs bool
}

// NewLogEntry new log entry.
func (l *StructuredLogger) NewLogEntry(r *http.Request) middleware.LogEntry {
	entry := &StructuredLoggerEntry{Logger: l.Logger, disableAccessLogs: l.DisableAccessLogs}
	logFields := map[string]any{}

	// Get trace id
	traceIDStr := l.GetTraceID(r)
	if traceIDStr != "" {
		logFields["span_id"] = traceIDStr
	}

	if reqID := middleware.GetReqID(r.Context()); reqID != "" {
		logFields["req_id"] = reqID
	}

	logFields["http_scheme"] = utils.GetRequestScheme(r)
	logFields["http_proto"] = r.Proto
	logFields["http_method"] = r.Method

	logFields["remote_addr"] = r.RemoteAddr
	logFields["user_agent"] = r.UserAgent()
	logFields["client_ip"] = utils.ClientIP(r)

	logFields["uri"] = requestURIForLog(r)

	entry.Logger = entry.Logger.WithFields(logFields)

	entry.Logger.Debug("request started")

	return entry
}

func requestURIForLog(r *http.Request) string {
	query, err := url.ParseQuery(r.URL.RawQuery)
	if err == nil && !query.Has("code") && !query.Has("state") {
		return utils.GetRequestURI(r)
	}

	query.Del("code")
	query.Del("state")

	logURL := *r.URL
	logURL.RawQuery = query.Encode()
	logURL.ForceQuery = false
	logRequest := *r
	logRequest.URL = &logURL

	return utils.GetRequestURI(&logRequest)
}

// StructuredLoggerEntry Structured logger entry.
type StructuredLoggerEntry struct {
	Logger            Logger
	disableAccessLogs bool
}

// Write Write.
func (l *StructuredLoggerEntry) Write(status, bytes int, _ http.Header, elapsed time.Duration, _ any) {
	if l.disableAccessLogs {
		return
	}

	l.Logger = l.Logger.WithFields(logrus.Fields{
		"resp_status":       status,
		"resp_bytes_length": bytes,
		"resp_elapsed_ms":   float64(elapsed.Nanoseconds()) / 1000000.0, //nolint: mnd // No constant for that
	})
	logFunc := l.Logger.Infoln
	// Check status code for warn logger
	if status >= http.StatusMultipleChoices && status < http.StatusBadRequest {
		logFunc = l.Logger.Warnln
	}
	// Check status code for error logger
	if status >= http.StatusBadRequest {
		logFunc = l.Logger.Errorln
	}

	logFunc("request complete")
}

// Panic panic log.
func (l *StructuredLoggerEntry) Panic(v any, stack []byte) {
	l.Logger = l.Logger.WithFields(logrus.Fields{
		"stack": string(stack),
		"panic": fmt.Sprintf("%+v", v),
	})
}

// Helper methods used by the application to get the request-scoped
// logger entry and set additional fields between handlers.
//
// This is a useful pattern to use to set state on the entry as it
// passes through the handler chain, which at any point can be logged
// with a call to .Print(), .Info(), etc.

// GetLogEntry get log entry.
func getLogEntry(r *http.Request) Logger {
	entry, _ := middleware.GetLogEntry(r).(*StructuredLoggerEntry)

	return entry.Logger
}
