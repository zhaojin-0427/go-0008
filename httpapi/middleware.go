package httpapi

import (
	"log"
	"net/http"
)

func jsonDefaults(next http.Handler) http.Handler {
	return http.HandlerFunc(func(response http.ResponseWriter, request *http.Request) {
		response.Header().Set("X-Content-Type-Options", "nosniff")
		response.Header().Set("Referrer-Policy", "no-referrer")
		next.ServeHTTP(response, request)
	})
}

func recoverMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(response http.ResponseWriter, request *http.Request) {
		defer func() {
			if recovered := recover(); recovered != nil {
				log.Printf("http panic: %v", recovered)
				writeProblem(response, http.StatusInternalServerError, "internal_error")
			}
		}()
		next.ServeHTTP(response, request)
	})
}
