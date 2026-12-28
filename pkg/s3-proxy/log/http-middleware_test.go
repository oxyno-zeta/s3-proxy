//go:build unit

package log

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestRequestURIForLog(t *testing.T) {
	tests := map[string]string{
		"/oidc/callback?code=example&state=login":         "/oidc/callback",
		"/oidc/callback?state=login&error=access_denied":  "/oidc/callback?error=access_denied",
		"/oidc/callback?%63ode=first&code=second&bad=%xx": "/oidc/callback",
		"/files?sort=name&order=asc":                      "/files?sort=name&order=asc",
	}

	for target, expected := range tests {
		request := httptest.NewRequest(http.MethodGet, "https://example.test"+target, nil)
		require.Equal(t, "https://example.test"+expected, requestURIForLog(request))
		require.Equal(t, target, request.URL.RequestURI())
	}
}
