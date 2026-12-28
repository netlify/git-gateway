package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	jwt "github.com/dgrijalva/jwt-go"
	"github.com/netlify/git-gateway/conf"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestGitHubGatewayForwardsOnlyGitHubAPIHeaders(t *testing.T) {
	const (
		jwtSecret   = "jwt-secret"
		accessToken = "github-token"
	)

	var forwarded http.Header
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		forwarded = r.Header.Clone()
	}))
	defer upstream.Close()

	ctx, err := WithInstanceConfig(context.Background(), &conf.Configuration{
		JWT:    conf.JWTConfiguration{Secret: jwtSecret},
		GitHub: conf.GitHubConfig{AccessToken: accessToken, Endpoint: upstream.URL, Repo: "owner/repo"},
	}, "")
	require.NoError(t, err)
	api := NewAPIWithVersion(ctx, &conf.GlobalConfiguration{}, nil, "test")

	userToken, err := jwt.NewWithClaims(jwt.SigningMethodHS256, &GatewayClaims{}).SignedString([]byte(jwtSecret))
	require.NoError(t, err)

	githubHeaders := map[string]string{
		"Accept":               "application/vnd.github.v3.raw",
		"Accept-Encoding":      "gzip, deflate, br",
		"Content-Encoding":     "gzip",
		"Content-Type":         "application/json; charset=utf-8",
		"If-Modified-Since":    "Thu, 01 Jan 2026 00:00:00 GMT",
		"If-None-Match":        `"etag"`,
		"User-Agent":           "Mozilla/5.0",
		"X-Github-Api-Version": "2022-11-28",
	}
	otherHeaders := map[string]string{
		"Accept-Language":    "en-US",
		"Cookie":             "nf_jwt=" + userToken,
		"Origin":             "https://example.com",
		"Priority":           "u=1, i",
		"Referer":            "https://example.com/admin/",
		"Sec-Ch-Ua":          `"Chromium";v="143"`,
		"Sec-Ch-Ua-Mobile":   "?0",
		"Sec-Ch-Ua-Platform": `"macOS"`,
		"Sec-Fetch-Dest":     "empty",
		"Sec-Fetch-Mode":     "cors",
		"Sec-Fetch-Site":     "same-origin",
		"X-Forwarded-Proto":  "https",
		"X-Nf-Request-Id":    "request-id",
		"X-Nf-Sign":          "operator-signature",
	}

	tests := []struct {
		name       string
		connection string
		dropped    []string
	}{
		{name: "browser request through the CDN"},
		{
			name:       "headers nominated by Connection",
			connection: "close, if-none-match, Authorization",
			dropped:    []string{"If-None-Match"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := httptest.NewRequest(http.MethodGet, "/github/pulls?state=open", nil)
			r.Header.Set("Authorization", "Bearer "+userToken)
			for _, headers := range []map[string]string{githubHeaders, otherHeaders} {
				for name, value := range headers {
					r.Header.Set(name, value)
				}
			}
			if tt.connection != "" {
				r.Header.Set("Connection", tt.connection)
			}
			w := httptest.NewRecorder()
			api.handler.ServeHTTP(w, r)
			require.Equal(t, http.StatusOK, w.Code)

			// httputil.ReverseProxy sets this after the director runs.
			forwarded.Del("X-Forwarded-For")

			want := http.Header{"Authorization": {"Bearer " + accessToken}}
			for name, value := range githubHeaders {
				want.Set(name, value)
			}
			for _, name := range tt.dropped {
				want.Del(name)
			}
			assert.Equal(t, want, forwarded)
		})
	}
}
