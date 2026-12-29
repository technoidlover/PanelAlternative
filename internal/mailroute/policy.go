package mailroute

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"net"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	PolicyContext       = "hosting-native-staged-eod-v1"
	MaxPolicyRecipients = 50
	MaxPolicyBytes      = 16384
	MaxPolicySize       = 1048576
	PolicyTTL           = 120 * time.Second
	policyDefer         = "451 4.3.0 Recipient authorization unavailable; retry later"
)

type RecipientCheck func(context.Context, []string) (bool, error)
type PolicyServer struct {
	Check     RecipientCheck
	Authorize func(net.Conn) bool
	Now       func() time.Time
}

func readPolicy(reader *bufio.Reader) (map[string]string, error) {
	attributes := map[string]string{}
	total := 0
	for {
		line, err := reader.ReadSlice('\n')
		if err != nil {
			return nil, err
		}
		total += len(line)
		if len(line) > 2048 || total > MaxPolicyBytes {
			return nil, errors.New("policy frame too large")
		}
		value := string(line[:len(line)-1])
		if value == "" {
			return attributes, nil
		}
		if !utf8.ValidString(value) {
			return nil, errors.New("invalid policy encoding")
		}
		for _, r := range value {
			if r < 32 || r == 127 {
				return nil, errors.New("invalid policy attribute")
			}
		}
		name, value, ok := strings.Cut(value, "=")
		if !ok || name == "" || len(name) > 64 || len(attributes) >= 64 {
			return nil, errors.New("invalid policy frame")
		}
		for _, c := range name {
			if !(c >= 'a' && c <= 'z' || c == '_') {
				return nil, errors.New("invalid policy name")
			}
		}
		if _, exists := attributes[name]; exists {
			return nil, errors.New("duplicate policy attribute")
		}
		attributes[name] = value
	}
}

type policyTransaction struct {
	instance, sender string
	started          time.Time
	recipients       []string
	closed           bool
}

func policyNumber(raw string, max int) (int, bool) {
	if raw == "" || len(raw) > 10 {
		return 0, false
	}
	for _, c := range raw {
		if c < '0' || c > '9' {
			return 0, false
		}
	}
	v, err := strconv.Atoi(raw)
	return v, err == nil && v >= 0 && v <= max
}

func (p PolicyServer) now() time.Time {
	if p.Now != nil {
		return p.Now()
	}
	return time.Now()
}

func (p PolicyServer) decide(ctx context.Context, attrs map[string]string, state *policyTransaction) string {
	instance := attrs["instance"]
	sender, hasSender := attrs["sender"]
	validInstance := instance != "" && len(instance) <= 128
	for _, c := range instance {
		if c < 33 || c > 126 {
			validInstance = false
		}
	}
	if attrs["request"] != "smtpd_access_policy" || attrs["policy_context"] != PolicyContext || !validInstance || !hasSender || len(sender) > 254 {
		state.closed = true
		return policyDefer
	}
	stage := attrs["protocol_state"]
	if stage != "RCPT" && stage != "END-OF-MESSAGE" {
		state.closed = true
		return policyDefer
	}
	if instance != state.instance {
		*state = policyTransaction{instance: instance, sender: sender, started: p.now()}
	}
	if state.closed || state.sender != sender || p.now().Sub(state.started) < 0 || p.now().Sub(state.started) >= PolicyTTL {
		state.closed = true
		return policyDefer
	}
	if stage == "RCPT" {
		address := attrs["recipient"]
		if !validAddress(address) {
			return "550 5.1.1 Unknown native mailbox"
		}
		if len(state.recipients) >= MaxPolicyRecipients {
			return "452 4.5.3 Too many recipients"
		}
		ok, err := p.check(ctx, []string{address})
		if err != nil || !ok {
			return policyDefer
		}
		if p.now().Before(state.started) || p.now().Sub(state.started) >= PolicyTTL {
			state.closed = true
			return policyDefer
		}
		state.recipients = append(state.recipients, address)
		return "DUNNO"
	}
	state.closed = true
	count, valid := policyNumber(attrs["recipient_count"], MaxPolicyRecipients)
	if !valid || count == 0 || count != len(state.recipients) {
		return policyDefer
	}
	if count == 1 && attrs["recipient"] != state.recipients[0] || count > 1 && attrs["recipient"] != "" {
		return policyDefer
	}
	_, valid = policyNumber(attrs["size"], MaxPolicySize)
	if !valid {
		return policyDefer
	}
	ok, err := p.check(ctx, state.recipients)
	if err != nil || !ok {
		return policyDefer
	}
	if p.now().Before(state.started) || p.now().Sub(state.started) >= PolicyTTL {
		return policyDefer
	}
	return "DUNNO"
}

func (p PolicyServer) check(ctx context.Context, recipients []string) (bool, error) {
	if p.Check == nil {
		return false, errors.New("recipient checker unavailable")
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	return p.Check(ctx, recipients)
}

func (p PolicyServer) ServeConn(ctx context.Context, connection net.Conn) {
	defer connection.Close()
	stop := context.AfterFunc(ctx, func() { connection.Close() })
	defer stop()
	reader := bufio.NewReaderSize(connection, 2048)
	state := policyTransaction{}
	for i := 0; i < 1000; i++ {
		if ctx.Err() != nil {
			return
		}
		if connection.SetReadDeadline(time.Now().Add(PolicyTTL)) != nil {
			return
		}
		attrs, err := readPolicy(reader)
		if err != nil {
			return
		}
		action := p.decide(ctx, attrs, &state)
		if connection.SetWriteDeadline(time.Now().Add(5*time.Second)) != nil {
			return
		}
		if _, err = fmt.Fprintf(connection, "action=%s\n\n", action); err != nil {
			return
		}
	}
}

func (p PolicyServer) Serve(ctx context.Context, listener net.Listener) error {
	return serveAuthorized(ctx, listener, p.Authorize, p.ServeConn)
}
