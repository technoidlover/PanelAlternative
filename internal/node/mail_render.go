package node

import (
	"fmt"
	"time"
)

func renderMailConfig(username string, port int, uid, gid uint32, config, run string) string {
	return fmt.Sprintf(`# hosting-native-mail-v1 %s
protocols = imap lmtp
listen = 127.0.0.1
base_dir = %s
state_dir = %s
instance_name = hosting-native-mail-%s
log_path = /dev/stderr
info_log_path = /dev/stderr
ssl = required
ssl_min_protocol = TLSv1.2
ssl_cert = </etc/letsencrypt/live/hostingmail.minhtech.com.vn/fullchain.pem
ssl_key = </etc/letsencrypt/live/hostingmail.minhtech.com.vn/privkey.pem
auth_mechanisms = plain login
disable_plaintext_auth = yes
auth_cache_size = 0
auth_worker_max_count = 2
auth_username_format = %%Lu
auth_verbose = no
auth_debug = no
auth_debug_passwords = no
auth_verbose_passwords = no
mail_debug = no
mail_location = maildir:~/Maildir
mail_full_filesystem_access = no
maildir_copy_with_hardlinks = no
mail_uid = %d
mail_gid = %d
first_valid_uid = %d
last_valid_uid = %d
first_valid_gid = %d
last_valid_gid = %d
passdb {
  driver = passwd-file
  args = scheme=ARGON2ID username_format=%%u %s/passwd
}
userdb {
  driver = passwd-file
  args = username_format=%%u %s/passwd
}
namespace inbox {
  inbox = yes
}
service imap-login {
  inet_listener imap {
    port = 0
  }
  inet_listener imaps {
    address = 127.0.0.1
    port = %d
    ssl = yes
  }
}
service pop3-login {
  inet_listener pop3 {
    port = 0
  }
  inet_listener pop3s {
    port = 0
  }
}
service auth {
  user = root
  vsz_limit = 2G
  unix_listener auth-userdb {
    mode = 0600
    user = %s
    group = %s
  }
}
service auth-worker {
  user = root
  process_limit = 2
  vsz_limit = 2G
}
service lmtp {
  user = %s
  group = %s
  unix_listener lmtp {
    mode = 0600
    user = root
    group = root
  }
  unix_listener lmtp-postfix {
    mode = 0600
    user = postfix
    group = postfix
  }
}
`, username, run, run, username, uid, gid, uid, uid, gid, gid, config, config, port, LinuxUsername(username), LinuxUsername(username), LinuxUsername(username), LinuxUsername(username))
}

func renderMailUnit(username, account, config string) string {
	return fmt.Sprintf(`# hosting-native-mail-v1 %s
[Unit]
Description=Hosting Native Mail for %s
Requires=%s %s
After=%s %s
RequiresMountsFor=%s
[Service]
Type=simple
Slice=%s
ExecCondition=+%s --mail-guard %s
ExecStartPre=/usr/bin/doveconf -c %s/dovecot.conf -h protocols
ExecStart=/usr/sbin/dovecot -F -c %s/dovecot.conf
ExecReload=/bin/kill -HUP $MAINPID
Restart=on-failure
RestartSec=2s
KillMode=control-group
TimeoutStopSec=10s
SendSIGKILL=yes
UMask=0077
RuntimeDirectory=hosting-native-mail/%s
RuntimeDirectoryMode=0755
NoNewPrivileges=yes
PrivateTmp=yes
PrivateDevices=yes
ProtectHome=yes
ProtectSystem=strict
ProtectKernelTunables=yes
ProtectKernelModules=yes
ProtectControlGroups=yes
RestrictSUIDSGID=yes
RestrictRealtime=yes
LockPersonality=yes
ReadWritePaths=%s/mail /run/hosting-native-mail/%s
InaccessiblePaths=-/run/dbus/system_bus_socket -/run/systemd/private
RestrictAddressFamilies=AF_UNIX AF_INET
IPAddressDeny=any
IPAddressAllow=localhost
[Install]
WantedBy=multi-user.target
`, username, username, SystemdSliceName(username), mailTimerName(username), SystemdSliceName(username), mailTimerName(username), account, SystemdSliceName(username), DefaultMailAgentBinary, username, config, config, username, account, username)
}

func renderMailTimer(username string, deadline time.Time) string {
	// Round down: systemd's calendar resolution must never authorize past the proof deadline.
	return fmt.Sprintf(`# hosting-native-mail-v1 %s
[Unit]
Description=Absolute mail proof expiry for %s
[Timer]
OnCalendar=%s UTC
AccuracySec=1us
RandomizedDelaySec=0
Persistent=yes
Unit=%s
[Install]
WantedBy=timers.target
`, username, username, deadline.UTC().Format("2006-01-02 15:04:05"), mailExpiryName(username))
}

func renderMailExpiry(username string) string {
	return fmt.Sprintf(`# hosting-native-mail-v1 %s
[Unit]
Description=Close expired hosting mail sessions for %s
[Service]
Type=oneshot
ExecStart=/usr/bin/systemctl stop %s
`, username, username, MailServiceName(username))
}
