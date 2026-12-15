// devserver runs the API and the web app on one port for local development and tests.
package main

import (
	"context"
	"encoding/json"
	"flag"
	"log"
	"net/http"
	"os"
	"strings"

	"natalia/server"
)

func main() {
	addr := flag.String("addr", "127.0.0.1:8787", "listen address")
	web := flag.String("web", "web", "directory with the web app")
	flag.Parse()
	cfg, err := server.ConfigFromEnv(os.Getenv)
	if err != nil {
		log.Fatal(err)
	}
	srv, err := server.New(context.Background(), cfg)
	if err != nil {
		log.Fatal(err)
	}
	defer srv.Close()
	files := http.FileServer(http.Dir(*web))
	headers := siteHeaders()
	log.Printf("listening on http://%s", *addr)
	log.Fatal(http.ListenAndServe(*addr, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/api/") {
			srv.ServeHTTP(w, r)
			return
		}
		// Same headers as production, so CSP problems show up locally first.
		for k, v := range headers {
			w.Header().Set(k, v)
		}
		files.ServeHTTP(w, r)
	})))
}

func siteHeaders() map[string]string {
	var cfg struct {
		Headers []struct {
			Source  string `json:"source"`
			Headers []struct{ Key, Value string }
		} `json:"headers"`
	}
	out := map[string]string{}
	b, err := os.ReadFile("vercel.json")
	if err != nil || json.Unmarshal(b, &cfg) != nil {
		log.Printf("vercel.json not read; serving without site headers")
		return out
	}
	for _, h := range cfg.Headers {
		for _, kv := range h.Headers {
			if kv.Key != "Strict-Transport-Security" {
				out[kv.Key] = kv.Value
			}
		}
	}
	return out
}
