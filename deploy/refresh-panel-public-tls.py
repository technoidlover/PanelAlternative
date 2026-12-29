#!/usr/bin/env python3
"""Publish a validated public certificate pair together, preserving local operator TLS."""
import grp
import os
import pathlib
import secrets
import ssl
import stat
import subprocess
import sys
import time

LINEAGE = pathlib.Path('/etc/letsencrypt/live/hostingmail.minhtech.com.vn')
DEST = pathlib.Path('/etc/hosting-native/public-tls')


def trusted_parents(path):
    for parent in reversed(path.parents):
        info = parent.lstat()
        assert stat.S_ISDIR(info.st_mode) and info.st_uid == 0 and info.st_mode & 0o022 == 0


def fsync_dir(path):
    fd = os.open(path, os.O_DIRECTORY | os.O_RDONLY)
    try:
        os.fsync(fd)
    finally:
        os.close(fd)


def refresh(restart=False):
    assert os.geteuid() == 0
    group = grp.getgrnam('hosting-panel').gr_gid
    trusted_parents(DEST)
    if not DEST.exists():
        DEST.mkdir(mode=0o750)
        os.chown(DEST, 0, group)
    info = DEST.lstat()
    assert stat.S_ISDIR(info.st_mode) and info.st_uid == 0 and info.st_gid == group and stat.S_IMODE(info.st_mode) == 0o750
    for name in ('cert.pem', 'chain.pem', 'fullchain.pem', 'privkey.pem'):
        target = (LINEAGE / name).resolve(strict=True)
        trusted_parents(target)
        info = target.lstat()
        assert stat.S_ISREG(info.st_mode) and info.st_uid == 0 and info.st_mode & 0o022 == 0
        if name == 'privkey.pem':
            assert info.st_mode & 0o077 == 0
    subprocess.run(['openssl', 'verify', '-CApath', '/etc/ssl/certs', '-untrusted', str(LINEAGE / 'chain.pem'),
                    '-verify_hostname', 'hostingmail.minhtech.com.vn', str(LINEAGE / 'cert.pem')], capture_output=True, check=True)
    subprocess.run(['openssl', 'x509', '-in', str(LINEAGE / 'cert.pem'), '-checkend', '86400', '-noout'], capture_output=True, check=True)
    generation = DEST / ('generation_' + str(time.time_ns()) + '_' + secrets.token_hex(4))
    generation.mkdir(mode=0o750)
    os.chown(generation, 0, group)
    for name in ('fullchain.pem', 'privkey.pem'):
        raw = (LINEAGE / name).read_bytes()
        fd = os.open(generation / name, os.O_WRONLY | os.O_CREAT | os.O_EXCL, 0o640)
        os.fchown(fd, 0, group)
        os.fchmod(fd, 0o640)
        with os.fdopen(fd, 'wb') as output:
            output.write(raw)
            output.flush()
            os.fsync(output.fileno())
    context = ssl.SSLContext(ssl.PROTOCOL_TLS_SERVER)
    context.load_cert_chain(generation / 'fullchain.pem', generation / 'privkey.pem')
    fsync_dir(generation)
    current = DEST / 'current'
    old = None
    if current.exists() or current.is_symlink():
        assert current.is_symlink() and current.lstat().st_uid == 0
        old = current.readlink()
        assert not old.is_absolute() and old.parent == pathlib.Path('.') and old.name.startswith('generation_')
        assert (DEST / old).resolve().parent == DEST
    temporary = DEST / ('.current-' + secrets.token_hex(8))
    temporary.symlink_to(generation.name)
    os.replace(temporary, current)
    fsync_dir(DEST)
    try:
        if restart:
            subprocess.run(['systemctl', 'try-restart', 'hosting-panel'], check=True, capture_output=True, timeout=45)
    except Exception:
        if old is not None:
            temporary.symlink_to(old)
            os.replace(temporary, current)
            fsync_dir(DEST)
            subprocess.run(['systemctl', 'try-restart', 'hosting-panel'], capture_output=True, timeout=45)
        raise
    print('PASS public panel certificate pair validated and published')


if __name__ == '__main__':
    try:
        assert sys.argv[1:] in ([], ['--renewal-hook'])
        renewal = sys.argv[1:] == ['--renewal-hook']
        if not renewal or pathlib.Path(os.environ.get('RENEWED_LINEAGE', '/nonmatching')).resolve() == LINEAGE.resolve():
            refresh(restart=renewal)
    except Exception:
        print('Public panel TLS refresh failed; inspect root-owned certificate configuration', file=sys.stderr)
        sys.exit(1)
