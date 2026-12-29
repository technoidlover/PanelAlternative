#!/usr/bin/env python3
"""Read-only cleanup assertions for this development VPS after owned fixtures end."""
import json
import pathlib
import pwd
import stat
import subprocess

assert not [user for user in pwd.getpwall() if user.pw_name.startswith('hp_')], 'Active hosting UID remains'
for root in ('/run/hosting-native-mail',):
    path=pathlib.Path(root)
    assert not path.exists() or not list(path.iterdir()), 'Mail runtime resources remain'
systemd=pathlib.Path('/etc/systemd/system')
assert not list(systemd.rglob('hosting-native-mail-*')), 'Mail units or enablement links remain'
config=pathlib.Path('/etc/hosting-native-mail')
if config.exists():
    for directory in config.iterdir():
        assert directory.is_dir() and not directory.is_symlink()
        assert set(p.name for p in directory.iterdir())=={'state.json'}, 'Secret/config files remain'
        marker=directory/'state.json'
        metadata=marker.lstat()
        assert metadata.st_uid==0 and metadata.st_gid==0 and stat.S_IMODE(metadata.st_mode)==0o600
        state=json.loads(marker.read_text())
        assert state.get('tombstone') is True and 'digest' not in state, 'Expected secret-free deletion fence'
query="SELECT count(*) FROM accounts WHERE lifecycle<>'deleted' OR mail_port IS NOT NULL UNION ALL SELECT count(*) FROM hosting_mailboxes WHERE state<>'absent' OR password_hash<>''"
result=subprocess.run(['runuser','-u','hostingpanel','--','psql','-X','hosting_panel','-Atc',query],capture_output=True,text=True,check=True)
assert result.stdout.split()==['0','0'], 'Mailbox credentials/ports or active hosting remain'
for unit in ('dovecot.service','dovecot.socket'):
    result=subprocess.run(['systemctl','is-enabled',unit],capture_output=True,text=True)
    assert result.stdout.strip()=='masked'
assert subprocess.check_output(['postconf','-h','smtpd_recipient_restrictions'],text=True).strip()=='reject'
assert subprocess.check_output(['postqueue','-j'],text=True).strip()==''
for name in ('browser-test-key.json','.mailbox-ui-fixture.json','.mailbox-ui-login.json'):
    assert not (pathlib.Path('/opt/hosting-native')/name).exists(), 'Temporary verification secret remains'
print('PASS no hosting/mail credentials, ports, Maildirs, runtime sockets, unit files or enablement links remain; only secret-free deletion fences retained')
