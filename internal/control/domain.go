package control

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net"
	"net/mail"
	"regexp"
	"strings"
	"time"
)

var usernamePattern = regexp.MustCompile(`^[a-z][a-z0-9]{2,23}$`)
var labelPattern = regexp.MustCompile(`^[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?$`)

type Plan struct {
	Active      bool   `json:"active"`
	Name        string `json:"name"`
	Version     int    `json:"version"`
	CPUPercent  int    `json:"cpu_percent"`
	MemoryBytes int64  `json:"memory_bytes"`
	TasksMax    int    `json:"tasks_max"`
	DiskBytes   int64  `json:"disk_bytes"`
	Inodes      int64  `json:"inodes"`
}
type PlanSnapshot struct {
	Name        string `json:"name"`
	Version     int    `json:"version"`
	CPUPercent  int    `json:"cpu_percent"`
	MemoryBytes int64  `json:"memory_bytes"`
	TasksMax    int    `json:"tasks_max"`
	DiskBytes   int64  `json:"disk_bytes"`
	Inodes      int64  `json:"inodes"`
}
type Account struct {
	DiskQuotaOverrideBytes *int64       `json:"disk_quota_override_bytes"`
	QuotaRevision          int64        `json:"quota_revision"`
	ID                     string       `json:"id"`
	Username               string       `json:"username"`
	Email                  string       `json:"email"`
	Hostname               string       `json:"hostname"`
	PlanName               string       `json:"plan_name"`
	PlanVersion            int          `json:"plan_version"`
	Plan                   PlanSnapshot `json:"plan"`
	Lifecycle              string       `json:"lifecycle"`
	Restrictions           []string     `json:"restrictions"`
	CreatedAt              time.Time    `json:"created_at"`
	Runtime                string       `json:"runtime"`
	RuntimeVersion         string       `json:"runtime_version"`
	Entrypoint             string       `json:"entrypoint"`
	NodePort               int          `json:"node_port,omitempty"`
}
type Job struct {
	Generation int64     `json:"generation"`
	ID         string    `json:"id"`
	AccountID  string    `json:"account_id"`
	Operation  string    `json:"operation"`
	Status     string    `json:"status"`
	Attempts   int       `json:"attempts"`
	Error      string    `json:"error"`
	CreatedAt  time.Time `json:"created_at"`
}
type createAccount struct {
	Username string `json:"username"`
	Email    string `json:"email"`
	PlanName string `json:"plan_name"`
	Hostname string `json:"hostname"`
}

func (c createAccount) validate() error {
	if !usernamePattern.MatchString(c.Username) {
		return errors.New("username must be 3-24 lowercase letters/digits and start with a letter")
	}
	a, e := mail.ParseAddress(c.Email)
	if e != nil || a.Address != c.Email || len(c.Email) > 254 {
		return errors.New("invalid contact email")
	}
	if !validHostname(c.Hostname) {
		return errors.New("invalid DNS hostname")
	}
	if len(c.PlanName) < 1 || len(c.PlanName) > 64 {
		return errors.New("invalid plan name")
	}
	return nil
}
func validHostname(h string) bool {
	if len(h) > 253 || !strings.Contains(h, ".") || net.ParseIP(h) != nil {
		return false
	}
	for _, l := range strings.Split(h, ".") {
		if !labelPattern.MatchString(l) {
			return false
		}
	}
	tld := h[strings.LastIndexByte(h, '.')+1:]
	return strings.ContainsAny(tld, "abcdefghijklmnopqrstuvwxyz")
}
func secret() string {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return hex.EncodeToString(b)
}
func id(prefix string) string { return prefix + secret()[:24] }
func hash(s string) string    { h := sha256.Sum256([]byte(s)); return hex.EncodeToString(h[:]) }
func hasScope(scopes []string, s string) bool {
	for _, v := range scopes {
		if v == s || v == "*" {
			return true
		}
	}
	return false
}
func intersectScopes(granted, current []string) []string {
	for _, g := range granted {
		if g == "*" {
			return append([]string{}, current...)
		}
	}
	out := []string{}
	for _, g := range granted {
		if hasScope(current, g) {
			out = append(out, g)
		}
	}
	return out
}
func allowedIP(cidrs []string, remote string) bool {
	host, _, err := net.SplitHostPort(remote)
	if err != nil {
		return false
	}
	ip := net.ParseIP(host)
	if ip == nil {
		return false
	}
	for _, v := range cidrs {
		_, n, e := net.ParseCIDR(v)
		if e == nil && n.Contains(ip) {
			return true
		}
	}
	return false
}
func setRestriction(current []string, reason string, add bool) []string {
	next := make([]string, 0, len(current)+1)
	for _, v := range current {
		if v != reason {
			next = append(next, v)
		}
	}
	if add {
		next = append(next, reason)
	}
	return next
}

// effectivePlan is a copy: the exposed immutable package snapshot remains unchanged.
func (a Account) effectivePlan() PlanSnapshot {
	p := a.Plan
	p.DiskBytes = a.effectiveDisk()
	return p
}

// A non-nil zero override explicitly disables the disk byte ceiling; nil uses the package.
func (a Account) effectiveDisk() int64 {
	if a.DiskQuotaOverrideBytes != nil {
		return *a.DiskQuotaOverrideBytes
	}
	return a.Plan.DiskBytes
}
