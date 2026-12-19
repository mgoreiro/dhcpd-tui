// SPDX-License-Identifier: GPL-3.0-or-later

package openwrt

import (
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"reflect"
	"strconv"
	"strings"
	"time"

	"dhcpd-tui/internal/config"
	"dhcpd-tui/internal/dhcp"
)

// Detected indica si el sistema parece OpenWrt.
func Detected() bool {
	_, err := os.Stat("/etc/openwrt_release")
	return err == nil
}

// Backend lee y escribe el DHCP de OpenWrt (/etc/config/dhcp).
type Backend struct {
	Pool      string // sección "config dhcp" a administrar (por defecto "lan")
	LeaseFile string // vacío = autodetectar
	Init      string // script de init (vacío = dnsmasq u odhcpd)
	ConfFile  string // fichero UCI, solo para detectar cambios externos
	run       Runner
}

func New(pool, leaseFile, initName string) *Backend {
	if pool == "" {
		pool = "lan"
	}
	return &Backend{Pool: pool, LeaseFile: leaseFile, Init: initName, ConfFile: "/etc/config/dhcp", run: execRunner{}}
}

func (b *Backend) Label() string { return "OpenWrt UCI dhcp." + b.Pool }

func (b *Backend) initScript() string {
	name := b.Init
	if name == "" {
		name = "dnsmasq"
		if _, err := os.Stat("/etc/init.d/dnsmasq"); err != nil {
			if _, err := os.Stat("/etc/init.d/odhcpd"); err == nil {
				name = "odhcpd"
			}
		}
	}
	if strings.Contains(name, "/") {
		return name
	}
	return "/etc/init.d/" + name
}

// state es la fotografía de la configuración UCI que necesita Save.
type state struct {
	cfg     *config.Config
	pool    *section
	hosts   map[string]*section // mac -> sección host
	tags    map[string]*section
	opaque  []string            // dhcp_option del pool no representables
	hostTag map[string][]string // mac -> etiquetas ajenas
	base    uint32
	size    uint32
	secs    []*section
}

func (b *Backend) read() (*state, error) {
	out, err := b.run.Exec("", "uci", "-n", "export", "dhcp")
	if err != nil {
		return nil, fmt.Errorf("uci export dhcp: %w", err)
	}
	st := &state{secs: parseExport(out), hosts: map[string]*section{}, tags: map[string]*section{}, hostTag: map[string][]string{}}
	var first *section
	for _, s := range st.secs {
		switch s.Type {
		case "dhcp":
			if s.Name == b.Pool {
				st.pool = s
			}
			if first == nil && s.get("interface") != "" {
				first = s
			}
		case "tag":
			st.tags[s.Name] = s
		}
	}
	if st.pool == nil {
		if b.Pool != "lan" || first == nil {
			return nil, fmt.Errorf("no existe la sección 'config dhcp %s' en /etc/config/dhcp", b.Pool)
		}
		st.pool = first
	}
	iface := st.pool.get("interface")
	if iface == "" {
		iface = st.pool.Name
	}
	ip, mask, err := b.netInfo(iface)
	if err != nil {
		return nil, err
	}
	ones, bits := mask.Size()
	st.base = config.IPToUint(ip.Mask(mask))
	st.size = uint32(1) << uint(bits-ones)
	netw := &net.IPNet{IP: config.UintToIP(st.base), Mask: mask}

	cfg := &config.Config{
		Autostart: true, Interface: iface, ServerIP: ip.String(), Subnet: netw.String(), Authoritative: true,
		LeaseTime: config.Duration(12 * time.Hour), DeclineHold: config.Duration(10 * time.Minute),
	}
	start, limit := atoiDef(st.pool.get("start"), 100), atoiDef(st.pool.get("limit"), 150)
	if limit < 1 {
		limit = 1
	}
	cfg.RangeStart = config.UintToIP(st.base + uint32(start)).String()
	cfg.RangeEnd = config.UintToIP(st.base + uint32(start+limit-1)).String()
	if v := st.pool.get("leasetime"); v != "" {
		if d, ok := parseLease(v); ok {
			cfg.LeaseTime = config.Duration(d)
		}
	}
	var entries []string
	for _, e := range st.pool.Opts["dhcp_option"] {
		entries = append(entries, e)
	}
	cfg.Options, st.opaque = parseOptions(entries)

	for _, s := range st.secs {
		if s.Type != "host" {
			continue
		}
		macs := strings.Fields(strings.ReplaceAll(s.get("mac"), ",", " "))
		if len(macs) != 1 {
			continue
		}
		mac, err := config.NormMAC(macs[0])
		if err != nil {
			continue
		}
		cl := config.Client{MAC: mac, Name: s.get("name")}
		if ip := s.get("ip"); ip == "ignore" {
			cl.Deny = true
		} else {
			cl.IP = ip
		}
		if d, ok := parseLease(s.get("leasetime")); ok {
			cl.LeaseTime = config.Duration(d)
		}
		for _, t := range s.Opts["tag"] {
			if strings.HasPrefix(t, tagPrefix) {
				if ts := st.tags[t]; ts != nil {
					cl.Options, _ = parseOptions(ts.Opts["dhcp_option"])
				}
			} else {
				st.hostTag[mac] = append(st.hostTag[mac], t)
			}
		}
		if _, dup := st.hosts[mac]; dup {
			continue
		}
		st.hosts[mac] = s
		cfg.Clients = append(cfg.Clients, cl)
	}
	st.cfg = cfg
	return st, nil
}

const tagPrefix = "tui_"

func atoiDef(s string, def int) int {
	if n, err := strconv.Atoi(strings.TrimSpace(s)); err == nil {
		return n
	}
	return def
}

// parseLease interpreta 12h, 30m, 1d, 2w, segundos o infinite.
func parseLease(s string) (time.Duration, bool) {
	s = strings.TrimSpace(s)
	switch {
	case s == "":
		return 0, false
	case s == "infinite":
		return 3650 * 24 * time.Hour, true
	}
	mult := time.Second
	switch s[len(s)-1] {
	case 'm':
		mult = time.Minute
	case 'h':
		mult = time.Hour
	case 'd':
		mult = 24 * time.Hour
	case 'w':
		mult = 7 * 24 * time.Hour
	case 's':
	default:
		goto num
	}
	s = s[:len(s)-1]
num:
	n, err := strconv.Atoi(s)
	if err != nil || n <= 0 {
		return 0, false
	}
	return time.Duration(n) * mult, true
}

func fmtLease(d time.Duration) string {
	s := int(d.Seconds())
	switch {
	case s%3600 == 0:
		return fmt.Sprintf("%dh", s/3600)
	case s%60 == 0:
		return fmt.Sprintf("%dm", s/60)
	}
	return strconv.Itoa(s)
}

// netInfo obtiene IP y máscara de la interfaz lógica (ubus, o UCI network).
func (b *Backend) netInfo(iface string) (net.IP, net.IPMask, error) {
	if out, err := b.run.Exec("", "ubus", "call", "network.interface."+iface, "status"); err == nil {
		var st struct {
			V4 []struct {
				Address string `json:"address"`
				Mask    int    `json:"mask"`
			} `json:"ipv4-address"`
		}
		if json.Unmarshal([]byte(out), &st) == nil && len(st.V4) > 0 {
			if ip := config.ParseIPv4(st.V4[0].Address); ip != nil && st.V4[0].Mask > 0 && st.V4[0].Mask <= 32 {
				return ip, net.CIDRMask(st.V4[0].Mask, 32), nil
			}
		}
	}
	out, err := b.run.Exec("", "uci", "-q", "get", "network."+iface+".ipaddr")
	addr := strings.TrimSpace(out)
	if f := strings.Fields(addr); len(f) > 0 {
		addr = f[0]
	}
	if err != nil || addr == "" {
		return nil, nil, fmt.Errorf("no se pudo obtener la IP de la interfaz %q (¿está definida en /etc/config/network?)", iface)
	}
	if ip, n, err := net.ParseCIDR(addr); err == nil && ip.To4() != nil {
		return ip.To4(), n.Mask, nil
	}
	m, _ := b.run.Exec("", "uci", "-q", "get", "network."+iface+".netmask")
	ip, mk := config.ParseIPv4(addr), config.ParseIPv4(strings.TrimSpace(m))
	if ip == nil || mk == nil {
		return nil, nil, fmt.Errorf("interfaz %q: dirección o máscara no válidas", iface)
	}
	return ip, net.IPMask(mk), nil
}

// Load devuelve la configuración vigente en el sistema.
func (b *Backend) Load() (*config.Config, error) {
	st, err := b.read()
	if err != nil {
		return nil, err
	}
	return st.cfg, nil
}

// Save aplica solo las diferencias respecto a lo que hay en UCI, confirma y recarga.
func (b *Backend) Save(cfg *config.Config) error {
	st, err := b.read()
	if err != nil {
		return err
	}
	cur := st.cfg
	if cfg.Interface != cur.Interface || cfg.Subnet != cur.Subnet || (cfg.ServerIP != "" && cfg.ServerIP != cur.ServerIP) {
		return errors.New("la interfaz, la subred y la IP del router se definen en /etc/config/network; aquí solo se edita el DHCP")
	}
	var sb strings.Builder
	set := func(sec, k, v string) { fmt.Fprintf(&sb, "set dhcp.%s.%s=%s\n", sec, k, q(v)) }
	del := func(sec, k string) { fmt.Fprintf(&sb, "delete dhcp.%s.%s\n", sec, k) }
	pn := st.pool.Name

	if cfg.RangeStart != cur.RangeStart || cfg.RangeEnd != cur.RangeEnd {
		s, e := config.IPToUint(config.ParseIPv4(cfg.RangeStart)), config.IPToUint(config.ParseIPv4(cfg.RangeEnd))
		set(pn, "start", strconv.Itoa(int(s-st.base)))
		set(pn, "limit", strconv.Itoa(int(e-s)+1))
	}
	if cfg.LeaseTime != cur.LeaseTime {
		set(pn, "leasetime", fmtLease(cfg.LeaseTime.D()))
	}
	if !reflect.DeepEqual(cfg.Options, cur.Options) {
		entries, err := encodeOptions(cfg.Options)
		if err != nil {
			return err
		}
		del(pn, "dhcp_option")
		for _, e := range append(append([]string(nil), st.opaque...), entries...) {
			fmt.Fprintf(&sb, "add_list dhcp.%s.dhcp_option=%s\n", pn, q(e))
		}
	}

	want := map[string]bool{}
	for _, c := range cfg.Clients {
		want[c.MAC] = true
		old, existed := st.hosts[c.MAC]
		var oc config.Client
		for _, x := range cur.Clients {
			if x.MAC == c.MAC {
				oc = x
			}
		}
		if existed && reflect.DeepEqual(oc, c) {
			continue
		}
		name := tagPrefix + strings.ReplaceAll(c.MAC, ":", "")
		if existed {
			name = old.Name
		} else {
			fmt.Fprintf(&sb, "set dhcp.%s=host\n", name)
			set(name, "mac", c.MAC)
		}
		put := func(k, v string) {
			if v == "" {
				if existed && old.get(k) != "" {
					del(name, k)
				}
			} else if !existed || old.get(k) != v {
				set(name, k, v)
			}
		}
		put("name", c.Name)
		ip := c.IP
		if c.Deny {
			ip = "ignore"
		}
		put("ip", ip)
		lt := ""
		if c.LeaseTime > 0 {
			lt = fmtLease(c.LeaseTime.D())
		}
		if !existed || c.LeaseTime != oc.LeaseTime {
			put("leasetime", lt)
		}
		// opciones propias: sección "tag" gestionada por nosotros
		tag := tagPrefix + strings.ReplaceAll(c.MAC, ":", "")
		if !reflect.DeepEqual(c.Options, oc.Options) {
			entries, err := encodeOptions(c.Options)
			if err != nil {
				return err
			}
			if len(entries) > 0 {
				fmt.Fprintf(&sb, "set dhcp.%s=tag\ndelete dhcp.%s.dhcp_option\n", tag, tag)
				for _, e := range entries {
					fmt.Fprintf(&sb, "add_list dhcp.%s.dhcp_option=%s\n", tag, q(e))
				}
				if !hasStr(old, "tag", tag) {
					fmt.Fprintf(&sb, "add_list dhcp.%s.tag=%s\n", name, q(tag))
				}
			} else if st.tags[tag] != nil {
				fmt.Fprintf(&sb, "del_list dhcp.%s.tag=%s\ndelete dhcp.%s\n", name, q(tag), tag)
			}
		}
	}
	for mac, s := range st.hosts {
		if want[mac] {
			continue
		}
		fmt.Fprintf(&sb, "delete dhcp.%s\n", s.Name)
		if t := tagPrefix + strings.ReplaceAll(mac, ":", ""); st.tags[t] != nil {
			fmt.Fprintf(&sb, "delete dhcp.%s\n", t)
		}
	}
	if sb.Len() == 0 {
		return nil
	}
	sb.WriteString("commit dhcp\n")
	if _, err := b.run.Exec(sb.String(), "uci", "batch"); err != nil {
		b.run.Exec("", "uci", "revert", "dhcp")
		return fmt.Errorf("uci: %w", err)
	}
	if _, err := b.run.Exec("", b.initScript(), "reload"); err != nil {
		return fmt.Errorf("guardado, pero falló la recarga del servicio: %w", err)
	}
	return nil
}

func hasStr(s *section, k, v string) bool {
	if s == nil {
		return false
	}
	for _, x := range s.Opts[k] {
		if x == v {
			return true
		}
	}
	return false
}

// Modified devuelve la fecha del fichero UCI (detecta cambios hechos desde LuCI/SSH).
func (b *Backend) Modified() time.Time {
	if st, err := os.Stat(b.ConfFile); err == nil {
		return st.ModTime()
	}
	return time.Time{}
}

func (b *Backend) leasePath() string {
	if b.LeaseFile != "" {
		return b.LeaseFile
	}
	if out, err := b.run.Exec("", "uci", "-q", "get", "dhcp.@dnsmasq[0].leasefile"); err == nil && strings.TrimSpace(out) != "" {
		return strings.TrimSpace(out)
	}
	for _, p := range []string{"/tmp/dhcp.leases", "/var/lib/odhcpd/dhcp.leases"} {
		if _, err := os.Stat(p); err == nil {
			return p
		}
	}
	return "/tmp/dhcp.leases"
}

// Leases lee el fichero de concesiones de dnsmasq/odhcpd.
func (b *Backend) Leases() ([]dhcp.Lease, error) {
	data, err := os.ReadFile(b.leasePath())
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return parseLeases(string(data), time.Now()), nil
}

// parseLeases: "expiración mac ip nombre clientid" (expiración 0 = infinita).
func parseLeases(data string, now time.Time) []dhcp.Lease {
	var out []dhcp.Lease
	for _, line := range strings.Split(data, "\n") {
		f := strings.Fields(line)
		if len(f) < 4 {
			continue
		}
		mac, err := config.NormMAC(f[1])
		if err != nil || config.ParseIPv4(f[2]) == nil {
			continue
		}
		exp, _ := strconv.ParseInt(f[0], 10, 64)
		l := dhcp.Lease{MAC: mac, IP: f[2], Start: now}
		if exp == 0 {
			l.Expiry = now.Add(3650 * 24 * time.Hour)
		} else {
			l.Expiry = time.Unix(exp, 0)
		}
		if f[3] != "*" {
			l.Hostname = f[3]
		}
		out = append(out, l)
	}
	return out
}

// ForgetLease borra una concesión: el servicio se para para que no reescriba el fichero.
func (b *Backend) ForgetLease(mac string) error {
	path, init := b.leasePath(), b.initScript()
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	var keep []string
	for _, line := range strings.Split(strings.TrimRight(string(data), "\n"), "\n") {
		if f := strings.Fields(line); len(f) >= 2 && strings.EqualFold(f[1], mac) {
			continue
		}
		keep = append(keep, line)
	}
	_, _ = b.run.Exec("", init, "stop")
	werr := config.WriteFileAtomic(path, []byte(strings.Join(keep, "\n")+"\n"))
	if _, err := b.run.Exec("", init, "start"); err != nil && werr == nil {
		werr = err
	}
	return werr
}

// State informa del servicio DHCP del sistema.
func (b *Backend) State() (available, active, enabled bool) {
	init := b.initScript()
	if _, err := os.Stat(init); err != nil {
		return false, false, false
	}
	_, aerr := b.run.Exec("", init, "running")
	_, eerr := b.run.Exec("", init, "enabled")
	return true, aerr == nil, eerr == nil
}

// Ctl ejecuta start, stop, restart, enable o disable sobre el servicio.
func (b *Backend) Ctl(action string) error {
	if out, err := b.run.Exec("", b.initScript(), action); err != nil {
		return fmt.Errorf("%s %s: %v %s", b.initScript(), action, err, out)
	}
	return nil
}
