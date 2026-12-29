#!/usr/bin/env bash
set -euo pipefail
[[ $(id -u) -eq 0 ]] || { echo 'Run as root' >&2; exit 1; }
[[ $(uname -m) == x86_64 ]] || { echo 'This runtime layout targets Ubuntu amd64' >&2; exit 1; }
. /etc/os-release
[[ $ID == ubuntu && $VERSION_ID == 24.04 ]] || { echo 'Expected Ubuntu 24.04' >&2; exit 1; }
export DEBIAN_FRONTEND=noninteractive NEEDRESTART_MODE=l
apt-get update -qq
apt-get install -y --no-install-recommends openjdk-21-jdk-headless dotnet-sdk-10.0 aspnetcore-runtime-10.0
java=/usr/lib/jvm/java-21-openjdk-amd64/bin/java
[[ -x $java && -x /usr/bin/dotnet ]]
"$java" -version 2>&1 | head -n 1 | grep -E '^openjdk version "21\.'
DOTNET_CLI_TELEMETRY_OPTOUT=1 /usr/bin/dotnet --list-runtimes | grep -E '^Microsoft.AspNetCore.App 10\.0\.'
printf 'Java21 and ASP.NET Core10 installed through signed Ubuntu packages. SDK/JDK are operator test tools; tenant build API is not enabled.\n'
