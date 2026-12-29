#!/usr/bin/env bash
set -euo pipefail
[[ $EUID -eq 0 ]] || { echo 'Run as root' >&2; exit 1; }
test -x /usr/bin/pg_createcluster
if pg_lsclusters --no-header | awk '$1==16 && $2=="hosting" {found=1} END {exit !found}'; then
  test -f /etc/postgresql/16/hosting/.hosting-native-tenant-cluster || { echo 'Refusing unmanaged existing hosting cluster' >&2; exit 1; }
else
  if ss -lntH | awk '{print $4}' | grep -Eq ':5433$'; then echo 'Port 5433 is already occupied' >&2; exit 1; fi
  pg_createcluster 16 hosting --port 5433 --start-conf auto -- --auth-local=peer --auth-host=reject
  touch /etc/postgresql/16/hosting/.hosting-native-tenant-cluster
  chmod 0600 /etc/postgresql/16/hosting/.hosting-native-tenant-cluster
fi
pg_conftool 16 hosting set listen_addresses ''
pg_conftool 16 hosting set shared_buffers 128MB
pg_conftool 16 hosting set max_connections 60
pg_ctlcluster 16 hosting start || pg_ctlcluster 16 hosting status
pg_ctlcluster 16 hosting reload
runuser -u postgres -- psql -X -h /var/run/postgresql -p 5433 -v ON_ERROR_STOP=1 -d postgres -c 'REVOKE CONNECT ON DATABASE postgres, template1 FROM PUBLIC;'

if command -v mariadbd >/dev/null && [[ ! -f /etc/mysql/mariadb.conf.d/60-hosting-native.cnf ]]; then
  echo 'Refusing to reconfigure an existing unmanaged MariaDB installation' >&2; exit 1
fi
export DEBIAN_FRONTEND=noninteractive
apt-get update -qq
apt-get install -y --no-install-recommends mariadb-server mariadb-client php8.3-pgsql php8.3-mysql
cat > /etc/mysql/mariadb.conf.d/60-hosting-native.cnf <<'EOF'
# Managed by hosting-native development bootstrap.
[mariadbd]
skip-networking
max_connections=60
innodb_buffer_pool_size=134217728
EOF
chmod 0644 /etc/mysql/mariadb.conf.d/60-hosting-native.cnf
systemctl restart mariadb
systemctl enable mariadb
/usr/bin/mariadb --no-defaults --protocol=socket --socket=/run/mysqld/mysqld.sock --user=root --batch --skip-column-names --execute 'SELECT VERSION();'
runuser -u postgres -- psql -X -h /var/run/postgresql -p 5433 -d postgres -At -c 'SELECT version();'
php8.3 -r 'echo "PDO drivers: ", implode(",", PDO::getAvailableDrivers()), PHP_EOL;'
