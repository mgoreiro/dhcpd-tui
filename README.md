# dhcpd-tui

Servidor DHCP autónomo para Linux (ARM, ARM64 y x86) con interfaz de texto
estilo **Turbo Vision**. Un único binario estático, sin dependencias.

## Compilar (desde cualquier máquina con Go ≥ 1.22)

```bash
make all        # dist/dhcpd-tui-linux-{arm64,armv7,armv6,amd64}
make test
```

| Binario | Dispositivos típicos |
|---|---|
| `arm64` | Raspberry Pi 3/4/5 (SO 64 bits), Orange Pi, servidores ARM |
| `armv7` | Raspberry Pi 2/3 (SO 32 bits), BeagleBone |
| `armv6` | Raspberry Pi 1 / Zero |

## Uso

```bash
sudo ./dhcpd-tui                 # servidor + interfaz (datos en /etc/dhcpd-tui)
sudo ./dhcpd-tui -headless       # solo servidor (systemd), registro por stdout
./dhcpd-tui -no-server           # solo interfaz: edita config.json y ve los leases
                                 # de un servidor -headless que corra aparte
```

Necesita root (o `CAP_NET_BIND_SERVICE` + `CAP_NET_RAW`) para el puerto UDP 67.
La interfaz de red debe tener una IP estática dentro de la subred que se sirve.
**No ejecute dos servidores DHCP en la misma red.**

Como servicio: copie el binario a `/usr/local/bin`, `contrib/dhcpd-tui.service`
a `/etc/systemd/system/` y ejecute `systemctl enable --now dhcpd-tui`.
Después puede abrir `dhcpd-tui -no-server -dir /etc/dhcpd-tui` para administrarlo;
el servicio recoge los cambios del `config.json` en ≤ 2 s sin reiniciar.

## Modo OpenWrt (solo interfaz, sin servidor propio)

En un router OpenWrt la TUI **no sirve DHCP**: edita `/etc/config/dhcp` con `uci`,
lee los leases de dnsmasq/odhcpd (`/tmp/dhcp.leases`) y recarga el servicio
(`/etc/init.d/dnsmasq reload`). Se activa solo si existe `/etc/openwrt_release`,
o con `-openwrt`.

```bash
make openwrt                      # mipsle, mips (softfloat), arm64, armv7, amd64
scp dist/dhcpd-tui-linux-mipsle root@192.168.1.1:/usr/bin/dhcpd-tui
ssh -t root@192.168.1.1 dhcpd-tui [-pool lan] [-leases FICHERO] [-init dnsmasq]
```

### Instalar en OpenWrt

Descarga los paquetes de la [última release](https://github.com/mgoreiro/dhcpd-tui/releases/latest)
y elige la arquitectura de tu router (`opkg print-architecture` u `apk --print-arch`):
`mipsel_24kc`, `mips_24kc`, `aarch64_generic`, `arm_cortex-a7_neon-vfpv4` o `x86_64`.
Comprueba la descarga con `SHA256SUMS-openwrt.txt` (`shasum -a 256 -c`).

**OpenWrt ≥ 25.12 (`apk`)** — paquetes **firmados**; la clave pública va una sola vez
a `/etc/apk/keys/` y después no hace falta `--allow-untrusted`:

```bash
scp dhcpd-tui.rsa.pub root@192.168.1.1:/etc/apk/keys/      # una vez (también en packaging/keys/)
scp dhcpd-tui-1.1.1-r0_mipsel_24kc.apk root@192.168.1.1:/tmp/
ssh root@192.168.1.1 apk add /tmp/dhcpd-tui-1.1.1-r0_mipsel_24kc.apk
```

Sin la clave, `apk` responde `UNTRUSTED signature`; en ese caso instala la clave o,
bajo tu responsabilidad, usa `apk add --allow-untrusted ...`.

**OpenWrt < 25.12 (`opkg`)** — los `.ipk` no están firmados:

```bash
scp dhcpd-tui_1.1.1_mipsel_24kc.ipk root@192.168.1.1:/tmp/
ssh root@192.168.1.1 opkg install /tmp/dhcpd-tui_1.1.1_mipsel_24kc.ipk
```

Después: `ssh -t root@192.168.1.1 dhcpd-tui`.

### Generar los paquetes

```bash
make ipk                    # dist/*.ipk (Python, sin dependencias)
make apk                    # dist/*.apk firmados (necesita Docker)
python3 packaging/build-ipk.py VERSION ARQ BINARIO SALIDA.ipk   # otra arquitectura
```

`make apk` firma con la clave privada `~/.config/dhcpd-tui/apk-signing.rsa` (o la
indicada en `APK_KEY=...`) y falla si no existe. **Esa clave no está en el repositorio:
guárdala y no la subas.** Si se pierde hay que crear otra
(`openssl genrsa -out CLAVE 4096`), publicar su `.pub` en `packaging/keys/` y reinstalarla
en los routers. Para firmar con otra clave, pasa su ruta en `APK_KEY`.

Mapeo: rango/lease/opciones del pool (`config dhcp 'lan'`), clientes = `config host`
(IP fija, nombre, lease; **Bloquear** = `ip 'ignore'`), opciones por cliente =
`config tag 'tui_<mac>'`. Las opciones que la TUI no entiende (`tag:`, `vendor:`...) se
conservan intactas. Interfaz, subred e IP del router se definen en
`/etc/config/network` (campos de solo lectura). Sin equivalente en dnsmasq: T1/T2,
next-server, DECLINE, exclusiones. F5 para/arranca el servicio (afecta también al DNS);
«Olvidar lease» reinicia dnsmasq brevemente. Los cambios hechos desde LuCI se recogen en ≤ 2 s.
Los binarios pesan ~5 MB: comprueba el espacio libre (`df -h /`) o usa `/tmp`/USB.

## Instalación

**Instalador** (copia el binario de tu arquitectura, instala la unidad y activa el servicio):

```bash
sudo ./install.sh              # --no-start: solo habilita; --uninstall: desinstala
```

**Paquetes Debian/Raspberry Pi OS** (`make deb` → `dist/*.deb`):

| Paquete | Sistema |
|---|---|
| `dhcpd-tui_*_arm64.deb` | Debian/Ubuntu/Pi OS 64 bits |
| `dhcpd-tui_*_armhf.deb` | Pi OS 32 bits (vale para ARMv6 y ARMv7) |
| `dhcpd-tui_*_armel.deb` | Debian armel |
| `dhcpd-tui_*_amd64.deb` | x86-64 |

```bash
sudo apt install ./dhcpd-tui_1.1.1_arm64.deb   # instala, habilita e inicia el servicio
sudo dhcpd-tui -no-server                      # administrar
```

Al instalar se crea una configuración inicial a partir de la primera interfaz
con IP; revísela (F2) antes de conectar el equipo a una red con otro DHCP.
`apt remove` detiene y deshabilita el servicio; `apt purge` borra `/etc/dhcpd-tui`.

## Interfaz

Barra de menús (F10 o Alt+letra, también con ratón), ventana de estado,
lista de clientes, registro y barra de atajos.

| Tecla | Acción | Tecla | Acción |
|---|---|---|---|
| F2 / c | Configuración del servidor | F5 / s | Iniciar / parar |
| F3 / o | Opciones DHCP globales | F6 / r | Reservar la IP actual del cliente |
| F4, Intro / e | Editar el cliente seleccionado | F7 / b | Bloquear / permitir |
| Ins / n | Nuevo cliente por MAC | F8 / f | Olvidar lease |
| F9 | Servicio systemd al arrancar el sistema (con `-no-server`) | F5 | con `-no-server` inicia/para el servicio systemd |
| Del | Eliminar perfil | Alt-X / q | Salir |

### Configuración individual por cliente (Intro sobre un cliente)
MAC, nombre de host, **IP reservada**, lease propio, y opciones propias:
router, **DNS**, dominio, NTP y opciones personalizadas. Lo que se deja vacío
hereda la configuración global. Los perfiles se guardan en `config.json`
y persisten aunque el cliente no esté conectado.

### Lease
Por defecto **6 horas**. Se cambia en F2 (formatos `6h`, `90m`, `1d12h`, `3600`)
o por cliente. Si un cliente pide menos tiempo se le respeta. T1/T2 son 50 % y
87,5 % salvo que se fijen en F3.

## Opciones DHCP soportadas
Máscara (1), desfase horario (2), router (3), DNS (6), nombre de host (12),
dominio (15), MTU (26), broadcast (28), NTP (42), WINS (44), lease (51),
T1/T2 (58/59), TFTP (66), fichero de arranque (67), dominios de búsqueda (119),
rutas estáticas sin clase (121, con ruta por defecto añadida automáticamente),
`siaddr`/next-server, y **cualquier otra** con `código:tipo:valor`
(tipos `string, ip, ips, u8, u16, u32, hex`). Mensajes: DISCOVER/OFFER,
REQUEST/ACK/NAK (incluye INIT-REBOOT y renovación), DECLINE (la IP se bloquea
10 min), RELEASE, INFORM, relay (giaddr), exclusiones de rango, modo
autoritativo y bloqueo de clientes.

## Ficheros
`config.json` (configuración y perfiles; escritura atómica) y `leases.json`
(se guarda cada 2 s si hay cambios, para cuidar las tarjetas SD; el historial
de leases caducados se conserva 30 días).

## Límites actuales
Una subred/interfaz por instancia; solo IPv4. Las respuestas a clientes que
aún no tienen IP se envían por difusión.

## Licencia
GNU General Public License v3.0 o posterior (`GPL-3.0-or-later`). Ver [LICENSE](LICENSE).
