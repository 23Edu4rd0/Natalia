// Package handler is the Vercel entry point: vercel.json rewrites /api/* here.
package handler

import (
	"context"
	"log"
	"net/http"
	"os"
	"strings"
	"sync"

	"natalia/server"
)

var (
	once sync.Once
	srv  *server.Server
	bad  error
)

func Handler(w http.ResponseWriter, r *http.Request) {
	once.Do(func() {
		cfg, err := server.ConfigFromEnv(os.Getenv)
		if err == nil {
			srv, err = server.New(context.Background(), cfg)
		}
		bad = err
	})
	if bad != nil {
		log.Printf("config: %v", bad)
		http.Error(w, `{"error":"Servidor sem configuração."}`, http.StatusServiceUnavailable)
		return
	}
	// A rewrite may deliver the original path in a query parameter instead of the URL.
	if p := r.URL.Query().Get("path"); strings.HasPrefix(r.URL.Path, "/api/index") && p != "" {
		r.URL.Path = "/api/" + strings.TrimPrefix(p, "/")
	}
	srv.ServeHTTP(w, r)
}
