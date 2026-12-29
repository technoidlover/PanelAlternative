package node

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"errors"
	"io"
	"net/http"
	"net/netip"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"time"
)

const tlsCSRRoot = "/var/lib/hosting-native-tls-requests"

var tlsCSRID = regexp.MustCompile(`^csr_[a-f0-9]{24}$`)
var tlsCSRBusy = make(chan struct{}, 1)
var errTLSCSRConflict = errors.New("CSR request conflicts or has an uncertain journal")

type TLSCSRRequest struct {
	ID       string `json:"id"`
	Hostname string `json:"hostname"`
}

// TLSCSRResult contains public material only. SHA256 fingerprints the CSR DER.
type TLSCSRResult struct {
	ID        string `json:"id"`
	Hostname  string `json:"hostname"`
	Algorithm string `json:"algorithm"`
	CSRPEM    string `json:"csr_pem"`
	SHA256    string `json:"sha256"`
	CreatedAt string `json:"created_at"`
}

func ValidTLSCSRHostname(name string) bool {
	_, err := netip.ParseAddr(name)
	return err != nil && ValidDNSZoneName(name)
}

// DecodeTLSCSRObject accepts exactly the named, case-sensitive string fields.
// Duplicate fields, null values, unknown keys and trailing JSON are rejected.
func DecodeTLSCSRObject(raw []byte, fields ...string) (map[string]string, error) {
	d := json.NewDecoder(bytes.NewReader(raw))
	t, err := d.Token()
	if err != nil || t != json.Delim('{') {
		return nil, ErrInvalidInput
	}
	allowed := map[string]bool{}
	for _, f := range fields {
		allowed[f] = true
	}
	out := map[string]string{}
	for d.More() {
		t, err = d.Token()
		key, ok := t.(string)
		if err != nil || !ok || !allowed[key] {
			return nil, ErrInvalidInput
		}
		if _, exists := out[key]; exists {
			return nil, ErrInvalidInput
		}
		var v any
		if d.Decode(&v) != nil {
			return nil, ErrInvalidInput
		}
		value, ok := v.(string)
		if !ok {
			return nil, ErrInvalidInput
		}
		out[key] = value
	}
	t, err = d.Token()
	if err != nil || t != json.Delim('}') || len(out) != len(fields) || d.Decode(new(any)) != io.EOF {
		return nil, ErrInvalidInput
	}
	return out, nil
}

func ValidateTLSCSRResult(v TLSCSRResult, id, hostname string) error {
	if !tlsCSRID.MatchString(id) || !ValidTLSCSRHostname(hostname) || v.ID != id || v.Hostname != hostname || v.Algorithm != "ECDSA-P256" || len(v.CSRPEM) > 8192 {
		return ErrInvalidInput
	}
	if _, err := time.Parse(time.RFC3339, v.CreatedAt); err != nil {
		return ErrInvalidInput
	}
	b, rest := pem.Decode([]byte(v.CSRPEM))
	if b == nil || b.Type != "CERTIFICATE REQUEST" || len(b.Headers) != 0 || len(rest) != 0 {
		return ErrInvalidInput
	}
	if !bytes.Equal(pem.EncodeToMemory(b), []byte(v.CSRPEM)) {
		return ErrInvalidInput
	}
	csr, err := x509.ParseCertificateRequest(b.Bytes)
	if err != nil || csr.CheckSignature() != nil || csr.Subject.CommonName != hostname || len(csr.DNSNames) != 1 || csr.DNSNames[0] != hostname || len(csr.IPAddresses) != 0 || len(csr.EmailAddresses) != 0 || len(csr.URIs) != 0 || len(csr.Extensions) != 1 {
		return ErrInvalidInput
	}
	key, ok := csr.PublicKey.(*ecdsa.PublicKey)
	if !ok || key.Curve != elliptic.P256() || csr.SignatureAlgorithm != x509.ECDSAWithSHA256 {
		return ErrInvalidInput
	}
	sum := sha256.Sum256(b.Bytes)
	if v.SHA256 != hex.EncodeToString(sum[:]) {
		return ErrInvalidInput
	}
	return nil
}

type tlsCSRManager struct{ root string }

func newTLSCSRManager(root string) *tlsCSRManager { return &tlsCSRManager{root: root} }

// RegisterTLSCSRRoutes must be mounted behind the node agent authentication.
func RegisterTLSCSRRoutes(mux *http.ServeMux)             { mux.HandleFunc("POST /v1/tls/csr", handleTLSCSR) }
func handleTLSCSR(w http.ResponseWriter, r *http.Request) { newTLSCSRManager(tlsCSRRoot).serve(w, r) }
func (m *tlsCSRManager) serve(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", "POST")
		writeError(w, 405, "POST required")
		return
	}
	if r.URL.RawQuery != "" || r.URL.ForceQuery {
		writeError(w, 400, "query parameters not accepted")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 65536)
	// Retain the common JSON content-type, size and trailing-object checks.
	var raw json.RawMessage
	if status, err := decodeStrictJSON(w, r, &raw); err != nil {
		writeError(w, status, "invalid CSR request")
		return
	}
	in, err := DecodeTLSCSRObject(raw, "id", "hostname")
	if err != nil {
		writeError(w, 400, "exact id and hostname required")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	out, err := m.generate(ctx, TLSCSRRequest{ID: in["id"], Hostname: in["hostname"]})
	if err != nil {
		status := 503
		if errors.Is(err, ErrInvalidInput) {
			status = 400
		}
		if errors.Is(err, errTLSCSRConflict) || errors.Is(err, ErrOwnershipViolation) {
			status = 409
		}
		if errors.Is(err, ErrUnsupportedOS) {
			status = 501
		}
		writeError(w, status, "CSR unavailable; retry only with the same request identity")
		return
	}
	writeJSON(w, 200, out)
}

func tlsCSRRead(path string) ([]byte, error) {
	f, err := backupOpen(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, 16385))
	if err != nil {
		return nil, err
	}
	if len(b) > 16384 {
		return nil, errTLSCSRConflict
	}
	return b, nil
}

func (m *tlsCSRManager) generate(ctx context.Context, in TLSCSRRequest) (TLSCSRResult, error) {
	var out TLSCSRResult
	if !tlsCSRID.MatchString(in.ID) || !ValidTLSCSRHostname(in.Hostname) {
		return out, ErrInvalidInput
	}
	if runtime.GOOS != "linux" {
		return out, ErrUnsupportedOS
	}
	select {
	case tlsCSRBusy <- struct{}{}:
		defer func() { <-tlsCSRBusy }()
	case <-ctx.Done():
		return out, ctx.Err()
	}
	if err := ctx.Err(); err != nil {
		return out, err
	}
	if err := backupSecureRoot(m.root); err != nil {
		return out, err
	}
	base := filepath.Join(m.root, in.ID)
	if raw, err := tlsCSRRead(base + ".ready.json"); err == nil {
		d := json.NewDecoder(bytes.NewReader(raw))
		d.DisallowUnknownFields()
		if d.Decode(&out) != nil || d.Decode(new(any)) != io.EOF || ValidateTLSCSRResult(out, in.ID, in.Hostname) != nil {
			return TLSCSRResult{}, errTLSCSRConflict
		}
		pub, e := tlsCSRRead(base + ".csr.pem")
		if e != nil || string(pub) != out.CSRPEM {
			return TLSCSRResult{}, errTLSCSRConflict
		}
		private, e := tlsCSRRead(base + ".key.pem")
		if e != nil {
			return TLSCSRResult{}, errTLSCSRConflict
		}
		block, rest := pem.Decode(private)
		if block == nil || block.Type != "EC PRIVATE KEY" || len(rest) != 0 {
			return TLSCSRResult{}, errTLSCSRConflict
		}
		key, e := x509.ParseECPrivateKey(block.Bytes)
		if e != nil {
			return TLSCSRResult{}, errTLSCSRConflict
		}
		csrBlock, _ := pem.Decode(pub)
		csr, _ := x509.ParseCertificateRequest(csrBlock.Bytes)
		public, ok := csr.PublicKey.(*ecdsa.PublicKey)
		if !ok || !key.PublicKey.Equal(public) {
			return TLSCSRResult{}, errTLSCSRConflict
		}
		return out, nil
	} else if !os.IsNotExist(err) {
		return out, err
	}
	// Any artifact without a ready manifest is uncertain. Never replace its key.
	for _, suffix := range []string{".pending.json", ".key.pem", ".csr.pem"} {
		if _, err := os.Lstat(base + suffix); !os.IsNotExist(err) {
			return out, errTLSCSRConflict
		}
	}
	dir, err := os.Open(m.root)
	if err != nil {
		return out, err
	}
	entries, err := dir.Readdirnames(4097)
	dir.Close()
	if err != nil && err != io.EOF {
		return out, err
	}
	if len(entries) >= 4096 {
		return out, errors.New("CSR storage capacity reached")
	}
	// O_EXCL also arbitrates independent agent processes. A crash leaves a
	// durable reservation, so replay cannot silently generate another key.
	f, err := os.OpenFile(base+".pending.json", os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return out, errTLSCSRConflict
	}
	reservation, _ := json.Marshal(in)
	_, err = f.Write(reservation)
	if err == nil {
		err = f.Sync()
	}
	closeErr := f.Close()
	if err == nil {
		err = closeErr
	}
	if err == nil {
		err = backupSync(m.root)
	}
	if err != nil {
		return out, err
	}
	if err = ctx.Err(); err != nil {
		return out, err
	}
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return out, err
	}
	der, err := x509.CreateCertificateRequest(rand.Reader, &x509.CertificateRequest{Subject: pkix.Name{CommonName: in.Hostname}, DNSNames: []string{in.Hostname}}, key)
	if err != nil {
		return out, err
	}
	keyDER, err := x509.MarshalECPrivateKey(key)
	if err != nil {
		return out, err
	}
	sum := sha256.Sum256(der)
	out = TLSCSRResult{ID: in.ID, Hostname: in.Hostname, Algorithm: "ECDSA-P256", CSRPEM: string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE REQUEST", Bytes: der})), SHA256: hex.EncodeToString(sum[:]), CreatedAt: time.Now().UTC().Format(time.RFC3339)}
	if err = ValidateTLSCSRResult(out, in.ID, in.Hostname); err != nil {
		return TLSCSRResult{}, err
	}
	if err = backupPublish(m.root, base+".key.pem", pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyDER})); err != nil {
		return TLSCSRResult{}, err
	}
	if err = backupPublish(m.root, base+".csr.pem", []byte(out.CSRPEM)); err != nil {
		return TLSCSRResult{}, err
	}
	if err = ctx.Err(); err != nil {
		return TLSCSRResult{}, err
	}
	ready, _ := json.Marshal(out)
	if err = backupPublish(m.root, base+".ready.json", ready); err != nil {
		return TLSCSRResult{}, err
	}
	return out, nil
}
