package dashboard

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestEmbeddedDashboardServesSafeAssetsAndRejectsUnknownPaths(t *testing.T) {
	handler := Handler()
	for _, test := range []struct {
		path        string
		contentType string
		contains    []string
	}{
		{"/", "text/html", []string{"Administrator sign in", `method="post"`, "Simulation is synthetic", "do not confirm actual water delivery"}},
		{"/app.js", "text/javascript", []string{"/management/devices?limit=100", "/observations/latest", "replaceChildren", "textContent", "Reconciliation is derived"}},
		{"/styles.css", "text/css", []string{"#f2f6f1", ".device-card"}},
	} {
		t.Run(test.path, func(t *testing.T) {
			request := httptest.NewRequest(http.MethodGet, test.path, nil)
			response := httptest.NewRecorder()
			handler.ServeHTTP(response, request)
			if response.Code != http.StatusOK {
				t.Fatalf("status = %d, want 200", response.Code)
			}
			if !strings.HasPrefix(response.Header().Get("Content-Type"), test.contentType) {
				t.Fatalf("content type = %q, want prefix %q", response.Header().Get("Content-Type"), test.contentType)
			}
			if response.Header().Get("Cache-Control") != "no-store" ||
				response.Header().Get("X-Content-Type-Options") != "nosniff" ||
				response.Header().Get("Content-Security-Policy") == "" {
				t.Fatal("dashboard response omitted security headers")
			}
			for _, text := range test.contains {
				if !strings.Contains(response.Body.String(), text) {
					t.Errorf("asset does not contain %q", text)
				}
			}
		})
	}

	request := httptest.NewRequest(http.MethodGet, "/unexpected", nil)
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusNotFound {
		t.Fatalf("unknown dashboard asset status = %d, want 404", response.Code)
	}
}
