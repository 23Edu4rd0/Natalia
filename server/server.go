// Package server is the store's API: accounts and devices, record sync and server-side fiscal
// operations. It runs as a Vercel function (api/index.go) or as a plain HTTP server (cmd/devserver).
package server

import (
	"context"
	"crypto/subtle"
	_ "embed"
	"encoding/base64"
	"encoding/json"
	"errors"
	"log"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

//go:embed schema.sql
var schema string

type Config struct {
	DatabaseURL    string
	MasterKey      []byte // 32 bytes; seals the fiscal certificate at rest
	SetupCode      string // required once, to create the store account
	AllowedOrigins []string
	// Behind Vercel the client address comes in X-Forwarded-For, which Vercel overwrites,
	// so it can be trusted there and nowhere else.
	TrustForwardedFor bool
}

type Server struct {
	cfg     Config
	db      *pgxpool.Pool
	migrate sync.Mutex
	ready   bool
	mux     *http.ServeMux
	certs   certCache
	now     func() time.Time
}

func ConfigFromEnv(getenv func(string) string) (Config, error) {
	key, err := base64.StdEncoding.DecodeString(getenv("MASTER_KEY"))
	if err != nil || len(key) != 32 {
		return Config{}, errors.New("MASTER_KEY must be 32 bytes in base64")
	}
	if len(getenv("SETUP_CODE")) < 12 {
		return Config{}, errors.New("SETUP_CODE must have at least 12 characters")
	}
	if getenv("DATABASE_URL") == "" {
		return Config{}, errors.New("DATABASE_URL is missing")
	}
	origins := strings.Fields(strings.ReplaceAll(getenv("ALLOWED_ORIGINS"), ",", " "))
	return Config{
		DatabaseURL:       getenv("DATABASE_URL"),
		MasterKey:         key,
		SetupCode:         getenv("SETUP_CODE"),
		AllowedOrigins:    origins,
		TrustForwardedFor: getenv("TRUST_FORWARDED_FOR") == "1",
	}, nil
}

func New(ctx context.Context, cfg Config) (*Server, error) {
	pc, err := pgxpool.ParseConfig(cfg.DatabaseURL)
	if err != nil {
		return nil, err
	}
	// Neon's pooler runs PgBouncer in transaction mode, where cached prepared statements break.
	pc.ConnConfig.DefaultQueryExecMode = pgx.QueryExecModeExec
	pc.MaxConns = 4
	pc.MaxConnIdleTime = 30 * time.Second
	db, err := pgxpool.NewWithConfig(ctx, pc)
	if err != nil {
		return nil, err
	}
	s := &Server{cfg: cfg, db: db, now: time.Now}
	s.routes()
	return s, nil
}

func (s *Server) Close() { s.db.Close() }

type route struct {
	method string
	limit  int64
	auth   bool
	h      func(w http.ResponseWriter, r *http.Request, d *device) error
}

func (s *Server) routes() {
	s.mux = http.NewServeMux()
	add := func(path string, rt route) {
		s.mux.HandleFunc("/api/"+path, func(w http.ResponseWriter, r *http.Request) {
			if r.Method != rt.method {
				writeErr(w, http.StatusMethodNotAllowed, "Método não permitido.")
				return
			}
			r.Body = http.MaxBytesReader(w, r.Body, rt.limit)
			var d *device
			if rt.auth {
				var err error
				if d, err = s.authenticate(r); err != nil {
					s.fail(w, r, err)
					return
				}
			}
			if err := rt.h(w, r, d); err != nil {
				s.fail(w, r, err)
			}
		})
	}
	const small = 16 << 10
	add("status", route{"GET", small, false, s.status})
	add("setup", route{"POST", small, false, s.setup})
	add("login", route{"POST", small, false, s.login})
	add("pair", route{"POST", small, false, s.pair})
	add("pairing-codes", route{"POST", small, true, s.createPairingCode})
	add("logout", route{"POST", small, true, s.logout})
	add("devices", route{"GET", small, true, s.listDevices})
	add("devices/revoke", route{"POST", small, true, s.revokeDevice})
	add("devices/rename", route{"POST", small, true, s.renameDevice})
	add("password", route{"POST", small, true, s.changePassword})
	add("activity", route{"GET", small, true, s.listActivity})
	add("cloud-state", route{"GET", small, true, s.cloudState})
	// Vercel rejects bodies above 4.5 MB; clients batch below this.
	add("sync", route{"POST", 4 << 20, true, s.sync})
	add("wipe", route{"POST", small, true, s.wipe})
	add("fiscal", route{"POST", 3 << 20, true, s.fiscal})
	// Clients parse every API response as JSON, including unknown paths.
	s.mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		writeErr(w, http.StatusNotFound, "Endereço não encontrado.")
	})
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	h := w.Header()
	h.Set("Cache-Control", "no-store")
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Referrer-Policy", "no-referrer")
	h.Set("Content-Security-Policy", "default-src 'none'; frame-ancestors 'none'")
	if origin := r.Header.Get("Origin"); origin != "" {
		if !s.originAllowed(origin) {
			writeErr(w, http.StatusForbidden, "Origem não permitida.")
			return
		}
		h.Set("Access-Control-Allow-Origin", origin)
		h.Set("Vary", "Origin")
		if r.Method == http.MethodOptions {
			h.Set("Access-Control-Allow-Methods", "GET, POST")
			h.Set("Access-Control-Allow-Headers", "Authorization, Content-Type")
			h.Set("Access-Control-Max-Age", "600")
			w.WriteHeader(http.StatusNoContent)
			return
		}
	}
	if err := s.ensureSchema(r.Context()); err != nil {
		log.Printf("schema: %v", err)
		writeErr(w, http.StatusServiceUnavailable, "O servidor está iniciando. Tente de novo em instantes.")
		return
	}
	s.mux.ServeHTTP(w, r)
}

func (s *Server) originAllowed(origin string) bool {
	for _, o := range s.cfg.AllowedOrigins {
		if subtle.ConstantTimeCompare([]byte(o), []byte(origin)) == 1 {
			return true
		}
	}
	return false
}

// Serverless instances start cold often; the schema is idempotent and cheap to re-apply once
// per instance, which keeps deploys free of a separate migration step.
func (s *Server) ensureSchema(ctx context.Context) error {
	s.migrate.Lock()
	defer s.migrate.Unlock()
	if s.ready {
		return nil
	}
	conn, err := s.db.Acquire(ctx)
	if err != nil {
		return err
	}
	defer conn.Release()
	if _, err := conn.Conn().PgConn().Exec(ctx, schema).ReadAll(); err != nil {
		return err
	}
	s.ready = true
	return nil
}

// apiError is an error whose message is safe to show to the user.
type apiError struct {
	status int
	msg    string
	extra  map[string]any
}

func (e *apiError) Error() string { return e.msg }

func userErr(status int, msg string) error { return &apiError{status: status, msg: msg} }

func (s *Server) fail(w http.ResponseWriter, r *http.Request, err error) {
	var ae *apiError
	if errors.As(err, &ae) {
		body := map[string]any{"error": ae.msg}
		for k, v := range ae.extra {
			body[k] = v
		}
		writeJSON(w, ae.status, body)
		return
	}
	var mb *http.MaxBytesError
	if errors.As(err, &mb) {
		writeErr(w, http.StatusRequestEntityTooLarge, "Envio grande demais.")
		return
	}
	// Internal details stay in the server log; the client only learns that something failed.
	log.Printf("%s %s: %v", r.Method, r.URL.Path, err)
	writeErr(w, http.StatusInternalServerError, "Erro no servidor. Tente de novo em instantes.")
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}

func readJSON(r *http.Request, v any) error {
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		var mb *http.MaxBytesError
		if errors.As(err, &mb) {
			return err
		}
		return userErr(http.StatusBadRequest, "Pedido inválido.")
	}
	return nil
}

func (s *Server) clientIP(r *http.Request) string {
	if s.cfg.TrustForwardedFor {
		if f := r.Header.Get("X-Forwarded-For"); f != "" {
			return strings.TrimSpace(strings.Split(f, ",")[0])
		}
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

func (s *Server) status(w http.ResponseWriter, r *http.Request, _ *device) error {
	var exists bool
	if err := s.db.QueryRow(r.Context(), "select exists(select 1 from account)").Scan(&exists); err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, map[string]any{"account": exists, "api": 1})
	return nil
}

func (s *Server) logActivity(ctx context.Context, q querier, deviceID int64, ip, action, detail string) error {
	var dev any
	if deviceID > 0 {
		dev = deviceID
	}
	_, err := q.Exec(ctx, "insert into activity (device_id, action, detail, ip) values ($1, $2, $3, $4)", dev, action, truncate(detail, 300), ip)
	return err
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n]
}

type querier interface {
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
}
