package control

import (
	"context"
	"strings"
	"testing"
)

func TestPanelPasswordCryptoAndBounds(t *testing.T) {
	for _, p := range []string{"", strings.Repeat("a", 15), strings.Repeat("a", 129), "Password with spaces!123", "Password-with-newline!\n", "Password-Unicode-é123"} {
		if panelPasswordValid(p) {
			t.Fatal("invalid password accepted")
		}
	}
	p := "Safe-Panel-Password!123"
	h, err := panelPasswordHash(t.Context(), p)
	if err != nil {
		t.Fatal(err)
	}
	h2, err := panelPasswordHash(t.Context(), p)
	if err != nil || h == h2 {
		t.Fatal("salt is not random")
	}
	for _, item := range []struct {
		hash, password string
		valid          bool
	}{{h, p, true}, {h, "Wrong-Panel-Password!123", false}, {"", p, false}, {h, " short ", false}, {strings.Replace(h, "65536", "999999", 1), p, false}, {h + "\n", p, false}} {
		ok, e := panelPasswordVerify(t.Context(), item.hash, item.password)
		if e != nil || ok != item.valid {
			t.Fatal("incorrect bounded verifier result")
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err = panelPasswordVerify(ctx, h, p); err == nil {
		t.Fatal("cancelled verification accepted")
	}
	mailboxHashSlots <- struct{}{}
	mailboxHashSlots <- struct{}{}
	defer func() { <-mailboxHashSlots; <-mailboxHashSlots }()
	if _, err = panelPasswordVerify(t.Context(), h, p); err != errMailboxHashBusy {
		t.Fatal("shared hash budget not enforced")
	}
}

func TestPanelPasswordIPLimiterUsesSeparateBudget(t *testing.T) {
	var l limiter
	for range 10 {
		if !l.allowN("password:ip", 10) {
			t.Fatal("early limit")
		}
	}
	if l.allowN("password:ip", 10) {
		t.Fatal("password rate limit bypassed")
	}
	if !l.allow("other:ip") {
		t.Fatal("unrelated namespace blocked")
	}
}
