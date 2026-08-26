package httpapi

import (
	"net/http"
	"time"
)

func (api *API) health(response http.ResponseWriter, _ *http.Request) {
	writeJSON(response, http.StatusOK, map[string]string{"status": "alive"})
}

func (api *API) ready(response http.ResponseWriter, request *http.Request) {
	ctx, cancel := contextWithTimeout(request, 2*time.Second)
	defer cancel()
	if err := api.readiness.Ready(ctx); err != nil {
		response.Header().Set("Retry-After", "1")
		writeProblem(response, http.StatusServiceUnavailable, "not_ready")
		return
	}
	writeJSON(response, http.StatusOK, map[string]string{"status": "ready"})
}
