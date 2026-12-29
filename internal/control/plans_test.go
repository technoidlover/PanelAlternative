package control

import (
	"strings"
	"testing"
)

func testPlan() Plan {
	return Plan{Name: "test-plan_1", Version: 1, Active: true, CPUPercent: 100, MemoryBytes: 268435456, TasksMax: 64, DiskBytes: 134217728, Inodes: 8192}
}

func TestValidatePlanBounds(t *testing.T) {
	fields := []struct {
		name     string
		min, max int64
		set      func(*Plan, int64)
	}{
		{"cpu_percent", 1, 1600, func(p *Plan, n int64) { p.CPUPercent = int(n) }},
		{"memory_bytes", 67108864, 17179869184, func(p *Plan, n int64) { p.MemoryBytes = n }},
		{"tasks_max", 16, 4096, func(p *Plan, n int64) { p.TasksMax = int(n) }},
		{"disk_bytes", 8388608, 8589934592, func(p *Plan, n int64) { p.DiskBytes = n }},
		{"inodes", 32, 1000000, func(p *Plan, n int64) { p.Inodes = n }},
	}
	for _, field := range fields {
		t.Run(field.name, func(t *testing.T) {
			for _, value := range []int64{-1, 0, field.min - 1, field.min, field.max, field.max + 1} {
				p := testPlan()
				field.set(&p, value)
				err := validatePlan(p)
				valid := value >= field.min && value <= field.max
				if (err == nil) != valid {
					t.Errorf("%s=%d: error=%v, want valid=%v", field.name, value, err, valid)
				}
			}
		})
	}
	for _, disk := range []int64{8388609, 134217727, 8589934591} {
		p := testPlan()
		p.DiskBytes = disk
		if validatePlan(p) == nil {
			t.Errorf("accepted unaligned disk_bytes=%d", disk)
		}
	}
}

func TestValidatePlanName(t *testing.T) {
	for _, name := range []string{"a", "basic", "a0-b_c", strings.Repeat("a", 64)} {
		p := testPlan()
		p.Name = name
		if err := validatePlan(p); err != nil {
			t.Errorf("rejected name %q: %v", name, err)
		}
	}
	for _, name := range []string{"", "1basic", "Basic", "_basic", "-basic", "basic.plan", "basic/plan", "basic plan", " basic", "basic\n", "básic", strings.Repeat("a", 65)} {
		p := testPlan()
		p.Name = name
		if validatePlan(p) == nil {
			t.Errorf("accepted name %q", name)
		}
	}
}
