package server

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"regexp"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
)

var syncKinds = map[string]bool{
	"produtos": true, "clientes": true, "vendas": true, "pagamentos": true, "fornecedores": true,
	"entradas": true, "ajustes": true, "caixa": true, "notas": true, "inutil": true,
	"cfg": true, "disp": true, "foto": true, "xml": true,
}

var recordIDRe = regexp.MustCompile(`^[A-Za-z0-9._:-]{1,128}$`)

const (
	maxPush      = 500
	pullBudget   = 3 << 20
	pullPageRows = 500
	// Clients stamp records with their own clock; a phone set years ahead would win every
	// conflict forever, so timestamps from the future are capped.
	maxClockSkew = 10 * time.Minute
	// One lock serializes writers, so versions become visible in order and a reader's cursor
	// never skips a row that commits later with a lower version.
	syncLockKey = 7_301_955
)

type pushRecord struct {
	Kind    string          `json:"kind"`
	ID      string          `json:"id"`
	Data    json.RawMessage `json:"data"`
	M       int64           `json:"m"`
	Deleted bool            `json:"deleted"`
}

type pulledRecord struct {
	Kind      string          `json:"kind"`
	ID        string          `json:"id"`
	Data      json.RawMessage `json:"data"`
	M         int64           `json:"m"`
	Deleted   bool            `json:"deleted"`
	Device    string          `json:"device"`
	Version   int64           `json:"version"`
	UpdatedAt int64           `json:"updatedAt"`
}

func itoa(n int64) string { return strconv.FormatInt(n, 10) }

func (s *Server) validatePush(recs []pushRecord, d *device) error {
	if len(recs) > maxPush {
		return userErr(http.StatusBadRequest, "Envio grande demais.")
	}
	ceiling := s.now().Add(maxClockSkew).UnixMilli()
	bad := userErr(http.StatusBadRequest, "Registro inválido.")
	for i := range recs {
		r := &recs[i]
		if !syncKinds[r.Kind] || !recordIDRe.MatchString(r.ID) || r.M <= 0 {
			return bad
		}
		if r.Kind == "cfg" && r.ID != "loja" && r.ID != "fiscal" {
			return bad
		}
		// A device describes only itself; this keeps one device from rewriting another's série.
		if r.Kind == "disp" && r.ID != d.Key {
			return userErr(http.StatusForbidden, "Registro de outro aparelho.")
		}
		if r.M > ceiling {
			r.M = ceiling
		}
		null := len(r.Data) == 0 || bytes.Equal(bytes.TrimSpace(r.Data), []byte("null"))
		if r.Deleted {
			r.Data = nil
		} else if null || !json.Valid(r.Data) {
			return bad
		}
	}
	return nil
}

type existing struct {
	data    []byte
	m       int64
	deleted bool
}

func (s *Server) sync(w http.ResponseWriter, r *http.Request, d *device) error {
	var req struct {
		Since int64        `json:"since"`
		Push  []pushRecord `json:"push"`
	}
	if err := readJSON(r, &req); err != nil {
		return err
	}
	if err := s.validatePush(req.Push, d); err != nil {
		return err
	}
	ctx := r.Context()
	if len(req.Push) > 0 {
		if err := s.applyPush(ctx, req.Push, d); err != nil {
			return err
		}
	}
	if req.Since < 0 {
		// A device that just replaced the cloud's data only needs where the log ends and who the
		// other devices are (their note series), not the tombstones in between.
		recs, cursor, err := s.devicesAndEnd(ctx)
		if err != nil {
			return err
		}
		writeJSON(w, http.StatusOK, map[string]any{"records": recs, "cursor": cursor, "more": false})
		return nil
	}
	recs, cursor, more, err := s.pull(ctx, req.Since)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, map[string]any{"records": recs, "cursor": cursor, "more": more})
	return nil
}

func (s *Server) applyPush(ctx context.Context, push []pushRecord, d *device) error {
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, "select pg_advisory_xact_lock($1)", syncLockKey); err != nil {
		return err
	}
	kinds, ids := make([]string, len(push)), make([]string, len(push))
	for i, p := range push {
		kinds[i], ids[i] = p.Kind, p.ID
	}
	rows, err := tx.Query(ctx,
		`select r.kind, r.id, r.data, r.m, r.deleted from records r
		 join unnest($1::text[], $2::text[]) as k(kind, id) on r.kind = k.kind and r.id = k.id`, kinds, ids)
	if err != nil {
		return err
	}
	cur := map[[2]string]existing{}
	for rows.Next() {
		var k, id string
		var e existing
		if err := rows.Scan(&k, &id, &e.data, &e.m, &e.deleted); err != nil {
			return err
		}
		cur[[2]string{k, id}] = e
	}
	if err := rows.Err(); err != nil {
		return err
	}
	const upsert = `insert into records (kind, id, data, m, deleted, device_key, version, updated_at)
		values ($1, $2, $3::jsonb, $4, $5, $6, nextval('records_version'), now())
		on conflict (kind, id) do update set data = excluded.data, m = excluded.m, deleted = excluded.deleted,
		  device_key = excluded.device_key, version = excluded.version, updated_at = excluded.updated_at`
	batch := &pgx.Batch{}
	for _, p := range push {
		key := [2]string{p.Kind, p.ID}
		e, found := cur[key]
		data := []byte(p.Data)
		switch {
		case !found || e.m <= p.M:
			if found && p.Kind == "produtos" && !p.Deleted && !e.deleted {
				data = mergeStock(e.data, data)
			}
		case p.Kind == "produtos" && !p.Deleted && !e.deleted:
			// An older edit of a product still carries this device's stock movements.
			merged := mergeStock(data, e.data)
			if jsonEqual(merged, e.data) {
				continue
			}
			batch.Queue(`update records set data = $3::jsonb, version = nextval('records_version'), updated_at = now() where kind = $1 and id = $2`, p.Kind, p.ID, string(merged))
			cur[key] = existing{merged, e.m, false}
			continue
		default:
			continue
		}
		var arg any
		if !p.Deleted {
			arg = string(data)
		}
		batch.Queue(upsert, p.Kind, p.ID, arg, p.M, p.Deleted, d.Key)
		cur[key] = existing{data, p.M, p.Deleted}
	}
	if batch.Len() > 0 {
		if err := tx.SendBatch(ctx, batch).Close(); err != nil {
			return err
		}
	}
	return tx.Commit(ctx)
}

func (s *Server) pull(ctx context.Context, since int64) ([]pulledRecord, int64, bool, error) {
	rows, err := s.db.Query(ctx,
		`select kind, id, data, m, deleted, device_key, version, updated_at from records
		 where version > $1 order by version limit $2`, since, pullPageRows)
	if err != nil {
		return nil, since, false, err
	}
	defer rows.Close()
	out := []pulledRecord{}
	size, cursor, more := 0, since, false
	for rows.Next() {
		var p pulledRecord
		var data []byte
		var at time.Time
		if err := rows.Scan(&p.Kind, &p.ID, &data, &p.M, &p.Deleted, &p.Device, &p.Version, &at); err != nil {
			return nil, since, false, err
		}
		if len(out) > 0 && size+len(data) > pullBudget {
			more = true
			break
		}
		if data != nil {
			p.Data = data
		}
		p.UpdatedAt = at.UnixMilli()
		size += len(data) + 120
		out = append(out, p)
		cursor = p.Version
	}
	if err := rows.Err(); err != nil {
		return nil, since, false, err
	}
	if len(out) == pullPageRows {
		more = true
	}
	return out, cursor, more, nil
}

func (s *Server) devicesAndEnd(ctx context.Context) ([]pulledRecord, int64, error) {
	tx, err := s.db.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		return nil, 0, err
	}
	defer tx.Rollback(ctx)
	var cursor int64
	if err := tx.QueryRow(ctx, "select coalesce(max(version), 0) from records").Scan(&cursor); err != nil {
		return nil, 0, err
	}
	rows, err := tx.Query(ctx, "select id, data, m, device_key, version, updated_at from records where kind = 'disp' and not deleted")
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	out := []pulledRecord{}
	for rows.Next() {
		p := pulledRecord{Kind: "disp"}
		var at time.Time
		if err := rows.Scan(&p.ID, &p.Data, &p.M, &p.Device, &p.Version, &at); err != nil {
			return nil, 0, err
		}
		p.UpdatedAt = at.UnixMilli()
		out = append(out, p)
	}
	return out, cursor, rows.Err()
}

func (s *Server) cloudState(w http.ResponseWriter, r *http.Request, _ *device) error {
	var has bool
	if err := s.db.QueryRow(r.Context(), "select exists(select 1 from records where kind <> 'disp' and not deleted)").Scan(&has); err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, map[string]any{"empty": !has})
	return nil
}

// wipe turns every record into a tombstone instead of deleting rows, so the other devices
// also drop what the uploading device is replacing.
func (s *Server) wipe(w http.ResponseWriter, r *http.Request, d *device) error {
	var req struct {
		Password string `json:"password"`
		At       int64  `json:"at"`
	}
	if err := readJSON(r, &req); err != nil {
		return err
	}
	ctx := r.Context()
	if err := s.confirmPassword(ctx, d, req.Password); err != nil {
		return err
	}
	// The tombstones carry the caller's clock so that its own upload, stamped right after, wins.
	at := req.At
	if ceiling := s.now().Add(maxClockSkew).UnixMilli(); at <= 0 || at > ceiling {
		at = s.now().UnixMilli()
	}
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, "select pg_advisory_xact_lock($1)", syncLockKey); err != nil {
		return err
	}
	tag, err := tx.Exec(ctx,
		`update records set data = null, deleted = true, m = $1, device_key = $2,
		   version = nextval('records_version'), updated_at = now()
		 where kind <> 'disp' and not deleted`, at, d.Key)
	if err != nil {
		return err
	}
	if err := s.logActivity(ctx, tx, d.ID, s.clientIP(r), "wipe", itoa(tag.RowsAffected())+" records"); err != nil {
		return err
	}
	if err := tx.Commit(ctx); err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, map[string]any{})
	return nil
}

// mergeStock returns b with the per-device stock counters of a and b combined, keeping for each
// device the entry with the higher version, and estoque recomputed from them.
// Field names are the app's stored format.
func mergeStock(a, b []byte) []byte {
	var bm map[string]json.RawMessage
	if json.Unmarshal(b, &bm) != nil || bm == nil {
		return b
	}
	var am map[string]json.RawMessage
	if json.Unmarshal(a, &am) != nil || am == nil {
		return b
	}
	aed, ok := stockEntries(am["ed"])
	if !ok {
		return b
	}
	bed, _ := stockEntries(bm["ed"])
	merged := map[string][2]float64{}
	for k, v := range bed {
		merged[k] = v
	}
	for k, v := range aed {
		if cur, ok := merged[k]; !ok || cur[1] < v[1] {
			merged[k] = v
		}
	}
	var base float64
	json.Unmarshal(bm["eb"], &base)
	total := base
	for _, v := range merged {
		total += v[0]
	}
	ed, _ := json.Marshal(merged)
	est, _ := json.Marshal(total)
	bm["ed"], bm["estoque"] = ed, est
	out, err := json.Marshal(bm)
	if err != nil {
		return b
	}
	return out
}

func stockEntries(raw json.RawMessage) (map[string][2]float64, bool) {
	var m map[string][]float64
	if len(raw) == 0 || json.Unmarshal(raw, &m) != nil || m == nil {
		return nil, false
	}
	out := make(map[string][2]float64, len(m))
	for k, v := range m {
		if len(v) == 2 {
			out[k] = [2]float64{v[0], v[1]}
		}
	}
	return out, true
}

func jsonEqual(a, b []byte) bool {
	var x, y any
	if json.Unmarshal(a, &x) != nil || json.Unmarshal(b, &y) != nil {
		return false
	}
	xb, _ := json.Marshal(x)
	yb, _ := json.Marshal(y)
	return bytes.Equal(xb, yb)
}
