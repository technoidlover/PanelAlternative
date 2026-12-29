package control

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

func TestProbeWaitsForNewNginxConfiguration(t *testing.T) {
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Host != "shop01.example.test" {
			t.Errorf("unexpected Host %q", r.Host)
		}
		w.Header().Set("X-Hosting-Native-Account", "shop01")
		state := "suspended"
		if calls.Add(1) >= 3 {
			state = "active"
		}
		w.Header().Set("X-Hosting-Native-State", state)
		w.WriteHeader(404)
	}))
	defer server.Close()
	if e := probeStaticVhostAt(context.Background(), Account{Username: "shop01", Hostname: "shop01.example.test"}, false, server.URL); e != nil {
		t.Fatal(e)
	}
	if calls.Load() < 3 {
		t.Fatal("accepted stale nginx worker configuration")
	}
}
func TestProbeRejectsUnrelatedVhost(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Hosting-Native-Account", "other")
		w.Header().Set("X-Hosting-Native-State", "active")
	}))
	defer server.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	if e := probeStaticVhostAt(ctx, Account{Username: "shop01", Hostname: "shop01.example.test"}, false, server.URL); e == nil {
		t.Fatal("accepted unrelated vhost")
	}
}

func TestProbeWaitsForManagedApplicationUpstream(t *testing.T) {
	for _, runtime := range []string{"java", "dotnet"} {
		t.Run(runtime, func(t *testing.T) {
			var calls atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("X-Hosting-Native-Account", "shop01")
				w.Header().Set("X-Hosting-Native-State", "active")
				w.Header().Set("X-Hosting-Native-Runtime", runtime)
				if calls.Add(1) < 3 {
					w.WriteHeader(http.StatusBadGateway)
					return
				}
				w.WriteHeader(http.StatusOK)
			}))
			defer server.Close()
			if err := probeStaticVhostAt(t.Context(), Account{Username: "shop01", Hostname: "shop01.example.test", Runtime: runtime}, false, server.URL); err != nil {
				t.Fatal(err)
			}
			if calls.Load() < 3 {
				t.Fatal("accepted unavailable application upstream")
			}
		})
	}
}
