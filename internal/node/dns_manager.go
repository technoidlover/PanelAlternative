package node

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/miekg/dns"
)

const dnsOwnership = "hosting-native-dns-v1\n"

type dnsCatalog struct {
	Zones      map[string]DNSZone `json:"zones"`
	Generation string             `json:"generation"`
}
type dnsJournal struct {
	Request DNSApplyRequest    `json:"request"`
	Before  dnsCatalog         `json:"before"`
	After   dnsCatalog         `json:"after"`
	Result  DNSOperationResult `json:"result"`
}

// DNSManager deliberately has no HTTP-configurable paths or command names.
// Provisioning must create a new empty owned tree and install the single include
// in named.conf separately. Constructing/registering the manager changes nothing.
type DNSManager struct {
	root, config string
	mu           sync.Mutex
	run          func(context.Context, string, ...string) error
	probe        func(context.Context, string, uint32, bool) error
}

func NewDNSManager() *DNSManager {
	return &DNSManager{root: "/etc/bind/hosting-native", config: "/etc/bind/named.conf", run: func(ctx context.Context, bin string, args ...string) error {
		return exec.CommandContext(ctx, bin, args...).Run()
	}, probe: probeManagedDNS}
}

// InitializeDNSRoot is an explicit provisioning primitive, never called by a
// request or constructor. It refuses to adopt an existing directory.
func InitializeDNSRoot() error { return initializeDNSRoot("/etc/bind/hosting-native") }
func initializeDNSRoot(root string) error {
	if err := secureDNSPath(filepath.Dir(root), true); err != nil {
		return err
	}
	if err := os.Mkdir(root, 0755); err != nil {
		return err
	}
	if err := os.Chmod(root, 0755); err != nil {
		return err
	}
	for _, dir := range []string{"generations", "journal"} {
		if err := os.Mkdir(filepath.Join(root, dir), map[string]os.FileMode{"generations": 0755, "journal": 0700}[dir]); err != nil {
			return err
		}
		if err := os.Chmod(filepath.Join(root, dir), map[string]os.FileMode{"generations": 0755, "journal": 0700}[dir]); err != nil {
			return err
		}
	}
	c := dnsCatalog{Zones: map[string]DNSZone{}}
	for name, data := range map[string][]byte{"owner": []byte(dnsOwnership), "catalog.json": mustDNSJSON(c), "zones.conf": []byte("// hosting-native DNS zones v1\n"), "lock": {}} {
		if err := WriteFileExclusive(filepath.Join(root, name), data, 0600); err != nil {
			return err
		}
	}
	return os.Chmod(filepath.Join(root, "zones.conf"), 0644)
}
func mustDNSJSON(v any) []byte { b, _ := json.Marshal(v); return b }
func readDNSFile(path string, max int) ([]byte, error) {
	if err := secureDNSPath(path, false); err != nil {
		return nil, err
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, int64(max+1)))
	if err != nil || len(b) > max {
		return nil, errors.New("managed DNS file exceeds limit")
	}
	return b, nil
}
func (m *DNSManager) include(c dnsCatalog) []byte {
	var b strings.Builder
	b.WriteString("// hosting-native DNS zones v1\n")
	names := make([]string, 0, len(c.Zones))
	for name := range c.Zones {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		fmt.Fprintf(&b, "zone %q { type primary; file %q; allow-update { none; }; allow-transfer { none; }; };\n", name, filepath.ToSlash(filepath.Join(m.root, "generations", c.Generation, name+".zone")))
	}
	return []byte(b.String())
}
func (m *DNSManager) load() (dnsCatalog, error) {
	var c dnsCatalog
	owner, err := readDNSFile(filepath.Join(m.root, "owner"), 128)
	if err != nil || string(owner) != dnsOwnership {
		return c, errors.New("DNS root not provisioned or ownership invalid")
	}
	raw, err := readDNSFile(filepath.Join(m.root, "catalog.json"), 16<<20)
	if err != nil {
		return c, err
	}
	if json.Unmarshal(raw, &c) != nil || c.Zones == nil || len(c.Zones) > DNSMaxZones {
		return c, errors.New("invalid DNS catalog")
	}
	if c.Generation != "" && !dnsOperationID.MatchString(c.Generation) {
		return c, errors.New("invalid DNS generation")
	}
	live, err := readDNSFile(filepath.Join(m.root, "zones.conf"), 128<<10)
	if err != nil || !bytes.Equal(live, m.include(c)) {
		return c, errors.New("managed DNS include drift")
	}
	for name, z := range c.Zones {
		normalized, e := NormalizeDNSZone(z)
		if e != nil || name != z.Name || DNSZoneVersion(z) != DNSZoneVersion(normalized) {
			return c, errors.New("invalid managed DNS zone")
		}
		raw, e := readDNSFile(filepath.Join(m.root, "generations", c.Generation, name+".zone"), DNSMaxZoneBytes)
		if e != nil || !bytes.Equal(raw, RenderDNSZone(z)) {
			return c, errors.New("managed DNS zone drift")
		}
	}
	return c, nil
}
func (m *DNSManager) saveJournal(j dnsJournal) error {
	return WriteFileAtomic(filepath.Join(m.root, "journal", j.Request.ID+".json"), mustDNSJSON(j), 0600)
}
func (m *DNSManager) reload(ctx context.Context, c dnsCatalog, name string) error {
	if err := m.run(ctx, "/usr/bin/named-checkconf", "-z", m.config); err != nil {
		return errors.New("live DNS configuration check failed")
	}
	if err := m.run(ctx, "/usr/sbin/rndc", "reconfig"); err != nil {
		return errors.New("DNS reconfiguration failed")
	}
	z, present := c.Zones[name]
	if present {
		if err := m.run(ctx, "/usr/sbin/rndc", "reload", name); err != nil {
			return errors.New("zone reload failed")
		}
	}
	return m.probe(ctx, name, z.Serial, present)
}
func (m *DNSManager) publish(c dnsCatalog) error {
	if err := WriteFileAtomic(filepath.Join(m.root, "zones.conf"), m.include(c), 0644); err != nil {
		return err
	}
	return WriteFileAtomic(filepath.Join(m.root, "catalog.json"), mustDNSJSON(c), 0600)
}
func (m *DNSManager) recover(ctx context.Context, j *dnsJournal) error {
	live, err := readDNSFile(filepath.Join(m.root, "zones.conf"), 128<<10)
	if err != nil {
		return err
	}
	c, status := j.Before, "failed"
	if bytes.Equal(live, m.include(j.After)) {
		c, status = j.After, "succeeded"
	} else if !bytes.Equal(live, m.include(j.Before)) {
		return errors.New("DNS recovery blocked by unmanaged drift")
	}
	if c.Zones == nil || len(c.Zones) > DNSMaxZones || (c.Generation != "" && !dnsOperationID.MatchString(c.Generation)) || len(c.Zones) > 0 && c.Generation == "" {
		return errors.New("invalid DNS recovery catalog")
	}
	// Verify immutable generations before repairing a possibly interrupted catalog.
	for name, z := range c.Zones {
		normalized, e := NormalizeDNSZone(z)
		if e != nil || name != z.Name || DNSZoneVersion(normalized) != DNSZoneVersion(z) {
			return errors.New("invalid DNS recovery zone")
		}
		raw, e := readDNSFile(filepath.Join(m.root, "generations", c.Generation, name+".zone"), DNSMaxZoneBytes)
		if e != nil || !bytes.Equal(raw, RenderDNSZone(z)) {
			return errors.New("DNS recovery zone drift")
		}
	}
	if err = m.publish(c); err != nil {
		return err
	}
	if err = m.reload(ctx, c, j.Request.Zone.Name); err != nil {
		return err
	}
	j.Result.Status = status
	j.Result.Error = ""
	if status == "failed" {
		j.Result.Error = "interrupted before DNS publication"
	} else if j.Request.Action == "upsert" {
		j.Result.Version = DNSZoneVersion(j.Request.Zone)
	}
	return m.saveJournal(*j)
}
func (m *DNSManager) Apply(ctx context.Context, in DNSApplyRequest, recover bool) (out DNSOperationResult, resultErr error) {
	out = DNSOperationResult{ID: in.ID, Name: in.Zone.Name, Action: in.Action, Status: "failed"}
	if recover {
		out.Status = "uncertain"
	}
	if !dnsOperationID.MatchString(in.ID) || (in.Action != "upsert" && in.Action != "delete") || !ValidDNSZoneName(in.Zone.Name) || (in.ExpectedVersion != "" && !dnsVersion.MatchString(in.ExpectedVersion)) {
		return out, errors.New("invalid DNS request")
	}
	if in.Action == "upsert" {
		var err error
		in.Zone, err = NormalizeDNSZone(in.Zone)
		if err != nil {
			return out, err
		}
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := secureDNSPath(m.root, true); err != nil {
		return out, err
	}
	for _, dir := range []string{"journal", "generations"} {
		if err := secureDNSPath(filepath.Join(m.root, dir), true); err != nil {
			return out, err
		}
	}
	owner, ownerErr := readDNSFile(filepath.Join(m.root, "owner"), 128)
	if ownerErr != nil || string(owner) != dnsOwnership {
		return out, errors.New("DNS root ownership marker required")
	}
	unlock, err := lockDNS(filepath.Join(m.root, "lock"))
	if err != nil {
		return out, err
	}
	defer unlock()
	jp := filepath.Join(m.root, "journal", in.ID+".json")
	if raw, e := readDNSFile(jp, 32<<20); e == nil {
		var j dnsJournal
		if json.Unmarshal(raw, &j) != nil || !bytes.Equal(mustDNSJSON(j.Request), mustDNSJSON(in)) {
			return out, errors.New("DNS operation ID conflict")
		}
		if j.Result.Status == "running" || j.Result.Status == "uncertain" {
			out.Status = "uncertain"
			j.Result.Status = "uncertain"
			j.Result.Error = "interrupted DNS operation requires explicit recovery"
			if recover {
				if e = m.recover(ctx, &j); e != nil {
					j.Result.Status = "uncertain"
					j.Result.Error = "DNS recovery failed; inspect native configuration"
				}
			}
			if e = m.saveJournal(j); e != nil {
				return out, e
			}
		}
		return j.Result, nil
	} else if !errors.Is(e, os.ErrNotExist) {
		return out, e
	}
	if recover {
		return out, errors.New("DNS recovery journal not found")
	}
	entries, err := os.ReadDir(filepath.Join(m.root, "journal"))
	if err != nil {
		return out, err
	}
	if len(entries) >= 256 {
		return out, errors.New("DNS journal retention limit reached; offline maintenance required")
	}
	for _, entry := range entries {
		raw, e := readDNSFile(filepath.Join(m.root, "journal", entry.Name()), 32<<20)
		var j dnsJournal
		if e != nil || json.Unmarshal(raw, &j) != nil {
			return out, errors.New("invalid DNS journal")
		}
		if j.Result.Status == "running" || j.Result.Status == "uncertain" {
			return out, errors.New("another DNS operation requires recovery")
		}
	}
	before, err := m.load()
	if err != nil {
		return out, err
	}
	previous, exists := before.Zones[in.Zone.Name]
	if exists && DNSZoneVersion(previous) != in.ExpectedVersion || !exists && in.ExpectedVersion != "" {
		return out, errors.New("native DNS version conflict")
	}
	if in.Action == "upsert" && exists && in.Zone.Serial <= previous.Serial {
		return out, errors.New("DNS serial must increase")
	}
	if in.Action == "upsert" && !exists && len(before.Zones) >= DNSMaxZones {
		return out, errors.New("managed DNS zone limit reached")
	}
	after := dnsCatalog{Zones: map[string]DNSZone{}, Generation: in.ID}
	for name, z := range before.Zones {
		after.Zones[name] = z
	}
	if in.Action == "delete" {
		delete(after.Zones, in.Zone.Name)
	} else {
		after.Zones[in.Zone.Name] = in.Zone
	}
	// A crash during staging is a known non-application. Journal that fact
	// before creating files, so replay never reruns a half-prepared operation.
	j := dnsJournal{Request: in, Before: before, After: after, Result: out}
	j.Result.Error = "DNS preparation failed before publication"
	if err = m.saveJournal(j); err != nil {
		return out, err
	}
	preparing := true
	defer func() {
		if resultErr != nil && preparing {
			out = j.Result
			resultErr = nil
		}
	}()
	generation := filepath.Join(m.root, "generations", in.ID)
	if err = os.Mkdir(generation, 0755); err != nil {
		return out, err
	}
	if err = os.Chmod(generation, 0755); err != nil {
		return out, err
	}
	if err = syncDirectory(filepath.Dir(generation)); err != nil {
		return out, err
	}
	for name, z := range after.Zones {
		path := filepath.Join(generation, name+".zone")
		if err = WriteFileExclusive(path, RenderDNSZone(z), 0644); err != nil {
			return out, err
		}
		// The agent runs with a restrictive umask; named drops to the bind UID.
		// Normalize only these public zone files, never the root-only journal.
		f, e := os.Open(path)
		if e != nil {
			return out, e
		}
		e = f.Chmod(0644)
		if e == nil {
			e = f.Sync()
		}
		ce := f.Close()
		if e != nil {
			return out, e
		}
		if ce != nil {
			return out, ce
		}
		if err = m.run(ctx, "/usr/bin/named-checkzone", "-i", "full", "-k", "fail", "-n", "fail", name, path); err != nil {
			return out, errors.New("native DNS zone validation failed")
		}
	}
	candidate := filepath.Join(generation, "zones.conf")
	if err = WriteFileExclusive(candidate, m.include(after), 0644); err != nil {
		return out, err
	}
	config, err := readDNSFile(m.config, 1<<20)
	if err != nil {
		return out, err
	}
	needle := fmt.Sprintf("include %q;", filepath.ToSlash(filepath.Join(m.root, "zones.conf")))
	activeInclude := 0
	for _, line := range strings.Split(string(config), "\n") {
		if strings.TrimSpace(line) == needle {
			activeInclude++
		}
	}
	if bytes.Count(config, []byte(needle)) != 1 || activeInclude != 1 || bytes.Contains(config, []byte("/*")) || bytes.Contains(config, []byte("*/")) {
		return out, errors.New("named.conf must contain exactly one direct managed include")
	}
	candidateConfig := filepath.Join(generation, "named.conf")
	config = bytes.Replace(config, []byte(needle), []byte(fmt.Sprintf("include %q;", filepath.ToSlash(candidate))), 1)
	if err = WriteFileExclusive(candidateConfig, config, 0600); err != nil {
		return out, err
	}
	if err = m.run(ctx, "/usr/bin/named-checkconf", "-z", candidateConfig); err != nil {
		return out, errors.New("candidate DNS configuration check failed")
	}
	j.Result.Status = "running"
	preparing = false
	out.Status = "uncertain"
	if err = m.saveJournal(j); err != nil {
		return out, err
	}
	if err = m.publish(after); err == nil {
		err = m.reload(ctx, after, in.Zone.Name)
	}
	if err == nil {
		j.Result.Status = "succeeded"
		if in.Action == "upsert" {
			j.Result.Version = DNSZoneVersion(in.Zone)
		}
	} else {
		j.Result.Status = "uncertain"
		j.Result.Error = "DNS apply failed; recovery required"
		// Rollback is safe only inside this fenced operation, before any later writer.
		rollbackCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		if e := m.publish(before); e == nil {
			if e = m.reload(rollbackCtx, before, in.Zone.Name); e == nil {
				j.Result.Status = "failed"
				j.Result.Error = "DNS apply failed; previous configuration restored"
			}
		}
		cancel()
	}
	if err = m.saveJournal(j); err != nil {
		return out, err
	}
	return j.Result, nil
}
func probeManagedDNS(ctx context.Context, name string, serial uint32, present bool) error {
	client := &dns.Client{Net: "tcp", Timeout: 2 * time.Second}
	msg := new(dns.Msg)
	msg.SetQuestion(name+".", dns.TypeSOA)
	msg.RecursionDesired = false
	for i := 0; i < 5; i++ {
		reply, _, err := client.ExchangeContext(ctx, msg, "127.0.0.1:5353")
		if err == nil && validDNSReadback(reply, name, serial, present) {
			return nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(200 * time.Millisecond):
		}
	}
	return errors.New("authoritative DNS readback failed")
}

func validDNSReadback(reply *dns.Msg, name string, serial uint32, present bool) bool {
	if reply == nil || !reply.Response || reply.Truncated || reply.Opcode != dns.OpcodeQuery || len(reply.Question) != 1 || !strings.EqualFold(reply.Question[0].Name, name+".") || reply.Question[0].Qtype != dns.TypeSOA || reply.Question[0].Qclass != dns.ClassINET {
		return false
	}
	exact, parent, matching := false, false, false
	for _, rr := range append(append([]dns.RR{}, reply.Answer...), reply.Ns...) {
		if soa, ok := rr.(*dns.SOA); ok {
			owner := strings.ToLower(soa.Hdr.Name)
			if owner == name+"." {
				exact = true
			} else if strings.HasSuffix(name+".", "."+owner) {
				parent = true
			}
		}
	}
	for _, rr := range reply.Answer {
		if soa, ok := rr.(*dns.SOA); ok && strings.EqualFold(soa.Hdr.Name, name+".") && soa.Serial == serial && soa.Hdr.Class == dns.ClassINET {
			matching = true
		}
	}
	if present {
		return matching && reply.Authoritative && reply.Rcode == dns.RcodeSuccess
	}
	if exact {
		return false
	}
	// A removed child may now be answered by an authoritative parent. Otherwise
	// require an explicit non-authoritative refusal, not a timeout or SERVFAIL.
	return !reply.Authoritative && (reply.Rcode == dns.RcodeRefused || reply.Rcode == dns.RcodeNotAuth) || reply.Authoritative && parent && (reply.Rcode == dns.RcodeSuccess || reply.Rcode == dns.RcodeNameError)
}

// RegisterDNSRoutes must only be mounted on the authenticated root-owned agent socket.
func RegisterDNSRoutes(mux *http.ServeMux) {
	m := NewDNSManager()
	mux.HandleFunc("POST /v1/dns/operations", m.serve(false))
	mux.HandleFunc("POST /v1/dns/recover", m.serve(true))
}
func (m *DNSManager) serve(recover bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var in DNSApplyRequest
		d := json.NewDecoder(http.MaxBytesReader(w, r.Body, 256<<10))
		d.DisallowUnknownFields()
		if d.Decode(&in) != nil || d.Decode(new(any)) != io.EOF {
			writeError(w, 400, "invalid DNS operation")
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 25*time.Second)
		defer cancel()
		out, err := m.Apply(ctx, in, recover)
		if err != nil {
			out.Error = "DNS operation refused; inspect native configuration and operation state"
		}
		writeJSON(w, 200, out)
	}
}
