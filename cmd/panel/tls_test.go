package main

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"math/big"
	"net"
	"os"
	"path/filepath"
	"testing"
	"time"
)

type panelTLSTestPair struct {
	certPath, keyPath string
	leaf              *x509.Certificate
	roots             *x509.CertPool
}

func makePanelTLSTestPair(t *testing.T, names []string, notBefore, notAfter time.Time) panelTLSTestPair {
	t.Helper()
	rootKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	rootTemplate := &x509.Certificate{
		SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "panel test root"},
		NotBefore: time.Now().Add(-48 * time.Hour), NotAfter: time.Now().Add(48 * time.Hour),
		IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign,
	}
	rootDER, err := x509.CreateCertificate(rand.Reader, rootTemplate, rootTemplate, &rootKey.PublicKey, rootKey)
	if err != nil {
		t.Fatal(err)
	}
	root, err := x509.ParseCertificate(rootDER)
	if err != nil {
		t.Fatal(err)
	}
	leafKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	template := &x509.Certificate{
		SerialNumber: big.NewInt(2), Subject: pkix.Name{CommonName: "panel test leaf"},
		NotBefore: notBefore, NotAfter: notAfter,
		KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	for _, name := range names {
		if ip := net.ParseIP(name); ip != nil {
			template.IPAddresses = append(template.IPAddresses, ip)
		} else {
			template.DNSNames = append(template.DNSNames, name)
		}
	}
	leafDER, err := x509.CreateCertificate(rand.Reader, template, root, &leafKey.PublicKey, rootKey)
	if err != nil {
		t.Fatal(err)
	}
	leaf, err := x509.ParseCertificate(leafDER)
	if err != nil {
		t.Fatal(err)
	}
	keyDER, err := x509.MarshalECPrivateKey(leafKey)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	pair := panelTLSTestPair{certPath: filepath.Join(dir, "cert.pem"), keyPath: filepath.Join(dir, "key.pem"), leaf: leaf, roots: x509.NewCertPool()}
	pair.roots.AddCert(root)
	certPEM := append(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: leafDER}), pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: rootDER})...)
	if err := os.WriteFile(pair.certPath, certPEM, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(pair.keyPath, pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyDER}), 0600); err != nil {
		t.Fatal(err)
	}
	return pair
}

func TestNewPanelTLSCertificateSelection(t *testing.T) {
	now := time.Now()
	local := makePanelTLSTestPair(t, []string{"localhost", "127.0.0.1"}, now.Add(-time.Hour), now.Add(time.Hour))
	public := makePanelTLSTestPair(t, []string{"panel.example.test", "users.example.test", "unconfigured.example.test"}, now.Add(-time.Hour), now.Add(time.Hour))
	config, err := newPanelTLS(local.certPath, local.keyPath, public.certPath, public.keyPath, []string{"https://PANEL.example.test.:2087/", "https://users.example.test:2083"})
	if err != nil {
		t.Fatal(err)
	}
	if config.MinVersion != tls.VersionTLS12 {
		t.Fatalf("MinVersion = %x, want TLS 1.2", config.MinVersion)
	}
	if config.GetCertificate == nil {
		t.Fatal("missing SNI certificate callback")
	}
	for _, tc := range []struct {
		name   string
		public bool
	}{
		{"panel.example.test", true}, {"PANEL.EXAMPLE.TEST", true}, {"panel.example.test.", true},
		{"users.example.test", true}, {"UsErS.ExAmPlE.TeSt.", true},
		{"", false}, {"localhost", false}, {"LOCALHOST.", false}, {"127.0.0.1", false}, {"::1", false},
		{"unknown.example.test", false}, {"unconfigured.example.test", false}, {"sub.panel.example.test", false},
	} {
		t.Run("SNI="+tc.name, func(t *testing.T) {
			cert, err := config.GetCertificate(&tls.ClientHelloInfo{ServerName: tc.name})
			if err != nil {
				t.Fatal(err)
			}
			want := local.leaf
			if tc.public {
				want = public.leaf
			}
			if cert == nil || len(cert.Certificate) == 0 || !bytes.Equal(cert.Certificate[0], want.Raw) {
				t.Fatal("selected wrong certificate")
			}
		})
	}
}

func TestNewPanelTLSRejectsInvalidPairs(t *testing.T) {
	now := time.Now()
	local := makePanelTLSTestPair(t, []string{"localhost", "127.0.0.1"}, now.Add(-time.Hour), now.Add(time.Hour))
	public := makePanelTLSTestPair(t, []string{"panel.example.test", "users.example.test"}, now.Add(-time.Hour), now.Add(time.Hour))
	wrongHost := makePanelTLSTestPair(t, []string{"other.example.test"}, now.Add(-time.Hour), now.Add(time.Hour))
	expired := makePanelTLSTestPair(t, []string{"panel.example.test", "users.example.test"}, now.Add(-2*time.Hour), now.Add(-time.Hour))
	future := makePanelTLSTestPair(t, []string{"panel.example.test", "users.example.test"}, now.Add(time.Hour), now.Add(2*time.Hour))
	malformed := filepath.Join(t.TempDir(), "malformed.pem")
	if err := os.WriteFile(malformed, []byte("not a PEM certificate or key"), 0600); err != nil {
		t.Fatal(err)
	}
	missing := filepath.Join(t.TempDir(), "missing.pem")
	origins := []string{"https://panel.example.test:2087", "https://users.example.test:2083"}
	for _, tc := range []struct {
		name, localCert, localKey, publicCert, publicKey string
		origins                                          []string
	}{
		{"public certificate only", local.certPath, local.keyPath, public.certPath, "", origins},
		{"public key only", local.certPath, local.keyPath, "", public.keyPath, origins},
		{"missing public certificate", local.certPath, local.keyPath, missing, public.keyPath, origins},
		{"missing public key", local.certPath, local.keyPath, public.certPath, missing, origins},
		{"malformed public certificate", local.certPath, local.keyPath, malformed, public.keyPath, origins},
		{"malformed public key", local.certPath, local.keyPath, public.certPath, malformed, origins},
		{"mismatched public private key", local.certPath, local.keyPath, public.certPath, local.keyPath, origins},
		{"different public hostname", local.certPath, local.keyPath, wrongHost.certPath, wrongHost.keyPath, origins},
		{"one uncovered origin", local.certPath, local.keyPath, public.certPath, public.keyPath, []string{origins[0], "https://uncovered.example.test:2083"}},
		{"expired public certificate", local.certPath, local.keyPath, expired.certPath, expired.keyPath, origins},
		{"future public certificate", local.certPath, local.keyPath, future.certPath, future.keyPath, origins},
		{"missing local certificate", missing, local.keyPath, public.certPath, public.keyPath, origins},
		{"missing local key", local.certPath, missing, public.certPath, public.keyPath, origins},
		{"malformed local certificate", malformed, local.keyPath, "", "", nil},
		{"malformed local key", local.certPath, malformed, "", "", nil},
		{"mismatched local private key", local.certPath, public.keyPath, "", "", nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := newPanelTLS(tc.localCert, tc.localKey, tc.publicCert, tc.publicKey, tc.origins); err == nil {
				t.Fatal("expected certificate configuration error")
			}
		})
	}
}

func TestNewPanelTLSVerifiedHandshakes(t *testing.T) {
	now := time.Now()
	local := makePanelTLSTestPair(t, []string{"localhost", "127.0.0.1"}, now.Add(-time.Hour), now.Add(time.Hour))
	public := makePanelTLSTestPair(t, []string{"panel.example.test", "users.example.test", "unconfigured.example.test"}, now.Add(-time.Hour), now.Add(time.Hour))
	config, err := newPanelTLS(local.certPath, local.keyPath, public.certPath, public.keyPath, []string{"https://panel.example.test:2087", "https://users.example.test:2083"})
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name, serverName string
		roots            *x509.CertPool
		want             *x509.Certificate
		wantErr          bool
		version          uint16
	}{
		{"admin public SNI", "panel.example.test", public.roots, public.leaf, false, tls.VersionTLS12},
		{"user public SNI", "users.example.test", public.roots, public.leaf, false, tls.VersionTLS13},
		{"localhost", "localhost", local.roots, local.leaf, false, tls.VersionTLS12},
		{"local IP suppresses SNI", "127.0.0.1", local.roots, local.leaf, false, tls.VersionTLS13},
		{"empty SNI uses dial IP", "", local.roots, local.leaf, false, tls.VersionTLS12},
		{"public rejects local trust root", "panel.example.test", local.roots, nil, true, tls.VersionTLS12},
		{"local rejects public trust root", "127.0.0.1", public.roots, nil, true, tls.VersionTLS12},
		{"unknown SNI fails hostname verification", "unknown.example.test", local.roots, nil, true, tls.VersionTLS12},
		{"unconfigured SAN cannot select public certificate", "unconfigured.example.test", public.roots, nil, true, tls.VersionTLS12},
		{"TLS 1.1 rejected", "localhost", local.roots, nil, true, tls.VersionTLS11},
	} {
		t.Run(tc.name, func(t *testing.T) {
			state, sni, err := panelTLSTestHandshake(t, config, tc.serverName, tc.roots, tc.version)
			if tc.wantErr {
				if err == nil {
					t.Fatal("unverified connection unexpectedly succeeded")
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if len(state.VerifiedChains) == 0 || len(state.PeerCertificates) == 0 {
				t.Fatal("missing verified certificate chain")
			}
			if !bytes.Equal(state.PeerCertificates[0].Raw, tc.want.Raw) {
				t.Fatal("handshake served wrong leaf")
			}
			if state.Version != tc.version {
				t.Fatalf("negotiated version %x, want %x", state.Version, tc.version)
			}
			wantSNI := tc.serverName
			if net.ParseIP(wantSNI) != nil {
				wantSNI = ""
			}
			if sni != wantSNI {
				t.Fatalf("wire SNI = %q, want %q", sni, wantSNI)
			}
		})
	}
}

func TestNewPanelTLSLocalOnlyDefaults(t *testing.T) {
	now := time.Now()
	local := makePanelTLSTestPair(t, []string{"localhost", "127.0.0.1"}, now.Add(-time.Hour), now.Add(time.Hour))
	config, err := newPanelTLS(local.certPath, local.keyPath, "", "", []string{"https://localhost:2087", "https://localhost:2083"})
	if err != nil {
		t.Fatal(err)
	}
	if config.MinVersion != tls.VersionTLS12 {
		t.Fatalf("MinVersion = %x, want TLS 1.2", config.MinVersion)
	}
	for _, name := range []string{"localhost", "127.0.0.1", ""} {
		t.Run("serverName="+name, func(t *testing.T) {
			state, _, err := panelTLSTestHandshake(t, config, name, local.roots, tls.VersionTLS12)
			if err != nil {
				t.Fatal(err)
			}
			if len(state.VerifiedChains) == 0 || len(state.PeerCertificates) == 0 || !bytes.Equal(state.PeerCertificates[0].Raw, local.leaf.Raw) {
				t.Fatal("local operator certificate changed")
			}
		})
	}
}

func panelTLSTestHandshake(t *testing.T, config *tls.Config, serverName string, roots *x509.CertPool, version uint16) (tls.ConnectionState, string, error) {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	serverConfig := config.Clone()
	sni := ""
	original := serverConfig.GetConfigForClient
	serverConfig.GetConfigForClient = func(hello *tls.ClientHelloInfo) (*tls.Config, error) {
		sni = hello.ServerName
		if original != nil {
			return original(hello)
		}
		return nil, nil
	}
	done := make(chan error, 1)
	go func() {
		conn, err := listener.Accept()
		if err != nil {
			done <- err
			return
		}
		defer conn.Close()
		if err := conn.SetDeadline(time.Now().Add(5 * time.Second)); err != nil {
			done <- err
			return
		}
		done <- tls.Server(conn, serverConfig).Handshake()
	}()
	conn, clientErr := tls.DialWithDialer(&net.Dialer{Timeout: 5 * time.Second}, "tcp", listener.Addr().String(), &tls.Config{
		RootCAs: roots, ServerName: serverName, MinVersion: version, MaxVersion: version,
	})
	var state tls.ConnectionState
	if conn != nil {
		state = conn.ConnectionState()
		conn.Close()
	}
	listener.Close()
	select {
	case serverErr := <-done:
		if clientErr == nil && serverErr != nil {
			t.Fatalf("server handshake failed: %v", serverErr)
		}
	case <-time.After(6 * time.Second):
		t.Fatal("server handshake did not finish")
	}
	return state, sni, clientErr
}
