package main

import (
	"crypto/tls"
	"crypto/x509"
	"errors"
	"net/url"
	"path/filepath"
	"strings"
	"time"
)

func newPanelTLS(localCert, localKey, publicCert, publicKey string, origins []string) (*tls.Config, error) {
	local, err := tls.LoadX509KeyPair(localCert, localKey)
	if err != nil {
		return nil, err
	}
	config := &tls.Config{MinVersion: tls.VersionTLS12, Certificates: []tls.Certificate{local}}
	if publicCert == "" && publicKey == "" {
		return config, nil
	}
	if publicCert == "" || publicKey == "" || len(origins) == 0 {
		return nil, errors.New("public TLS requires both certificate/key and configured origins")
	}
	// Pin the managed generation once, before opening either file during renewal.
	if filepath.Dir(publicCert) == filepath.Dir(publicKey) {
		directory, resolveErr := filepath.EvalSymlinks(filepath.Dir(publicCert))
		if resolveErr != nil {
			return nil, resolveErr
		}
		publicCert = filepath.Join(directory, filepath.Base(publicCert))
		publicKey = filepath.Join(directory, filepath.Base(publicKey))
	}
	public, err := tls.LoadX509KeyPair(publicCert, publicKey)
	if err != nil {
		return nil, err
	}
	leaf, err := x509.ParseCertificate(public.Certificate[0])
	if err != nil {
		return nil, err
	}
	if now := time.Now(); now.Before(leaf.NotBefore) || !now.Before(leaf.NotAfter) {
		return nil, errors.New("public TLS certificate is not currently valid")
	}
	hosts := make(map[string]bool)
	for _, origin := range origins {
		u, err := url.Parse(origin)
		if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || (u.Path != "" && u.Path != "/") || u.RawQuery != "" || u.Fragment != "" {
			return nil, errors.New("invalid public panel origin")
		}
		host := strings.TrimSuffix(strings.ToLower(u.Hostname()), ".")
		if err = leaf.VerifyHostname(host); err != nil {
			return nil, errors.New("public TLS certificate does not cover every panel origin")
		}
		hosts[host] = true
	}
	config.GetCertificate = func(hello *tls.ClientHelloInfo) (*tls.Certificate, error) {
		if hosts[strings.TrimSuffix(strings.ToLower(hello.ServerName), ".")] {
			return &public, nil
		}
		return &local, nil
	}
	return config, nil
}
