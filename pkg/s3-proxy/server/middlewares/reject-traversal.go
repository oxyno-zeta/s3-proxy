package middlewares

import (
	"net/http"
	"net/url"
	"path"
	"strings"

	"emperror.dev/errors"

	"github.com/oxyno-zeta/s3-proxy/pkg/s3-proxy/config"
	responsehandler "github.com/oxyno-zeta/s3-proxy/pkg/s3-proxy/response-handler"
)

// RejectTraversal rejects URL paths with dot segments or consecutive slashes
// before routing and authentication. Go decodes encoded slashes in URL.Path.
// The dot-segment check also unwraps nested escaping.
func RejectTraversal(cfgManager config.Manager) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			hasDot, err := isPathTraversalAttempt(r.URL.EscapedPath())
			if err != nil {
				responsehandler.GeneralBadRequestError(r, w, cfgManager, errors.WithStack(err))

				return
			}

			if hasDot {
				responsehandler.GeneralBadRequestError(
					r,
					w,
					cfgManager,
					errors.New("path traversal detected"),
				)

				return
			}

			// The S3 SDK can collapse repeated slashes after resource matching.
			if strings.Contains(r.URL.Path, "//") {
				responsehandler.GeneralBadRequestError(
					r,
					w,
					cfgManager,
					errors.New("consecutive slashes in request path"),
				)

				return
			}

			next.ServeHTTP(w, r)
		})
	}
}

func isPathTraversalAttempt(escapedPath string) (bool, error) {
	decoded := escapedPath

	for {
		unescaped, err := url.PathUnescape(decoded)
		if err != nil {
			return false, err
		}

		if unescaped == decoded {
			break
		}

		decoded = unescaped
	}

	return countSegments(decoded) != countSegments(path.Clean(decoded)), nil
}

func countSegments(rawPath string) int {
	count := 0

	for segment := range strings.SplitSeq(rawPath, "/") {
		if segment != "" {
			count++
		}
	}

	return count
}
