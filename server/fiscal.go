package server

import (
	"context"
	"encoding/base64"

	"errors"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"

	"natalia/fiscal"
)

const (
	purposePFX      = "fiscal-certificate-pfx"
	purposePassword = "fiscal-certificate-password"
	maxSefazWait    = 50 * time.Second
)

var soapNameRe = regexp.MustCompile(`^[A-Za-z0-9]{1,64}$`)

type certCache struct {
	mu      sync.Mutex
	cert    *fiscal.Cert
	updated time.Time
}

// loadCert opens the stored certificate, reusing the parsed copy while the row is unchanged,
// so a busy instance doesn't decrypt the PFX on every signature.
func (s *Server) loadCert(ctx context.Context) (*fiscal.Cert, error) {
	var sealedPFX, sealedPassword []byte
	var updated time.Time
	err := s.db.QueryRow(ctx, "select pfx, password, updated_at from fiscal_certificate").Scan(&sealedPFX, &sealedPassword, &updated)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, &fiscal.Error{Msg: "Cadastre o certificado digital A1 em Ajustes › Nota fiscal."}
	}
	if err != nil {
		return nil, err
	}
	s.certs.mu.Lock()
	defer s.certs.mu.Unlock()
	if s.certs.cert != nil && s.certs.updated.Equal(updated) {
		return s.certs.cert, nil
	}
	pfx, err1 := open(s.cfg.MasterKey, purposePFX, sealedPFX)
	password, err2 := open(s.cfg.MasterKey, purposePassword, sealedPassword)
	if err1 != nil || err2 != nil {
		return nil, &fiscal.Error{Msg: "O certificado guardado no servidor não pôde ser lido. Cadastre o certificado de novo."}
	}
	c, err := fiscal.OpenCert(pfx, string(password))
	if err != nil {
		return nil, err
	}
	s.certs.cert, s.certs.updated = c, updated
	return c, nil
}

func certInfo(c *fiscal.Cert) map[string]any {
	return map[string]any{"holder": c.Holder, "cnpj": c.CNPJ, "validUntil": c.ValidUntil}
}

type fiscalRequest struct {
	Op              string `json:"op"`
	PFX             string `json:"pfx,omitempty"`
	CertPassword    string `json:"certPassword,omitempty"`
	AccountPassword string `json:"accountPassword,omitempty"`
	XML             string `json:"xml,omitempty"`
	Tag             string `json:"tag,omitempty"`
	Text            string `json:"text,omitempty"`
	URL             string `json:"url,omitempty"`
	Service         string `json:"service,omitempty"`
	Method          string `json:"method,omitempty"`
	Body            string `json:"body,omitempty"`
	Wait            int64  `json:"wait,omitempty"`
}

func (s *Server) fiscal(w http.ResponseWriter, r *http.Request, d *device) error {
	var req fiscalRequest
	if err := readJSON(r, &req); err != nil {
		return err
	}
	res, err := s.fiscalOp(r, d, &req)
	if err != nil {
		var fe *fiscal.Error
		var off *fiscal.Offline
		switch {
		case errors.As(err, &off):
			writeJSON(w, http.StatusBadGateway, map[string]any{"error": off.Msg, "offline": true, "maybe": off.Maybe})
			return nil
		case errors.As(err, &fe):
			writeJSON(w, http.StatusUnprocessableEntity, map[string]any{"error": fe.Msg})
			return nil
		}
		return err
	}
	writeJSON(w, http.StatusOK, res)
	return nil
}

func (s *Server) fiscalOp(r *http.Request, d *device, req *fiscalRequest) (any, error) {
	ctx, ip := r.Context(), s.clientIP(r)
	switch req.Op {
	case "certSave":
		// Whoever holds the certificate can sign as the company, so replacing it needs the password.
		if err := s.confirmPassword(ctx, d, req.AccountPassword); err != nil {
			return nil, err
		}
		pfx, err := base64.StdEncoding.DecodeString(req.PFX)
		if err != nil {
			return nil, &fiscal.Error{Msg: "Este arquivo não é um certificado digital A1 válido."}
		}
		c, err := fiscal.OpenCert(pfx, req.CertPassword)
		if err != nil {
			return nil, err
		}
		sealedPFX, err := seal(s.cfg.MasterKey, purposePFX, pfx)
		if err != nil {
			return nil, err
		}
		sealedPassword, err := seal(s.cfg.MasterKey, purposePassword, []byte(req.CertPassword))
		if err != nil {
			return nil, err
		}
		_, err = s.db.Exec(ctx,
			`insert into fiscal_certificate (pfx, password, holder, cnpj, valid_until) values ($1, $2, $3, $4, $5)
			 on conflict (id) do update set pfx = excluded.pfx, password = excluded.password, holder = excluded.holder,
			   cnpj = excluded.cnpj, valid_until = excluded.valid_until, updated_at = now()`,
			sealedPFX, sealedPassword, c.Holder, c.CNPJ, c.ValidUntil)
		if err != nil {
			return nil, err
		}
		if err := s.logActivity(ctx, s.db, d.ID, ip, "cert-save", c.Holder); err != nil {
			return nil, err
		}
		return certInfo(c), nil
	case "certDelete":
		if err := s.confirmPassword(ctx, d, req.AccountPassword); err != nil {
			return nil, err
		}
		if _, err := s.db.Exec(ctx, "delete from fiscal_certificate"); err != nil {
			return nil, err
		}
		if err := s.logActivity(ctx, s.db, d.ID, ip, "cert-delete", ""); err != nil {
			return nil, err
		}
		return map[string]any{}, nil
	case "certInfo":
		// Only the stored metadata: listing doesn't need the key opened.
		var holder, cnpj string
		var valid int64
		err := s.db.QueryRow(ctx, "select holder, cnpj, valid_until from fiscal_certificate").Scan(&holder, &cnpj, &valid)
		if errors.Is(err, pgx.ErrNoRows) {
			return map[string]any{"none": true}, nil
		}
		if err != nil {
			return nil, err
		}
		return map[string]any{"holder": holder, "cnpj": cnpj, "validUntil": valid}, nil
	case "sign":
		c, err := s.loadCert(ctx)
		if err != nil {
			return nil, err
		}
		x, digest, err := fiscal.Sign(req.XML, req.Tag, c)
		if err != nil {
			return nil, err
		}
		return map[string]any{"xml": x, "digest": digest}, nil
	case "signText":
		c, err := s.loadCert(ctx)
		if err != nil {
			return nil, err
		}
		sig, err := fiscal.SignText(req.Text, c)
		if err != nil {
			return nil, err
		}
		return map[string]any{"signature": sig}, nil
	case "soap":
		// The certificate authenticates as the company, so it only ever goes to SEFAZ hosts.
		if !sefazURL(req.URL) || !soapNameRe.MatchString(req.Service) || !soapNameRe.MatchString(req.Method) {
			return nil, &fiscal.Error{Msg: "Endereço da SEFAZ inválido."}
		}
		c, err := s.loadCert(ctx)
		if err != nil {
			return nil, err
		}
		wait := 30 * time.Second
		if req.Wait > 0 {
			wait = time.Duration(req.Wait) * time.Millisecond
		}
		wait = min(wait, maxSefazWait)
		x, err := fiscal.Send(c, fiscal.Roots(), req.URL, req.Service, req.Method, req.Body, wait)
		if err != nil {
			return nil, err
		}
		return map[string]any{"xml": x}, nil
	}
	return nil, userErr(http.StatusBadRequest, "Operação desconhecida.")
}

func sefazURL(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.User != nil || u.Port() != "" && u.Port() != "443" {
		return false
	}
	h := strings.ToLower(u.Hostname())
	return strings.HasSuffix(h, ".gov.br")
}
