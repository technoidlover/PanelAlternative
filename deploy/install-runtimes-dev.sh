#!/usr/bin/env bash
set -euo pipefail
[[ $(id -u) -eq 0 ]] || { echo 'Run as root' >&2; exit 1; }
[[ $(uname -m) == x86_64 ]] || { echo 'This development runtime package targets Linux x86_64' >&2; exit 1; }
export DEBIAN_FRONTEND=noninteractive NEEDRESTART_MODE=l
had_php=false
if dpkg-query -W -f='${Status}' php8.3-fpm 2>/dev/null | grep -q 'install ok installed'; then had_php=true; fi
apt-get update -qq
apt-get install -y --no-install-recommends php8.3-fpm php8.3-cli php8.3-curl php8.3-mbstring php8.3-xml curl xz-utils ca-certificates
if [[ $had_php == false ]]; then systemctl disable --now php8.3-fpm; fi

version=v24.23.0
archive=node-v24.23.0-linux-x64.tar.xz
expected=2fc22187ff0f84142061112bb34fa8e1f5161172f0735b8aa98ba45917fa2369
prefix=/opt/hosting-native/runtimes/node24
cache=/var/cache/hosting-native
install -d -m 0700 "$cache"
install -d -m 0755 /opt/hosting-native/runtimes /etc/hosting-native-runtime /run/hosting-native-apps
[[ ! -L "$prefix" ]] || { echo 'Refusing symlink runtime prefix' >&2; exit 1; }
if [[ -e "$prefix/bin/node" && ! -f "$prefix/.hosting-native-runtime" ]]; then echo 'Unmanaged Node runtime exists; inspect before installation' >&2; exit 1; fi
if [[ ! -f "$prefix/.hosting-native-runtime" ]]; then
 curl --fail --location --proto '=https' --tlsv1.2 --retry 3 "https://nodejs.org/dist/$version/$archive" -o "$cache/$archive"
 printf '%s  %s\n' "$expected" "$cache/$archive" | sha256sum --check --status
 install -d -m 0755 "$prefix"
 [[ $(readlink -f "$prefix") == /opt/hosting-native/runtimes/node24 ]] || { echo 'Unexpected runtime destination' >&2; exit 1; }
 tar -xJf "$cache/$archive" -C "$prefix" --strip-components=1 --no-same-owner
 printf '%s %s\n' "$version" "$expected" > "$prefix/.hosting-native-runtime"
 chmod 0644 "$prefix/.hosting-native-runtime"
fi
[[ $("$prefix/bin/node" --version) == "$version" ]] || { echo 'Unexpected installed Node version' >&2; exit 1; }
/usr/sbin/php-fpm8.3 --version | head -n 1
"$prefix/bin/node" --version
printf 'Native runtime binaries installed; tenant applications remain managed by hosting-agent.\n'
