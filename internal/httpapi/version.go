package httpapi

import (
	"net/http"
	"strconv"
	"strings"
)

var SupportedVersions = []int{1}

func VersionMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw := r.Header.Get("X-API-Versions")
		if strings.TrimSpace(raw) == "" {
			writeError(w, http.StatusBadRequest, "api_version_missing",
				"X-API-Versions is required", SupportedVersions...)
			return
		}
		parts := strings.Split(raw, ",")
		found := false
		for _, part := range parts {
			text := strings.TrimSpace(part)
			if text == "" {
				writeError(w, http.StatusBadRequest, "api_version_malformed",
					"X-API-Versions is malformed", SupportedVersions...)
				return
			}
			version, err := strconv.Atoi(text)
			if err != nil {
				writeError(w, http.StatusBadRequest, "api_version_malformed",
					"X-API-Versions is malformed", SupportedVersions...)
				return
			}
			if version == 1 {
				found = true
			}
		}
		if !found {
			writeError(w, http.StatusBadRequest, "api_version_unsupported",
				"X-API-Versions contains no supported version", SupportedVersions...)
			return
		}
		w.Header().Set("X-API-Versions", "1")
		next.ServeHTTP(w, r)
	})
}
