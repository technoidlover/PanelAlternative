// Package services defines the fixed native-service control boundary.
package services

type Definition struct {
	ID    string `json:"id"`
	Label string `json:"label"`
	Unit  string `json:"unit"`
}

var Catalog = []Definition{
	{"nginx", "HTTP Server (NGINX)", "nginx.service"},
	{"mariadb", "Database Server (MariaDB)", "mariadb.service"},
	{"postgresql", "Database Server (PostgreSQL)", "postgresql.service"},
	{"php83-fpm", "PHP-FPM 8.3", "php8.3-fpm.service"},
	{"postfix", "Mail Server (Postfix)", "postfix.service"},
	{"dovecot", "IMAP Server (Dovecot)", "dovecot.service"},
	{"dns", "DNS Server (BIND)", "named.service"},
}

func Lookup(id string) (Definition, bool) {
	for _, d := range Catalog {
		if d.ID == id {
			return d, true
		}
	}
	return Definition{}, false
}

func ValidAction(a string) bool {
	return a == "start" || a == "stop" || a == "restart" || a == "reload"
}

// These units are dependencies of the panel/agent. Destructive transitions
// require an external recovery coordinator, which is deliberately not exposed.
func AllowedAction(service, action string) bool {
	if _, ok := Lookup(service); !ok || !ValidAction(action) {
		return false
	}
	return (service != "nginx" && service != "postgresql") || action == "start" || action == "reload"
}
