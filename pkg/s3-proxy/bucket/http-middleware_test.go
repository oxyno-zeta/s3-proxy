//go:build unit

package bucket

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/oxyno-zeta/s3-proxy/pkg/s3-proxy/config"
	"github.com/oxyno-zeta/s3-proxy/pkg/s3-proxy/log"
)

// debugRecorder is a logger that keeps debug messages in memory.
type debugRecorder struct {
	log.Logger
	messages []string
}

func (r *debugRecorder) Debugf(format string, args ...any) {
	r.messages = append(r.messages, fmt.Sprintf(format, args...))
}

func TestHTTPMiddleware_logs(t *testing.T) {
	logger := &debugRecorder{Logger: log.NewLogger()}
	ctx := log.SetLoggerInContext(t.Context(), logger)
	req := httptest.NewRequestWithContext(ctx, http.MethodGet, "http://fake.com/mount/file.html", nil)

	var brctx Client

	next := http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		brctx = GetBucketRequestContextFromContext(r.Context())
	})

	HTTPMiddleware(&config.TargetConfig{Name: "target1"}, "/mount/", nil, nil)(next).
		ServeHTTP(httptest.NewRecorder(), req)

	assert.NotNil(t, brctx)
	assert.Equal(t, []string{"Target target1 is matching the request with mount path /mount/"}, logger.messages)
}
