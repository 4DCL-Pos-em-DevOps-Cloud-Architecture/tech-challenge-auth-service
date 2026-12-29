package main

import (
	"net/http"
	"sync/atomic"
)

// Fica em memória: reiniciar o pod desfaz a falha.
var broken atomic.Bool

func chaosMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if broken.Load() {
			http.Error(w, "falha simulada", http.StatusInternalServerError)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func chaosOnHandler(w http.ResponseWriter, _ *http.Request) {
	broken.Store(true)
	w.WriteHeader(http.StatusNoContent)
}
