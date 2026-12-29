package node

import (
	"bytes"
	"context"
	"encoding/binary"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"hostingnative/internal/systemview"
)

func systemInspection(w http.ResponseWriter, r *http.Request) {
	kind := r.PathValue("kind")
	if !systemview.ValidKind(kind) || r.URL.RawQuery != "" {
		writeError(w, 400, "unsupported inspection or query")
		return
	}
	if runtime.GOOS != "linux" {
		writeError(w, 503, "native Linux inspection unavailable")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
	defer cancel()
	var sections []systemview.Section
	switch kind {
	case "network":
		sections = collectSystemNetwork(ctx)
	case "time":
		sections = collectSystemTime(ctx)
	case "security":
		sections = collectSystemSecurity(ctx)
	case "software":
		sections = collectSystemSoftware(ctx)
	case "certificates":
		sections = collectSystemCertificates(ctx)
	}
	out := systemview.Snapshot{Kind: kind, CollectedAt: time.Now().UTC(), Sections: sections}
	if systemview.Validate(out, kind) != nil {
		writeError(w, 503, "invalid native inspection")
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, 200, out)
}

func systemSection(id, title string, columns ...string) systemview.Section {
	return systemview.Section{ID: id, Title: title, Status: "ok", Columns: columns, Rows: [][]string{}, Note: "Read-only native snapshot."}
}
func systemCell(s string) string {
	s = strings.Map(func(c rune) rune {
		if unicode.IsControl(c) || unicode.Is(unicode.Cf, c) {
			return ' '
		}
		return c
	}, strings.ToValidUTF8(s, "?"))
	if len(s) > 2048 {
		s = s[:2045]
		for !utf8.ValidString(s) {
			s = s[:len(s)-1]
		}
		s += "..."
	}
	return s
}
func systemRead(path string, limit int64) (string, error) {
	f, e := os.Open(path)
	if e != nil {
		return "", e
	}
	defer f.Close()
	b, e := io.ReadAll(io.LimitReader(f, limit+1))
	if e != nil || int64(len(b)) > limit {
		return "", fmt.Errorf("bounded file unavailable")
	}
	return string(b), nil
}

type systemOutput struct {
	bytes.Buffer
	limit int
}

func (b *systemOutput) Write(p []byte) (int, error) {
	if len(p) > b.limit-b.Len() {
		return 0, io.ErrShortBuffer
	}
	return b.Buffer.Write(p)
}
func systemCommand(ctx context.Context, path string, args ...string) (string, error) {
	c, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	b := &systemOutput{limit: 65536}
	cmd := exec.CommandContext(c, path, args...)
	cmd.Stdout = b
	cmd.Stderr = io.Discard
	cmd.Env = []string{"PATH=/usr/sbin:/usr/bin:/sbin:/bin", "LANG=C", "LC_ALL=C"}
	cmd.WaitDelay = 500 * time.Millisecond
	if e := cmd.Run(); e != nil {
		return "", e
	}
	return b.String(), nil
}

func resolverRows(raw, source string) [][]string {
	rows := [][]string{}
	for _, line := range strings.Split(raw, "\n") {
		line = strings.SplitN(strings.SplitN(line, "#", 2)[0], ";", 2)[0]
		p := strings.Fields(line)
		if len(p) < 2 {
			continue
		}
		if p[0] == "nameserver" {
			if net.ParseIP(p[1]) != nil {
				rows = append(rows, []string{source, "nameserver", p[1]})
			}
		} else if p[0] == "search" || p[0] == "domain" {
			rows = append(rows, []string{source, p[0], systemCell(strings.Join(p[1:], " "))})
		}
		if len(rows) >= 32 {
			break
		}
	}
	return rows
}
func routeRows(raw string) [][]string {
	rows := [][]string{}
	for _, line := range strings.Split(raw, "\n") {
		f := strings.Fields(line)
		if len(f) < 8 || f[1] == "Destination" {
			continue
		}
		dst, e1 := strconv.ParseUint(f[1], 16, 32)
		gw, e2 := strconv.ParseUint(f[2], 16, 32)
		mask, e3 := strconv.ParseUint(f[7], 16, 32)
		if e1 != nil || e2 != nil || e3 != nil {
			continue
		}
		ip := func(v uint64) string {
			b := make([]byte, 4)
			binary.LittleEndian.PutUint32(b, uint32(v))
			return net.IP(b).String()
		}
		rows = append(rows, []string{systemCell(f[0]), ip(dst), ip(gw), ip(mask)})
		if len(rows) >= 64 {
			break
		}
	}
	return rows
}
func collectSystemNetwork(ctx context.Context) []systemview.Section {
	addresses := systemSection("interfaces", "Network interfaces", "Interface", "Address / prefix", "State", "MTU")
	ifs, e := net.Interfaces()
	if e != nil {
		addresses.Status = "unavailable"
	} else {
		for _, iface := range ifs {
			if ctx.Err() != nil {
				addresses.Status = "partial"
				break
			}
			addrs, e := iface.Addrs()
			if e != nil {
				addresses.Status = "partial"
				continue
			}
			for _, addr := range addrs {
				if len(addresses.Rows) >= 64 {
					addresses.Status = "partial"
					break
				}
				addresses.Rows = append(addresses.Rows, []string{systemCell(iface.Name), systemCell(addr.String()), systemCell(iface.Flags.String()), strconv.Itoa(iface.MTU)})
			}
		}
	}
	addresses.Note = "Addresses assigned to this node; no IP allocation, NAT detection or changes. Results capped at 64 rows."
	resolver := systemSection("resolvers", "DNS resolver configuration", "Source", "Setting", "Value")
	resolver.Status = "unavailable"
	for _, file := range []string{"/etc/resolv.conf", "/run/systemd/resolve/resolv.conf"} {
		if raw, e := systemRead(file, 16384); e == nil {
			resolver.Rows = append(resolver.Rows, resolverRows(raw, file)...)
			if len(resolver.Rows) > 0 {
				resolver.Status = "ok"
			}
		}
	}
	resolver.Note = "Includes systemd-resolved upstream file when available; view only, no resolver changes."
	routes := systemSection("routes", "IPv4 routing table", "Interface", "Destination", "Gateway", "Netmask")
	if raw, e := systemRead("/proc/net/route", 65536); e == nil {
		routes.Rows = routeRows(raw)
	} else {
		routes.Status = "unavailable"
	}
	routes.Note = "Kernel IPv4 routes, up to 64 entries; IPv6 addresses appear above, IPv6 routes and IP migration are not implemented."
	return []systemview.Section{addresses, resolver, routes}
}

func collectSystemTime(ctx context.Context) []systemview.Section {
	clock := systemSection("clock", "Server clock", "Setting", "Value")
	now := time.Now()
	clock.Rows = append(clock.Rows, []string{"UTC", now.UTC().Format(time.RFC3339)}, []string{"Local time", now.Format(time.RFC3339)})
	zone, e := os.Readlink("/etc/localtime")
	if e == nil {
		zone = strings.TrimPrefix(zone, "/usr/share/zoneinfo/")
		clock.Rows = append(clock.Rows, []string{"Timezone file", systemCell(zone)})
	}
	if uptime, e := systemRead("/proc/uptime", 256); e == nil {
		f := strings.Fields(uptime)
		if len(f) > 0 {
			clock.Rows = append(clock.Rows, []string{"Uptime seconds", systemCell(f[0])})
		}
	}
	ntp := systemSection("ntp", "Time synchronization", "Setting", "Value")
	raw, e := systemCommand(ctx, "/usr/bin/timedatectl", "show", "--property=Timezone", "--property=NTPSynchronized", "--property=NTP", "--property=LocalRTC")
	if e != nil {
		ntp.Status = "unavailable"
	} else {
		ntp.Rows = systemKeyRows(raw, map[string]bool{"Timezone": true, "NTPSynchronized": true, "NTP": true, "LocalRTC": true}, "=")
		if len(ntp.Rows) == 0 {
			ntp.Status = "unavailable"
		}
	}
	ntp.Note = "Read-only timedatectl status; no clock/timezone/NTP changes or claim of synchronization when unavailable."
	return []systemview.Section{clock, ntp}
}
func systemKeyRows(raw string, allowed map[string]bool, separator string) [][]string {
	rows := [][]string{}
	for _, line := range strings.Split(raw, "\n") {
		p := strings.SplitN(line, separator, 2)
		if len(p) == 2 && allowed[p[0]] {
			rows = append(rows, []string{p[0], systemCell(strings.TrimSpace(p[1]))})
		}
		if len(rows) >= 64 {
			break
		}
	}
	return rows
}
func collectSystemSecurity(ctx context.Context) []systemview.Section {
	ssh := systemSection("ssh", "SSH policy (global defaults)", "Setting", "Value")
	raw, e := systemCommand(ctx, "/usr/sbin/sshd", "-T")
	if e != nil {
		ssh.Status = "unavailable"
	} else {
		ssh.Rows = systemKeyRows(raw, map[string]bool{"permitrootlogin": true, "passwordauthentication": true, "pubkeyauthentication": true, "kbdinteractiveauthentication": true, "permitemptypasswords": true, "maxauthtries": true, "x11forwarding": true, "allowtcpforwarding": true, "usepam": true}, " ")
		if len(ssh.Rows) == 0 {
			ssh.Status = "unavailable"
		}
	}
	ssh.Note = "sshd -T global defaults only; Match rules depend on connection context. No private keys, authorized keys or full configuration returned."
	kernel := systemSection("kernel", "Kernel isolation settings", "Setting", "Value")
	for _, item := range [][2]string{{"ASLR", "/proc/sys/kernel/randomize_va_space"}, {"Protected symlinks", "/proc/sys/fs/protected_symlinks"}, {"Protected hardlinks", "/proc/sys/fs/protected_hardlinks"}, {"Unprivileged BPF disabled", "/proc/sys/kernel/unprivileged_bpf_disabled"}, {"IPv4 forwarding", "/proc/sys/net/ipv4/ip_forward"}} {
		if v, e := systemRead(item[1], 128); e == nil {
			kernel.Rows = append(kernel.Rows, []string{item[0], systemCell(strings.TrimSpace(v))})
		} else {
			kernel.Status = "partial"
		}
	}
	kernel.Note = "Observed settings only; this is not a security audit, firewall configuration or hardening action."
	firewall := systemSection("firewall", "UFW firewall", "Observed rule / status")
	if raw, e := systemCommand(ctx, "/usr/sbin/ufw", "status", "verbose"); e == nil {
		for _, line := range strings.Split(raw, "\n") {
			if strings.TrimSpace(line) != "" {
				firewall.Rows = append(firewall.Rows, []string{systemCell(line)})
			}
			if len(firewall.Rows) >= 64 {
				firewall.Status = "partial"
				break
			}
		}
	} else {
		firewall.Status = "unavailable"
	}
	firewall.Note = "UFW status only, capped at 64 lines. Other nftables/iptables/provider rules may exist. No automatic rule changes."
	return []systemview.Section{ssh, kernel, firewall}
}
