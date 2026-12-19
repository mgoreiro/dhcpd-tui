#!/bin/sh
# Genera paquetes .apk (apk-tools 3, OpenWrt >= 25.12) usando `apk mkpkg` en Docker.
# uso: packaging/build-apk.sh VERSION   (requiere dist/dhcpd-tui-linux-* y Docker)
# Firma con $APK_KEY (por defecto ~/.config/dhcpd-tui/apk-signing.rsa); la clave
# pública está en packaging/keys/dhcpd-tui.rsa.pub y va en /etc/apk/keys/ del router.
set -e
VERSION=${1:-1.1.1}
KEY=${APK_KEY:-$HOME/.config/dhcpd-tui/apk-signing.rsa}
[ -f "$KEY" ] || { echo "falta la clave de firma $KEY (APK_KEY=...)" >&2; exit 1; }
cd "$(dirname "$0")/.."
docker run --rm -v "$PWD:/src" -v "$KEY:/key.rsa:ro" -e VERSION="$VERSION" alpine:edge sh -ec '
apk add -q apk-tools >/dev/null
mk() { # arq-openwrt binario
  rm -rf /tmp/root && mkdir -p /tmp/root/usr/bin
  install -m755 "/src/dist/$2" /tmp/root/usr/bin/dhcpd-tui
  apk mkpkg --info "name:dhcpd-tui" --info "version:$VERSION-r0" --info "arch:$1" \
    --info "license:GPL-3.0-or-later" \
    --info "description:TUI estilo Turbo Vision para administrar el DHCP (dnsmasq) de OpenWrt" \
    --info "url:https://github.com/mgoreiro/dhcpd-tui" --sign-key /key.rsa \
    --files /tmp/root --output "/src/dist/dhcpd-tui-$VERSION-r0_$1.apk"
}
mk mipsel_24kc dhcpd-tui-linux-mipsle
mk mips_24kc dhcpd-tui-linux-mips
mk aarch64_generic dhcpd-tui-linux-arm64
mk arm_cortex-a7_neon-vfpv4 dhcpd-tui-linux-armv7
mk x86_64 dhcpd-tui-linux-amd64
'
