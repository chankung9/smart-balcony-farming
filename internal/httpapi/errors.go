package httpapi

import (
	"encoding/json"
	"net/http"
)

type ErrorResponse struct {
	Error struct {
		Code              string `json:"code"`
		Message           string `json:"message"`
		SupportedVersions []int  `json:"supported_versions,omitempty"`
	} `json:"error"`
}

func writeError(w http.ResponseWriter, status int, code, message string, supported ...int) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	response := ErrorResponse{}
	response.Error.Code = code
	response.Error.Message = message
	if len(supported) > 0 {
		response.Error.SupportedVersions = supported
	}
	_ = json.NewEncoder(w).Encode(response)
}
