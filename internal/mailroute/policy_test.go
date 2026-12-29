package mailroute

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"net"
	"strings"
	"testing"
	"time"
)

func policyAttrs(stage, instance, recipient string, count int) map[string]string {
	return map[string]string{"request": "smtpd_access_policy", "policy_context": PolicyContext, "instance": instance, "sender": "sender@example.test", "protocol_state": stage, "recipient": recipient, "recipient_count": fmt.Sprint(count), "size": "128"}
}
func TestPolicyFreshBatchAndCompleteRecipientSet(t *testing.T) {
	ctx := context.Background()
	state := policyTransaction{}
	allowed := true
	var batches [][]string
	p := PolicyServer{Check: func(_ context.Context, addresses []string) (bool, error) {
		batches = append(batches, append([]string{}, addresses...))
		return allowed, nil
	}}
	for _, address := range []string{"one@example.test", "two@example.test", "one@example.test"} {
		if got := p.decide(ctx, policyAttrs("RCPT", "abc.1", address, 0), &state); got != "DUNNO" {
			t.Fatal(got)
		}
	}
	allowed = false
	if got := p.decide(ctx, policyAttrs("END-OF-MESSAGE", "abc.1", "", 3), &state); got != policyDefer {
		t.Fatal("stale RCPT verdict was reused", got)
	}
	if len(batches) != 4 || len(batches[3]) != 3 || batches[3][0] != batches[3][2] {
		t.Fatal("accepted duplicate/count lost", batches)
	}
	allowed = true
	if got := p.decide(ctx, policyAttrs("END-OF-MESSAGE", "abc.1", "", 3), &state); got != policyDefer {
		t.Fatal("reused completed transaction", got)
	}
	if got := p.decide(ctx, policyAttrs("RCPT", "abc.2", "one@example.test", 0), &state); got != "DUNNO" {
		t.Fatal(got)
	}
	if got := p.decide(ctx, policyAttrs("END-OF-MESSAGE", "abc.2", "one@example.test", 1), &state); got != "DUNNO" {
		t.Fatal(got)
	}
}

func TestPolicyRejectsLostContextMismatchAndTimeout(t *testing.T) {
	for _, name := range []string{"lost", "count", "recipient", "sender", "context", "request", "instance", "size", "expired", "rollback", "database", "unsupported", "late_check"} {
		t.Run(name, func(t *testing.T) {
			now := time.Date(2026, 12, 4, 0, 0, 0, 0, time.UTC)
			state := policyTransaction{}
			p := PolicyServer{Now: func() time.Time { return now }, Check: func(context.Context, []string) (bool, error) { return true, nil }}
			if name != "lost" {
				if p.decide(t.Context(), policyAttrs("RCPT", "x.1", "one@example.test", 0), &state) != "DUNNO" {
					t.Fatal("setup failed")
				}
			}
			attrs := policyAttrs("END-OF-MESSAGE", "x.1", "one@example.test", 1)
			switch name {
			case "count":
				attrs["recipient_count"] = "2"
			case "recipient":
				attrs["recipient"] = "two@example.test"
			case "sender":
				attrs["sender"] = "different@example.test"
			case "context":
				attrs["policy_context"] = "other"
			case "request":
				attrs["request"] = "other"
			case "instance":
				attrs["instance"] = "x.2"
			case "size":
				attrs["size"] = "1048577"
			case "expired":
				now = now.Add(PolicyTTL)
			case "rollback":
				now = now.Add(-time.Second)
			case "database":
				p.Check = func(context.Context, []string) (bool, error) { return false, errors.New("private SQL detail") }
			case "unsupported":
				attrs["protocol_state"] = "DATA"
			case "late_check":
				p.Check = func(context.Context, []string) (bool, error) { now = now.Add(PolicyTTL); return true, nil }
			}
			if got := p.decide(t.Context(), attrs, &state); got != policyDefer {
				t.Fatalf("unsafe final decision %q", got)
			}
		})
	}
}

func TestPolicyBoundsAndRejectedRCPTNotCounted(t *testing.T) {
	p := PolicyServer{Check: func(_ context.Context, addresses []string) (bool, error) {
		return addresses[0] != "blocked@example.test", nil
	}}
	state := policyTransaction{}
	if p.decide(t.Context(), policyAttrs("RCPT", "x", "blocked@example.test", 0), &state) != policyDefer {
		t.Fatal("blocked RCPT accepted")
	}
	if len(state.recipients) != 0 {
		t.Fatal("rejected RCPT counted")
	}
	for i := 0; i < MaxPolicyRecipients; i++ {
		if p.decide(t.Context(), policyAttrs("RCPT", "x", "valid@example.test", 0), &state) != "DUNNO" {
			t.Fatal("recipient limit too small")
		}
	}
	if !strings.HasPrefix(p.decide(t.Context(), policyAttrs("RCPT", "x", "valid@example.test", 0), &state), "452 ") {
		t.Fatal("recipient limit not enforced")
	}
	if p.decide(t.Context(), policyAttrs("END-OF-MESSAGE", "x", "", MaxPolicyRecipients), &state) != "DUNNO" {
		t.Fatal("accepted recipient count corrupted by rejected attempt")
	}
}

func TestPolicyFramingAndConnectionCancellation(t *testing.T) {
	for _, frame := range []string{"request=x\nrequest=y\n\n", "bad name=x\n\n", "request=x\x00\n\n", strings.Repeat("x", 2048) + "=a\n\n", "request=x\n"} {
		if _, err := readPolicy(bufio.NewReaderSize(strings.NewReader(frame), 2048)); err == nil {
			t.Fatal("unsafe frame accepted")
		}
	}
	var fields strings.Builder
	for i := 0; i < 65; i++ {
		fmt.Fprintf(&fields, "a%s=%s\n", strings.Repeat("x", i), strings.Repeat("v", 300))
	}
	fields.WriteString("\n")
	if _, err := readPolicy(bufio.NewReaderSize(strings.NewReader(fields.String()), 2048)); err == nil {
		t.Fatal("unbounded attributes/frame")
	}
	ctx, cancel := context.WithCancel(context.Background())
	a, b := net.Pipe()
	defer b.Close()
	done := make(chan struct{})
	go func() { PolicyServer{}.ServeConn(ctx, a); close(done) }()
	cancel()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("canceled policy connection did not close")
	}
}

func TestPolicyWirePersistentConnection(t *testing.T) {
	a, b := net.Pipe()
	defer b.Close()
	b.SetDeadline(time.Now().Add(time.Second))
	p := PolicyServer{Check: func(context.Context, []string) (bool, error) { return true, nil }}
	go p.ServeConn(context.Background(), a)
	reader := bufio.NewReader(b)
	for _, attrs := range []map[string]string{policyAttrs("RCPT", "wire.1", "one@example.test", 0), policyAttrs("END-OF-MESSAGE", "wire.1", "one@example.test", 1)} {
		for k, v := range attrs {
			fmt.Fprintf(b, "%s=%s\n", k, v)
		}
		fmt.Fprint(b, "\n")
		line, err := reader.ReadString('\n')
		if err != nil || line != "action=DUNNO\n" {
			t.Fatal(line, err)
		}
		line, err = reader.ReadString('\n')
		if err != nil || line != "\n" {
			t.Fatal("response frame terminator", err)
		}
	}
}
