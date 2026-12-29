package node

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"
)

func TestValidateUsername(t *testing.T) {
	valid := []string{
		"abc",
		"example01",
		"a12345678901234567890123", // 24 chars
		"z00",
	}
	for _, u := range valid {
		if err := ValidateUsername(u); err != nil {
			t.Errorf("ValidateUsername(%q) unexpected error: %v", u, err)
		}
	}

	invalid := []string{
		"",
		"ab",                        // too short
		"a123456789012345678901234", // 25 chars
		"1abc",                      // starts with digit
		"Abc",                       // uppercase
		"a_bc",                      // underscore
		"a-bc",                      // hyphen
		"a.bc",                      // dot
		"hp_abc",                    // prefix/underscore
		"../etc",                    // traversal
		"abc\n",                     // newline
		"abc;id",                    // shell metachar
		"abc def",                   // space
	}
	for _, u := range invalid {
		err := ValidateUsername(u)
		if !errors.Is(err, ErrInvalidInput) {
			t.Errorf("ValidateUsername(%q) = %v, want ErrInvalidInput", u, err)
		}
	}
}

func TestNormalizeAndValidateHostname(t *testing.T) {
	valid := map[string]string{
		"example.test":                            "example.test",
		"EXAMPLE.TEST":                            "example.test",
		"sub.domain-1.example.org":                "sub.domain-1.example.org",
		"xn--bcher-kva.example":                   "xn--bcher-kva.example",
		strings.Repeat("a", 63) + ".example.test": strings.Repeat("a", 63) + ".example.test",
	}
	for in, want := range valid {
		got, err := NormalizeAndValidateHostname(in)
		if err != nil {
			t.Errorf("NormalizeAndValidateHostname(%q) unexpected error: %v", in, err)
			continue
		}
		if got != want {
			t.Errorf("NormalizeAndValidateHostname(%q) = %q, want %q", in, got, want)
		}
	}

	// Exact 253-byte hostname: 61 + "." + 61 + "." + 61 + "." + 63 + ".com" = 253
	maxHost := strings.Repeat("a", 61) + "." + strings.Repeat("b", 61) + "." + strings.Repeat("c", 61) + "." + strings.Repeat("d", 63) + ".com"
	if len(maxHost) != 253 {
		t.Fatalf("test setup expected 253 bytes, got %d", len(maxHost))
	}
	if _, err := NormalizeAndValidateHostname(maxHost); err != nil {
		t.Errorf("253-byte hostname should be valid, got: %v", err)
	}

	invalid := []string{
		"",
		" example.test",
		"example.test ",
		"*.example.test",
		"*",
		"example.*",
		"localhost",
		"intranet",
		"127.0.0.1",
		"192.168.1.10",
		"[::1]",
		".example.test",
		"example.test.",
		"a..example.test",
		"-bad.example.test",
		"bad-.example.test",
		"a_b.example.test",
		"example.test:80",
		"http://example.test",
		"example.test/path",
		"example.test;evil",
		"example.test\nserver{}",
		"ex ample.test",
		strings.Repeat("a", 64) + ".example.test", // label > 63
		"a" + maxHost, // > 253 bytes
	}
	for _, h := range invalid {
		if got, err := NormalizeAndValidateHostname(h); !errors.Is(err, ErrInvalidInput) {
			t.Errorf("NormalizeAndValidateHostname(%q) = (%q, %v), want ErrInvalidInput", h, got, err)
		}
	}
}

func TestValidateApplyRequest(t *testing.T) {
	validBase := func() ApplyAccountRequest {
		return ApplyAccountRequest{
			Username:    "example01",
			Hostname:    "Example.Test",
			Suspended:   false,
			CPUPercent:  100,
			MemoryBytes: 268435456,
			TasksMax:    64,
		}
	}

	req := validBase()
	if err := ValidateApplyRequest(&req); err != nil {
		t.Fatalf("valid request failed: %v", err)
	}
	if req.Hostname != "example.test" {
		t.Errorf("hostname not normalized: %q", req.Hostname)
	}
	if req.Runtime != RuntimeStatic {
		t.Errorf("runtime = %q, want %q", req.Runtime, RuntimeStatic)
	}

	// Boundary checks
	reqMin := validBase()
	reqMin.CPUPercent = MinCPUPercent
	reqMin.MemoryBytes = MinMemoryBytes
	reqMin.TasksMax = MinTasksMax
	reqMin.Runtime = RuntimeStatic
	if err := ValidateApplyRequest(&reqMin); err != nil {
		t.Errorf("min bounds failed: %v", err)
	}

	reqMax := validBase()
	reqMax.CPUPercent = MaxCPUPercent
	reqMax.MemoryBytes = MaxMemoryBytes
	reqMax.TasksMax = MaxTasksMax
	if err := ValidateApplyRequest(&reqMax); err != nil {
		t.Errorf("max bounds failed: %v", err)
	}

	// Out-of-bounds and unsupported runtime checks
	badCases := []struct {
		name    string
		mutate  func(*ApplyAccountRequest)
		wantErr error
	}{
		{"cpu_low", func(r *ApplyAccountRequest) { r.CPUPercent = 0 }, ErrInvalidInput},
		{"cpu_high", func(r *ApplyAccountRequest) { r.CPUPercent = MaxCPUPercent + 1 }, ErrInvalidInput},
		{"mem_low", func(r *ApplyAccountRequest) { r.MemoryBytes = MinMemoryBytes - 1 }, ErrInvalidInput},
		{"mem_high", func(r *ApplyAccountRequest) { r.MemoryBytes = MaxMemoryBytes + 1 }, ErrInvalidInput},
		{"tasks_low", func(r *ApplyAccountRequest) { r.TasksMax = MinTasksMax - 1 }, ErrInvalidInput},
		{"tasks_high", func(r *ApplyAccountRequest) { r.TasksMax = MaxTasksMax + 1 }, ErrInvalidInput},
		{"runtime_ruby", func(r *ApplyAccountRequest) { r.Runtime = "ruby" }, ErrUnsupportedRuntime},
		{"runtime_node_no_port", func(r *ApplyAccountRequest) { r.Runtime = "node" }, ErrInvalidInput},
		{"runtime_dotnet_no_port", func(r *ApplyAccountRequest) { r.Runtime = "dotnet" }, ErrInvalidInput},
	}
	for _, tc := range badCases {
		t.Run(tc.name, func(t *testing.T) {
			r := validBase()
			tc.mutate(&r)
			err := ValidateApplyRequest(&r)
			if !errors.Is(err, tc.wantErr) {
				t.Errorf("ValidateApplyRequest(%s) = %v, want %v", tc.name, err, tc.wantErr)
			}
		})
	}
}

func TestPathHelpers(t *testing.T) {
	if got := LinuxUsername("example01"); got != "hp_example01" {
		t.Errorf("LinuxUsername = %q, want hp_example01", got)
	}
	if got := SystemdSliceName("example01"); got != "hosting-native-example01.slice" {
		t.Errorf("SystemdSliceName = %q", got)
	}

	root := t.TempDir()
	dir, err := ManagedAccountDir(root, "example01")
	if err != nil {
		t.Fatalf("ManagedAccountDir error: %v", err)
	}
	if dir != filepath.Join(root, "example01") {
		t.Errorf("ManagedAccountDir = %q", dir)
	}

	vhost, err := NginxVhostPath(root, "example01")
	if err != nil {
		t.Fatalf("NginxVhostPath error: %v", err)
	}
	if vhost != filepath.Join(root, "hosting-native-example01.conf") {
		t.Errorf("NginxVhostPath = %q", vhost)
	}

	if _, err := ManagedAccountDir("relative/path", "example01"); !errors.Is(err, ErrInvalidInput) {
		t.Errorf("expected ErrInvalidInput for relative root, got %v", err)
	}
}
