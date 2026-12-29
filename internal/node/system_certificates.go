package node

import (
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/x509"
	"encoding/hex"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"hostingnative/internal/systemview"
)

const systemCertificateLimit = 64 * 1024

func collectSystemCertificates(ctx context.Context) []systemview.Section {
	return collectSystemCertificatesWithReader(ctx, readSystemCertificate, time.Now())
}

func readSystemCertificate(ctx context.Context, path string) ([]byte, error) {
	// Keep the allowlist at the I/O boundary, including for internal callers.
	if path != "/etc/hosting-native/public-tls/current/fullchain.pem" && path != "/etc/hosting-native/tls/cert.pem" {
		return nil, errors.New("certificate path is not allowed")
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	info, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Size() > systemCertificateLimit {
		return nil, errors.New("certificate is not a regular file within the size limit")
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	info, err = f.Stat()
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, errors.New("certificate is not a regular file")
	}
	data, err := io.ReadAll(io.LimitReader(f, systemCertificateLimit+1))
	if err != nil {
		return nil, err
	}
	if len(data) > systemCertificateLimit {
		return nil, errors.New("certificate exceeds 64 KiB limit")
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return data, nil
}

func collectSystemCertificatesWithReader(ctx context.Context, read func(context.Context, string) ([]byte, error), now time.Time) []systemview.Section {
	sections := make([]systemview.Section, 0, 2)
	for i, path := range []string{"/etc/hosting-native/public-tls/current/fullchain.pem", "/etc/hosting-native/tls/cert.pem"} {
		section := systemview.Section{ID: fmt.Sprintf("certificates-%d", i+1), Title: []string{"Public TLS certificate chain", "Node TLS certificate"}[i], Status: "unavailable", Columns: []string{"Certificate", "Field", "Value"}, Rows: [][]string{}, Note: path + "; metadata only; trust and hostname verification are not performed."}
		data, err := read(ctx, path)
		if err != nil {
			message := "unavailable: certificate could not be read"
			if errors.Is(err, os.ErrNotExist) {
				message = "unavailable: certificate file missing"
			}
			if ctx.Err() != nil {
				message = "unavailable: collection canceled or timed out"
			}
			section.Rows = append(section.Rows, []string{"", "Status", message})
		} else {
			parseSystemCertificates(&section, data, now)
		}
		sections = append(sections, section)
	}
	return sections
}

func parseSystemCertificates(section *systemview.Section, data []byte, now time.Time) {
	if len(data) > systemCertificateLimit {
		section.Note += " Unavailable: file exceeds 64 KiB limit."
		return
	}
	count, incomplete := 0, false
	for len(bytes.TrimSpace(data)) > 0 {
		data = bytes.TrimSpace(data)
		if count == 8 {
			incomplete = true
			break
		}
		// pem.Decode otherwise skips leading malformed or unrelated content.
		if !bytes.HasPrefix(data, []byte("-----BEGIN CERTIFICATE-----")) {
			incomplete = true
			break
		}
		block, rest := pem.Decode(data)
		if block == nil || block.Type != "CERTIFICATE" || len(block.Headers) != 0 {
			incomplete = true
			break
		}
		cert, err := x509.ParseCertificate(block.Bytes)
		if err != nil {
			incomplete = true
			break
		}
		count++
		status := "valid (date range only)"
		if now.Before(cert.NotBefore) {
			status = "not yet valid"
			incomplete = true
		}
		if !now.Before(cert.NotAfter) {
			status = "expired"
			incomplete = true
		}
		sans := append([]string{}, cert.DNSNames...)
		for _, ip := range cert.IPAddresses {
			sans = append(sans, ip.String())
		}
		sans = append(sans, cert.EmailAddresses...)
		for _, uri := range cert.URIs {
			sans = append(sans, uri.String())
		}
		sum := sha256.Sum256(cert.Raw)
		fields := [][2]string{
			{"Subject", cert.Subject.String()}, {"Issuer", cert.Issuer.String()}, {"SAN", strings.Join(sans, ", ")},
			{"Valid from (UTC)", cert.NotBefore.UTC().Format(time.RFC3339)}, {"Valid until (UTC)", cert.NotAfter.UTC().Format(time.RFC3339)},
			{"Expiry", fmt.Sprintf("%.1f days remaining", cert.NotAfter.Sub(now).Hours()/24)}, {"Status", status}, {"SHA256", hex.EncodeToString(sum[:])},
		}
		for _, field := range fields {
			section.Rows = append(section.Rows, []string{fmt.Sprint(count), field[0], systemInspectionText(field[1])})
		}
		data = rest
	}
	if count == 0 {
		section.Note += " Unavailable: no parseable PEM certificate."
		section.Rows = append(section.Rows, []string{"", "Status", "unavailable: missing or malformed PEM certificate"})
		return
	}
	section.Status = "ok"
	if incomplete {
		section.Status = "partial"
		section.Note += " Partial: expired or not-yet-valid certificate, malformed content, or more than eight certificates; inspect reported validity and source file."
	}
}
