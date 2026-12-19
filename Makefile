VERSION ?= 1.1.1
LDFLAGS := -s -w -X main.version=$(VERSION)
GO      := CGO_ENABLED=0 go

.PHONY: installer sums apk ipk all test clean arm64 armv7 armv6 armv5 amd64 native deb openwrt mipsle mips

all: arm64 armv7 armv6 armv5 amd64

dist:
	mkdir -p dist

# Raspberry Pi 3/4/5, placas ARM de 64 bits
arm64: dist
	GOOS=linux GOARCH=arm64 $(GO) build -trimpath -ldflags "$(LDFLAGS)" -o dist/dhcpd-tui-linux-arm64 .

# Raspberry Pi 2/3 con sistema de 32 bits, BeagleBone, etc.
armv7: dist
	GOOS=linux GOARCH=arm GOARM=7 $(GO) build -trimpath -ldflags "$(LDFLAGS)" -o dist/dhcpd-tui-linux-armv7 .

# Raspberry Pi 1 / Zero
armv6: dist
	GOOS=linux GOARCH=arm GOARM=6 $(GO) build -trimpath -ldflags "$(LDFLAGS)" -o dist/dhcpd-tui-linux-armv6 .

# Debian armel (sin coma flotante por hardware)
armv5: dist
	GOOS=linux GOARCH=arm GOARM=5 $(GO) build -trimpath -ldflags "$(LDFLAGS)" -o dist/dhcpd-tui-linux-armv5 .

amd64: dist
	GOOS=linux GOARCH=amd64 $(GO) build -trimpath -ldflags "$(LDFLAGS)" -o dist/dhcpd-tui-linux-amd64 .

# Paquetes Debian: arm64, armhf (valido para ARMv6 y ARMv7), armel y amd64
deb: all
	python3 packaging/build-deb.py $(VERSION) arm64 dist/dhcpd-tui-linux-arm64 contrib/dhcpd-tui.service dist/dhcpd-tui_$(VERSION)_arm64.deb
	python3 packaging/build-deb.py $(VERSION) armhf dist/dhcpd-tui-linux-armv6 contrib/dhcpd-tui.service dist/dhcpd-tui_$(VERSION)_armhf.deb
	python3 packaging/build-deb.py $(VERSION) armel dist/dhcpd-tui-linux-armv5 contrib/dhcpd-tui.service dist/dhcpd-tui_$(VERSION)_armel.deb
	python3 packaging/build-deb.py $(VERSION) amd64 dist/dhcpd-tui-linux-amd64 contrib/dhcpd-tui.service dist/dhcpd-tui_$(VERSION)_amd64.deb

# Routers OpenWrt (usar con -openwrt): mipsel (MT76xx, ath79 LE), mips (ath79 BE)
mipsle: dist
	GOOS=linux GOARCH=mipsle GOMIPS=softfloat $(GO) build -trimpath -ldflags "$(LDFLAGS)" -o dist/dhcpd-tui-linux-mipsle .

mips: dist
	GOOS=linux GOARCH=mips GOMIPS=softfloat $(GO) build -trimpath -ldflags "$(LDFLAGS)" -o dist/dhcpd-tui-linux-mips .

# Todo lo necesario para OpenWrt (arm64/armv7 y amd64 ya están en "all")
openwrt: mipsle mips arm64 armv7 amd64

# Paquetes OpenWrt (.ipk) para las arquitecturas más comunes; para otra:
#   python3 packaging/build-ipk.py VERSION ARQ_OPENWRT BINARIO SALIDA.ipk
ipk: openwrt
	python3 packaging/build-ipk.py $(VERSION) mipsel_24kc dist/dhcpd-tui-linux-mipsle dist/dhcpd-tui_$(VERSION)_mipsel_24kc.ipk
	python3 packaging/build-ipk.py $(VERSION) mips_24kc dist/dhcpd-tui-linux-mips dist/dhcpd-tui_$(VERSION)_mips_24kc.ipk
	python3 packaging/build-ipk.py $(VERSION) aarch64_generic dist/dhcpd-tui-linux-arm64 dist/dhcpd-tui_$(VERSION)_aarch64_generic.ipk
	python3 packaging/build-ipk.py $(VERSION) arm_cortex-a7_neon-vfpv4 dist/dhcpd-tui-linux-armv7 dist/dhcpd-tui_$(VERSION)_arm_cortex-a7_neon-vfpv4.ipk
	python3 packaging/build-ipk.py $(VERSION) x86_64 dist/dhcpd-tui-linux-amd64 dist/dhcpd-tui_$(VERSION)_x86_64.ipk

# Paquetes .apk (OpenWrt >= 25.12, apk-tools 3); requiere Docker
apk: openwrt
	packaging/build-apk.sh $(VERSION)

# Tarball con binarios Linux + install.sh (systemd)
installer: all
	rm -rf dist/dhcpd-tui-$(VERSION) && mkdir -p dist/dhcpd-tui-$(VERSION)/contrib
	cp dist/dhcpd-tui-linux-arm64 dist/dhcpd-tui-linux-armv7 dist/dhcpd-tui-linux-armv6 dist/dhcpd-tui-linux-armv5 dist/dhcpd-tui-linux-amd64 install.sh LICENSE README.md dist/dhcpd-tui-$(VERSION)/
	cp contrib/dhcpd-tui.service dist/dhcpd-tui-$(VERSION)/contrib/
	tar -C dist -czf dist/dhcpd-tui-$(VERSION)-installer.tar.gz dhcpd-tui-$(VERSION)
	rm -rf dist/dhcpd-tui-$(VERSION)

# Sumas SHA-256 de todos los artefactos de dist/
sums:
	cd dist && rm -f SHA256SUMS SHA256SUMS-openwrt.txt && shasum -a 256 *.tar.gz *.deb *.ipk *.apk dhcpd-tui-linux-* > SHA256SUMS

native:
	$(GO) build -ldflags "$(LDFLAGS)" -o dhcpd-tui .

test:
	go vet ./... && go test ./...

clean:
	rm -rf dist dhcpd-tui
