package server

import (
	"context"
	"crypto/subtle"
	"errors"
	"net/http"
	"net/mail"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
)

type device struct {
	ID       int64
	Name     string
	Platform string
	Key      string
}

const (
	tokenIdle      = 180 * 24 * time.Hour
	seenResolution = 5 * time.Minute
	pairingTTL     = 10 * time.Minute
	minPassword    = 8
)

var deviceKeyRe = regexp.MustCompile(`^[A-Za-z0-9_-]{4,64}$`)

func unauthorized() error {
	return &apiError{status: http.StatusUnauthorized, msg: "Este aparelho saiu da conta. Entre de novo.", extra: map[string]any{"signedOut": true}}
}

func (s *Server) authenticate(r *http.Request) (*device, error) {
	h := r.Header.Get("Authorization")
	token, ok := strings.CutPrefix(h, "Bearer ")
	if !ok || !strings.HasPrefix(token, "nm_") || len(token) > 100 {
		return nil, unauthorized()
	}
	var d device
	var seen time.Time
	err := s.db.QueryRow(r.Context(),
		`select id, name, platform, device_key, last_seen_at from devices
		 where token_hash = $1 and revoked_at is null and last_seen_at > now() - $2::interval`,
		tokenHash(token), tokenIdle.String()).Scan(&d.ID, &d.Name, &d.Platform, &d.Key, &seen)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, unauthorized()
	}
	if err != nil {
		return nil, err
	}
	// Writing on every request would turn each read into a write; minutes are precise enough.
	if s.now().Sub(seen) > seenResolution {
		if _, err := s.db.Exec(r.Context(), "update devices set last_seen_at = now(), last_ip = $2 where id = $1", d.ID, s.clientIP(r)); err != nil {
			return nil, err
		}
	}
	return &d, nil
}

// rateLimited counts recent failures in bucket. Only failures are recorded, so the owner
// using the app normally never runs into a limit.
func (s *Server) rateLimited(ctx context.Context, bucket string, max int, window time.Duration) error {
	var n int
	if err := s.db.QueryRow(ctx, "select count(*) from attempts where bucket = $1 and at > now() - $2::interval", bucket, window.String()).Scan(&n); err != nil {
		return err
	}
	if n >= max {
		return userErr(http.StatusTooManyRequests, "Muitas tentativas erradas. Espere alguns minutos e tente de novo.")
	}
	return nil
}

func (s *Server) recordFailure(ctx context.Context, buckets ...string) error {
	for _, b := range buckets {
		if _, err := s.db.Exec(ctx, "insert into attempts (bucket) values ($1)", b); err != nil {
			return err
		}
	}
	_, err := s.db.Exec(ctx, "delete from attempts where at < now() - interval '1 day'")
	return err
}

type limit struct {
	bucket string
	max    int
	window time.Duration
}

func (s *Server) checkLimits(ctx context.Context, ls ...limit) error {
	for _, l := range ls {
		if err := s.rateLimited(ctx, l.bucket, l.max, l.window); err != nil {
			return err
		}
	}
	return nil
}

func (s *Server) failLimits(ctx context.Context, ls []limit, userErr error) error {
	bs := make([]string, len(ls))
	for i, l := range ls {
		bs[i] = l.bucket
	}
	if err := s.recordFailure(ctx, bs...); err != nil {
		return err
	}
	return userErr
}

type newDevice struct {
	DeviceName string `json:"deviceName"`
	Platform   string `json:"platform"`
	DeviceKey  string `json:"deviceKey"`
}

func (n *newDevice) validate() error {
	n.DeviceName = cleanName(n.DeviceName)
	switch n.Platform {
	case "android", "desktop", "web":
	default:
		n.Platform = ""
	}
	if !deviceKeyRe.MatchString(n.DeviceKey) {
		return userErr(http.StatusBadRequest, "Pedido inválido.")
	}
	return nil
}

func cleanName(n string) string {
	n = strings.Join(strings.Fields(n), " ")
	if n == "" {
		return "Aparelho"
	}
	for utf8.RuneCountInString(n) > 60 {
		_, size := utf8.DecodeLastRuneInString(n)
		n = n[:len(n)-size]
	}
	return n
}

func (s *Server) issueToken(ctx context.Context, q pgx.Tx, nd newDevice, ip string) (map[string]any, error) {
	token, hash, err := newToken()
	if err != nil {
		return nil, err
	}
	var id int64
	err = q.QueryRow(ctx,
		"insert into devices (token_hash, name, platform, device_key, last_ip) values ($1, $2, $3, $4, $5) returning id",
		hash, nd.DeviceName, nd.Platform, nd.DeviceKey, ip).Scan(&id)
	if err != nil {
		return nil, err
	}
	return map[string]any{"token": token, "device": map[string]any{"id": id, "name": nd.DeviceName}}, nil
}

// The setup code is read off a message and typed by hand, so case, spaces and dashes don't count.
func normalizeSetupCode(c string) string {
	return strings.ToUpper(strings.NewReplacer("-", "", " ", "").Replace(strings.TrimSpace(c)))
}

func validEmail(e string) (string, bool) {
	e = strings.ToLower(strings.TrimSpace(e))
	a, err := mail.ParseAddress(e)
	return e, err == nil && a.Address == e && len(e) <= 254
}

func validPassword(p string) error {
	if utf8.RuneCountInString(p) < minPassword || len(p) > 200 {
		return userErr(http.StatusBadRequest, "A senha precisa ter pelo menos 8 caracteres.")
	}
	return nil
}

func (s *Server) setup(w http.ResponseWriter, r *http.Request, _ *device) error {
	var req struct {
		SetupCode string `json:"setupCode"`
		Email     string `json:"email"`
		Password  string `json:"password"`
		newDevice
	}
	if err := readJSON(r, &req); err != nil {
		return err
	}
	ctx, ip := r.Context(), s.clientIP(r)
	ls := []limit{{"setup:" + ip, 5, time.Hour}, {"setup:all", 20, time.Hour}}
	if err := s.checkLimits(ctx, ls...); err != nil {
		return err
	}
	if subtle.ConstantTimeCompare([]byte(normalizeSetupCode(req.SetupCode)), []byte(normalizeSetupCode(s.cfg.SetupCode))) != 1 {
		return s.failLimits(ctx, ls, userErr(http.StatusForbidden, "Código de instalação errado."))
	}
	email, ok := validEmail(req.Email)
	if !ok {
		return userErr(http.StatusBadRequest, "Esse e-mail não é válido.")
	}
	if err := validPassword(req.Password); err != nil {
		return err
	}
	if err := req.validate(); err != nil {
		return err
	}
	hash, err := hashPassword(req.Password)
	if err != nil {
		return err
	}
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	tag, err := tx.Exec(ctx, "insert into account (email, password_hash) values ($1, $2) on conflict do nothing", email, hash)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return userErr(http.StatusConflict, "A conta da loja já foi criada. Toque em Entrar.")
	}
	out, err := s.issueToken(ctx, tx, req.newDevice, ip)
	if err != nil {
		return err
	}
	if err := s.logActivity(ctx, tx, out["device"].(map[string]any)["id"].(int64), ip, "setup", req.DeviceName); err != nil {
		return err
	}
	if err := tx.Commit(ctx); err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, out)
	return nil
}

func (s *Server) login(w http.ResponseWriter, r *http.Request, _ *device) error {
	var req struct {
		Email    string `json:"email"`
		Password string `json:"password"`
		newDevice
	}
	if err := readJSON(r, &req); err != nil {
		return err
	}
	if err := req.validate(); err != nil {
		return err
	}
	ctx, ip := r.Context(), s.clientIP(r)
	ls := []limit{{"login:" + ip, 10, 15 * time.Minute}, {"login:all", 50, time.Hour}}
	if err := s.checkLimits(ctx, ls...); err != nil {
		return err
	}
	var email, hash string
	err := s.db.QueryRow(ctx, "select email, password_hash from account").Scan(&email, &hash)
	if errors.Is(err, pgx.ErrNoRows) {
		return userErr(http.StatusNotFound, "A conta da loja ainda não foi criada.")
	}
	if err != nil {
		return err
	}
	given, _ := validEmail(req.Email)
	emailOK := subtle.ConstantTimeCompare([]byte(given), []byte(email)) == 1
	if !emailOK {
		hash = dummyHash
	}
	if !checkPassword(hash, req.Password) || !emailOK {
		if err := s.logActivity(ctx, s.db, 0, ip, "login-failed", req.DeviceName); err != nil {
			return err
		}
		return s.failLimits(ctx, ls, userErr(http.StatusUnauthorized, "E-mail ou senha errados."))
	}
	return s.finishSignIn(w, r, req.newDevice, "login")
}

func (s *Server) finishSignIn(w http.ResponseWriter, r *http.Request, nd newDevice, action string) error {
	ctx, ip := r.Context(), s.clientIP(r)
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	out, err := s.issueToken(ctx, tx, nd, ip)
	if err != nil {
		return err
	}
	if err := s.logActivity(ctx, tx, out["device"].(map[string]any)["id"].(int64), ip, action, nd.DeviceName); err != nil {
		return err
	}
	if err := tx.Commit(ctx); err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, out)
	return nil
}

// Pairing lets a new device join without typing the password on it, like linking WhatsApp Web.
func (s *Server) createPairingCode(w http.ResponseWriter, r *http.Request, d *device) error {
	ctx := r.Context()
	var recent int
	if err := s.db.QueryRow(ctx, "select count(*) from pairing_codes where created_by = $1 and expires_at > now() - interval '1 hour'", d.ID).Scan(&recent); err != nil {
		return err
	}
	if recent >= 10 {
		return userErr(http.StatusTooManyRequests, "Muitos códigos gerados. Espere um pouco.")
	}
	code, err := newPairingCode()
	if err != nil {
		return err
	}
	expires := s.now().Add(pairingTTL)
	if _, err := s.db.Exec(ctx, "insert into pairing_codes (code_hash, created_by, expires_at) values ($1, $2, $3)", codeHash(code), d.ID, expires); err != nil {
		return err
	}
	if _, err := s.db.Exec(ctx, "delete from pairing_codes where expires_at < now() - interval '1 day'"); err != nil {
		return err
	}
	if err := s.logActivity(ctx, s.db, d.ID, s.clientIP(r), "pairing-code", ""); err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, map[string]any{"code": code, "expiresAt": expires.UnixMilli()})
	return nil
}

func (s *Server) pair(w http.ResponseWriter, r *http.Request, _ *device) error {
	var req struct {
		Code string `json:"code"`
		newDevice
	}
	if err := readJSON(r, &req); err != nil {
		return err
	}
	if err := req.validate(); err != nil {
		return err
	}
	ctx, ip := r.Context(), s.clientIP(r)
	ls := []limit{{"pair:" + ip, 10, 15 * time.Minute}, {"pair:all", 50, time.Hour}}
	if err := s.checkLimits(ctx, ls...); err != nil {
		return err
	}
	var creator int64
	err := s.db.QueryRow(ctx,
		`update pairing_codes p set used_at = now()
		 from devices d
		 where p.code_hash = $1 and p.used_at is null and p.expires_at > now()
		   and d.id = p.created_by and d.revoked_at is null
		 returning p.created_by`, codeHash(normalizeCode(req.Code))).Scan(&creator)
	if errors.Is(err, pgx.ErrNoRows) {
		return s.failLimits(ctx, ls, userErr(http.StatusUnauthorized, "Código errado ou vencido. Gere outro no aparelho que já está conectado."))
	}
	if err != nil {
		return err
	}
	return s.finishSignIn(w, r, req.newDevice, "paired")
}

func (s *Server) logout(w http.ResponseWriter, r *http.Request, d *device) error {
	ctx := r.Context()
	if _, err := s.db.Exec(ctx, "update devices set revoked_at = now() where id = $1", d.ID); err != nil {
		return err
	}
	if err := s.logActivity(ctx, s.db, d.ID, s.clientIP(r), "logout", ""); err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, map[string]any{})
	return nil
}

// confirmPassword guards actions that a stolen, unlocked device shouldn't be able to take alone.
func (s *Server) confirmPassword(ctx context.Context, d *device, password string) error {
	ls := []limit{{"confirm:" + itoa(d.ID), 5, 15 * time.Minute}}
	if err := s.checkLimits(ctx, ls...); err != nil {
		return err
	}
	var hash string
	if err := s.db.QueryRow(ctx, "select password_hash from account").Scan(&hash); err != nil {
		return err
	}
	if !checkPassword(hash, password) {
		return s.failLimits(ctx, ls, userErr(http.StatusForbidden, "Senha errada."))
	}
	return nil
}

func (s *Server) listDevices(w http.ResponseWriter, r *http.Request, d *device) error {
	rows, err := s.db.Query(r.Context(),
		`select id, name, platform, created_at, last_seen_at, last_ip from devices
		 where revoked_at is null and last_seen_at > now() - $1::interval order by last_seen_at desc`, tokenIdle.String())
	if err != nil {
		return err
	}
	type item struct {
		ID        int64  `json:"id"`
		Name      string `json:"name"`
		Platform  string `json:"platform"`
		CreatedAt int64  `json:"createdAt"`
		LastSeen  int64  `json:"lastSeen"`
		LastIP    string `json:"lastIp"`
		Current   bool   `json:"current"`
	}
	list := []item{}
	for rows.Next() {
		var it item
		var created, seen time.Time
		if err := rows.Scan(&it.ID, &it.Name, &it.Platform, &created, &seen, &it.LastIP); err != nil {
			return err
		}
		it.CreatedAt, it.LastSeen, it.Current = created.UnixMilli(), seen.UnixMilli(), it.ID == d.ID
		list = append(list, it)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, map[string]any{"devices": list})
	return nil
}

func (s *Server) revokeDevice(w http.ResponseWriter, r *http.Request, d *device) error {
	var req struct {
		ID       int64  `json:"id"`
		Password string `json:"password"`
	}
	if err := readJSON(r, &req); err != nil {
		return err
	}
	ctx := r.Context()
	if err := s.confirmPassword(ctx, d, req.Password); err != nil {
		return err
	}
	var name string
	err := s.db.QueryRow(ctx, "update devices set revoked_at = now() where id = $1 and revoked_at is null returning name", req.ID).Scan(&name)
	if errors.Is(err, pgx.ErrNoRows) {
		return userErr(http.StatusNotFound, "Aparelho não encontrado.")
	}
	if err != nil {
		return err
	}
	if err := s.logActivity(ctx, s.db, d.ID, s.clientIP(r), "revoke", name); err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, map[string]any{})
	return nil
}

func (s *Server) renameDevice(w http.ResponseWriter, r *http.Request, d *device) error {
	var req struct {
		ID   int64  `json:"id"`
		Name string `json:"name"`
	}
	if err := readJSON(r, &req); err != nil {
		return err
	}
	tag, err := s.db.Exec(r.Context(), "update devices set name = $2 where id = $1 and revoked_at is null", req.ID, cleanName(req.Name))
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return userErr(http.StatusNotFound, "Aparelho não encontrado.")
	}
	writeJSON(w, http.StatusOK, map[string]any{})
	return nil
}

func (s *Server) changePassword(w http.ResponseWriter, r *http.Request, d *device) error {
	var req struct {
		Current       string `json:"current"`
		New           string `json:"new"`
		SignOutOthers bool   `json:"signOutOthers"`
	}
	if err := readJSON(r, &req); err != nil {
		return err
	}
	if err := validPassword(req.New); err != nil {
		return err
	}
	ctx := r.Context()
	if err := s.confirmPassword(ctx, d, req.Current); err != nil {
		return err
	}
	hash, err := hashPassword(req.New)
	if err != nil {
		return err
	}
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, "update account set password_hash = $1, password_changed_at = now()", hash); err != nil {
		return err
	}
	if req.SignOutOthers {
		if _, err := tx.Exec(ctx, "update devices set revoked_at = now() where id <> $1 and revoked_at is null", d.ID); err != nil {
			return err
		}
	}
	detail := ""
	if req.SignOutOthers {
		detail = "others signed out"
	}
	if err := s.logActivity(ctx, tx, d.ID, s.clientIP(r), "password", detail); err != nil {
		return err
	}
	if err := tx.Commit(ctx); err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, map[string]any{})
	return nil
}

func (s *Server) listActivity(w http.ResponseWriter, r *http.Request, _ *device) error {
	rows, err := s.db.Query(r.Context(),
		`select a.at, a.action, a.detail, a.ip, coalesce(d.name, '') from activity a
		 left join devices d on d.id = a.device_id order by a.id desc limit 100`)
	if err != nil {
		return err
	}
	type item struct {
		At     int64  `json:"at"`
		Action string `json:"action"`
		Detail string `json:"detail"`
		IP     string `json:"ip"`
		Device string `json:"device"`
	}
	list := []item{}
	for rows.Next() {
		var it item
		var at time.Time
		if err := rows.Scan(&at, &it.Action, &it.Detail, &it.IP, &it.Device); err != nil {
			return err
		}
		it.At = at.UnixMilli()
		list = append(list, it)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	if _, err := s.db.Exec(r.Context(), "delete from activity where at < now() - interval '1 year'"); err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, map[string]any{"activity": list})
	return nil
}
