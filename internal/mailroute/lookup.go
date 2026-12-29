package mailroute

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"regexp"
	"strings"
)

type LookupFunc func(context.Context, string, string) string
type Store struct{ DB *sql.DB }

var localPart = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{0,63}$`)
var username = regexp.MustCompile(`^[a-z][a-z0-9]{2,23}$`)
var label = regexp.MustCompile(`^[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?$`)

func validDomain(domain string) bool {
	if len(domain) > 253 || domain != strings.ToLower(domain) || !strings.Contains(domain, ".") {
		return false
	}
	for _, part := range strings.Split(domain, ".") {
		if !label.MatchString(part) {
			return false
		}
	}
	return true
}
func validAddress(address string) bool {
	parts := strings.Split(address, "@")
	return len(address) <= 254 && len(parts) == 2 && localPart.MatchString(parts[0]) && !strings.Contains(parts[0], "..") && !strings.HasSuffix(parts[0], ".") && validDomain(parts[1])
}

// Inactive mail domains remain owned destinations, so temporary suspension cannot turn mail into relay traffic.
const domainSQL = `SELECT EXISTS(SELECT 1 FROM hosting_mail_domains m JOIN hosting_domains d ON d.id=m.domain_id AND d.account_id=m.account_id JOIN accounts a ON a.id=m.account_id WHERE d.hostname=$1 AND d.state='present' AND m.state='verified' AND m.verification_expires_at>clock_timestamp() AND a.lifecycle NOT IN ('deleting','deleted'))`
const recipientSQL = `SELECT a.username,
 a.lifecycle='ready' AND a.restrictions='[]'::jsonb AND a.mail_port IS NOT NULL
 AND NOT EXISTS(SELECT 1 FROM jobs j WHERE j.account_id=a.id AND j.status IN ('queued','running'))
 AND m.state='verified' AND m.verification_expires_at>clock_timestamp() AND d.state='present'
 FROM hosting_mailboxes b JOIN hosting_mail_domains m ON m.id=b.mail_domain_id AND m.account_id=b.account_id
 JOIN hosting_domains d ON d.id=m.domain_id AND d.account_id=m.account_id JOIN accounts a ON a.id=b.account_id
 WHERE b.local_part=$1 AND d.hostname=$2 AND b.state='present' AND a.lifecycle NOT IN ('deleting','deleted')`

// One statement gives the final decision a consistent snapshot across all recipients.
const recipientsCheckSQL = `SELECT count(DISTINCT r.address)
 FROM jsonb_array_elements_text($1::jsonb) AS r(address)
 JOIN hosting_domains d ON d.hostname=split_part(r.address,'@',2)
 JOIN hosting_mail_domains m ON m.domain_id=d.id AND m.account_id=d.account_id
 JOIN accounts a ON a.id=m.account_id
 JOIN hosting_mailboxes b ON b.account_id=a.id AND b.mail_domain_id=m.id AND b.local_part=split_part(r.address,'@',1)
 WHERE true
 AND b.state='present' AND a.lifecycle='ready' AND a.restrictions='[]'::jsonb AND a.mail_port IS NOT NULL
 AND NOT EXISTS(SELECT 1 FROM jobs j WHERE j.account_id=a.id AND j.status IN ('queued','running'))
 AND m.state='verified' AND m.verification_expires_at>clock_timestamp() AND d.state='present'`

func (s Store) CheckRecipients(ctx context.Context, recipients []string) (bool, error) {
	if len(recipients) == 0 || len(recipients) > MaxPolicyRecipients {
		return false, nil
	}
	unique := make(map[string]bool, len(recipients))
	addresses := make([]string, 0, len(recipients))
	for _, address := range recipients {
		if !validAddress(address) {
			return false, nil
		}
		if !unique[address] {
			unique[address] = true
			addresses = append(addresses, address)
		}
	}
	raw, _ := json.Marshal(addresses)
	var count int
	err := s.DB.QueryRowContext(ctx, recipientsCheckSQL, string(raw)).Scan(&count)
	return err == nil && count == len(unique), err
}

func (s Store) Lookup(ctx context.Context, table, key string) string {
	if table == "domains" {
		if !validDomain(key) {
			return "NOTFOUND "
		}
		var found bool
		if err := s.DB.QueryRowContext(ctx, domainSQL, key).Scan(&found); err != nil {
			return "TEMP 4.3.0 Routing database unavailable"
		}
		if found {
			return "OK 1"
		}
		return "NOTFOUND "
	}
	if table != "recipients" && table != "transport" {
		return "PERM Unknown routing table"
	}
	if !validAddress(key) {
		return "NOTFOUND "
	}
	parts := strings.SplitN(key, "@", 2)
	var owner string
	var eligible bool
	err := s.DB.QueryRowContext(ctx, recipientSQL, parts[0], parts[1]).Scan(&owner, &eligible)
	if errors.Is(err, sql.ErrNoRows) {
		return "NOTFOUND "
	}
	if err != nil {
		return "TEMP 4.3.0 Routing database unavailable"
	}
	if !eligible {
		return "TEMP 4.3.0 Mailbox temporarily unavailable"
	}
	if !username.MatchString(owner) {
		return "TEMP 4.3.0 Invalid routing ownership"
	}
	if table == "recipients" {
		return "OK 1"
	}
	return "OK lmtp:unix:/run/hosting-native-mail/" + owner + "/lmtp-postfix"
}
