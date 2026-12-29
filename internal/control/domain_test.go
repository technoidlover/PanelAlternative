package control

import "testing"

func TestAccountValidation(t *testing.T) {
	good := createAccount{Username: "shop01", Email: "owner@example.com", PlanName: "basic", Hostname: "shop01.example.com"}
	if e := good.validate(); e != nil {
		t.Fatal(e)
	}
	cases := []createAccount{good, good, good, good, good}
	cases[0].Username = "../../root"
	cases[1].Email = "Owner <owner@example.com>"
	cases[2].Hostname = "site.test; reboot"
	cases[3].Hostname = "*.example.com"
	cases[4].Hostname = "127.0.0.1"
	for _, c := range cases {
		if c.validate() == nil {
			t.Fatalf("accepted invalid account: %+v", c)
		}
	}
}
func TestRestrictionsIndependent(t *testing.T) {
	a := []string{"admin_suspended", "billing_suspended"}
	b := setRestriction(a, "billing_suspended", false)
	if len(b) != 1 || b[0] != "admin_suspended" {
		t.Fatal(b)
	}
	b = setRestriction(b, "admin_suspended", true)
	if len(b) != 1 {
		t.Fatal("duplicate restriction", b)
	}
	b = setRestriction(b, "admin_suspended", false)
	if len(b) != 0 {
		t.Fatal(b)
	}
}
func TestIPAllowlistIgnoresUntrustedHeaders(t *testing.T) {
	for _, v := range []struct {
		remote string
		want   bool
	}{{"127.0.0.1:1234", true}, {"[::1]:42", true}, {"203.0.113.2:1234", false}, {"bad", false}} {
		if got := allowedIP([]string{"127.0.0.0/8", "::1/128"}, v.remote); got != v.want {
			t.Fatalf("%s: %v", v.remote, got)
		}
	}
}
func TestRandomSecrets(t *testing.T) {
	a, b := secret(), secret()
	if len(a) != 64 || a == b || hash(a) == a {
		t.Fatal("invalid secret generation")
	}
}
