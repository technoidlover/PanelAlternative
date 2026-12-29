package node

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/hex"
	"encoding/pem"
	"math/big"
	"net"
	"os"
	"strings"
	"testing"
	"time"
)

func makeInspectionCertificate(t *testing.T, start, end time.Time) ([]byte, []byte) {
	t.Helper()
	pub, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	template := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "example.test"}, DNSNames: []string{"example.test", "www.example.test"}, IPAddresses: []net.IP{net.ParseIP("127.0.0.1")}, NotBefore: start, NotAfter: end}
	der, err := x509.CreateCertificate(rand.Reader, template, template, pub, key)
	if err != nil {
		t.Fatal(err)
	}
	return pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), der
}

func TestSystemCertificateMetadataAndValidity(t *testing.T) {
	now := time.Date(2026, 12, 13, 0, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		name             string
		start, end       time.Time
		status, validity string
	}{
		{"valid", now.Add(-time.Hour), now.Add(24 * time.Hour), "ok", "valid (date range only)"},
		{"expired", now.Add(-48 * time.Hour), now.Add(-time.Hour), "partial", "expired"},
		{"not yet valid", now.Add(time.Hour), now.Add(48 * time.Hour), "partial", "not yet valid"},
		{"expiry boundary", now.Add(-time.Hour), now, "partial", "expired"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			data, der := makeInspectionCertificate(t, tc.start, tc.end)
			sections := collectSystemCertificatesWithReader(context.Background(), func(_ context.Context, path string) ([]byte, error) {
				if path != "/etc/hosting-native/public-tls/current/fullchain.pem" && path != "/etc/hosting-native/tls/cert.pem" {
					t.Fatal("unexpected path", path)
				}
				return data, nil
			}, now)
			for _, section := range sections {
				if section.Status != tc.status || len(section.Rows) != 8 {
					t.Fatalf("unexpected certificate: %+v", section)
				}
				fields := map[string]string{}
				for _, row := range section.Rows {
					fields[row[1]] = row[2]
				}
				sum := sha256.Sum256(der)
				if fields["Status"] != tc.validity || fields["SHA256"] != hex.EncodeToString(sum[:]) || fields["Subject"] != "CN=example.test" || fields["Issuer"] != "CN=example.test" || fields["SAN"] != "example.test, www.example.test, 127.0.0.1" || fields["Valid until (UTC)"] != tc.end.Format(time.RFC3339) {
					t.Fatal(fields)
				}
			}
			validateInspectionSections(t, "certificates", sections)
		})
	}
}

func TestSystemCertificateMalformedAndLimits(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Second)
	valid, _ := makeInspectionCertificate(t, now.Add(-time.Hour), now.Add(time.Hour))
	for _, tc := range []struct {
		name   string
		data   []byte
		status string
		rows   int
	}{
		{"empty", nil, "unavailable", 1},
		{"malformed pem", []byte("-----BEGIN CERTIFICATE-----\nbad\n"), "unavailable", 1},
		{"malformed der", pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: []byte("bad")}), "unavailable", 1},
		{"non certificate", pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: []byte("secret")}), "unavailable", 1},
		{"trailing junk", append(append([]byte{}, valid...), []byte("junk")...), "partial", 8},
		{"oversized", []byte(strings.Repeat("x", systemCertificateLimit+1)), "unavailable", 0},
		{"chain cap", []byte(strings.Repeat(string(valid), 9)), "partial", 64},
	} {
		t.Run(tc.name, func(t *testing.T) {
			sections := collectSystemCertificatesWithReader(context.Background(), func(context.Context, string) ([]byte, error) { return tc.data, nil }, now)
			if sections[0].Status != tc.status || len(sections[0].Rows) != tc.rows {
				t.Fatalf("unexpected response %+v", sections[0])
			}
			validateInspectionSections(t, "certificates", sections)
		})
	}
}

func TestSystemCertificateMissingAndPathAllowlist(t *testing.T) {
	sections := collectSystemCertificatesWithReader(context.Background(), func(context.Context, string) ([]byte, error) { return nil, os.ErrNotExist }, time.Now())
	for _, section := range sections {
		if section.Status != "unavailable" || !strings.Contains(section.Rows[0][2], "missing") {
			t.Fatal(section)
		}
	}
	validateInspectionSections(t, "certificates", sections)
	if _, err := readSystemCertificate(context.Background(), "/etc/hosting-native/tls/privatekey.pem"); err == nil {
		t.Fatal("non-allowlisted path accepted")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := readSystemCertificate(ctx, "/etc/hosting-native/tls/cert.pem"); err != context.Canceled {
		t.Fatalf("cancellation ignored: %v", err)
	}
}
