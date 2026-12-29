package node

import (
	"context"
	"reflect"
	"strings"
	"testing"
	"time"

	"hostingnative/internal/systemview"
)

func TestSystemResolverAndRouteParsing(t *testing.T) {
	rows := resolverRows("# secret\nnameserver 127.0.0.53 # stub\nnameserver nonsense\nsearch example.test internal.test\noptions trust-ad\n", "stub")
	if !reflect.DeepEqual(rows, [][]string{{"stub", "nameserver", "127.0.0.53"}, {"stub", "search", "example.test internal.test"}}) {
		t.Fatal(rows)
	}
	routes := routeRows("Iface Destination Gateway Flags RefCnt Use Metric Mask\neth0 00000000 0100000A 0003 0 0 100 00000000\neth0 0000000A 00000000 0001 0 0 100 00FFFFFF\nbad data\n")
	if len(routes) != 2 || routes[0][2] != "10.0.0.1" || routes[1][3] != "255.255.255.0" {
		t.Fatal(routes)
	}
	if len(routeRows(strings.Repeat("eth0 00000000 0100000A 0003 0 0 100 00000000\n", 100))) != 64 {
		t.Fatal("routes not bounded")
	}
}
func TestSystemPolicyOutputIsAllowlistedAndSanitized(t *testing.T) {
	rows := systemKeyRows("permitrootlogin prohibit-password\nhostkey /private/path\npasswordauthentication no\nsecretpassword do-not-return\n", map[string]bool{"permitrootlogin": true, "passwordauthentication": true}, " ")
	if len(rows) != 2 || strings.Contains(strings.Join(rows[0], " "), "private") {
		t.Fatal(rows)
	}
	value := systemCell(strings.Repeat("ấ", 2000) + "\n\u202e")
	if len(value) > 2048 || strings.ContainsAny(value, "\n\u202e") {
		t.Fatal("unsafe display cell")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := systemCommand(ctx, "/must-not-run"); err == nil {
		t.Fatal("canceled command accepted")
	}
}
func TestSystemCollectorContracts(t *testing.T) {
	for _, kind := range []string{"network", "time", "security"} {
		ctx, cancel := context.WithTimeout(context.Background(), 7*time.Second)
		var sections []systemview.Section
		switch kind {
		case "network":
			sections = collectSystemNetwork(ctx)
		case "time":
			sections = collectSystemTime(ctx)
		case "security":
			sections = collectSystemSecurity(ctx)
		}
		cancel()
		if err := systemview.Validate(systemview.Snapshot{Kind: kind, CollectedAt: time.Now(), Sections: sections}, kind); err != nil {
			t.Fatal(kind, err)
		}
	}
}
