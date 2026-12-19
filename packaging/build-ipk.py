#!/usr/bin/env python3
"""Genera paquetes .ipk para OpenWrt (tar.gz con debian-binary, control y data).

uso: build-ipk.py VERSION ARQUITECTURA_OPENWRT BINARIO SALIDA.ipk
"""
import io, sys, tarfile, time, gzip

version, arch, binary, out = sys.argv[1:5]
now = int(time.time())

def tar_gz(entries):
    raw = io.BytesIO()
    with tarfile.open(fileobj=raw, mode="w", format=tarfile.GNU_FORMAT) as t:
        for name, kind, mode, data in entries:
            ti = tarfile.TarInfo(name)
            ti.mtime, ti.uid, ti.gid, ti.uname, ti.gname, ti.mode = now, 0, 0, "root", "root", mode
            if kind == "dir":
                ti.type = tarfile.DIRTYPE
                t.addfile(ti)
            else:
                ti.size = len(data)
                t.addfile(ti, io.BytesIO(data))
    gz = io.BytesIO()
    with gzip.GzipFile(fileobj=gz, mode="wb", mtime=now, compresslevel=9) as g:
        g.write(raw.getvalue())
    return gz.getvalue()

bin_data = open(binary, "rb").read()
data = tar_gz([
    ("./", "dir", 0o755, b""),
    ("./usr/", "dir", 0o755, b""),
    ("./usr/bin/", "dir", 0o755, b""),
    ("./usr/bin/dhcpd-tui", "file", 0o755, bin_data),
])

control = f"""Package: dhcpd-tui
Version: {version}
Depends: libc
Section: net
Architecture: {arch}
Installed-Size: {len(bin_data)}
Maintainer: dhcpd-tui <root@localhost>
Description: TUI estilo Turbo Vision para administrar el DHCP (dnsmasq) de OpenWrt.
 Edita /etc/config/dhcp (pool, reservas, opciones, bloqueos) y muestra los
 leases. No ejecuta servidor propio. Uso: dhcpd-tui (por SSH con -t).
""".encode()

ctrl = tar_gz([
    ("./", "dir", 0o755, b""),
    ("./control", "file", 0o644, control),
])

# Formato nativo de OpenWrt: tar.gz externo con tres miembros.
raw = io.BytesIO()
with tarfile.open(fileobj=raw, mode="w", format=tarfile.GNU_FORMAT) as t:
    for name, blob in (("./debian-binary", b"2.0\n"), ("./data.tar.gz", data), ("./control.tar.gz", ctrl)):
        ti = tarfile.TarInfo(name)
        ti.mtime, ti.uid, ti.gid, ti.uname, ti.gname, ti.mode, ti.size = now, 0, 0, "root", "root", 0o644, len(blob)
        t.addfile(ti, io.BytesIO(blob))
with gzip.GzipFile(out, mode="wb", mtime=now, compresslevel=9) as g:
    g.write(raw.getvalue())
print("generado", out)
