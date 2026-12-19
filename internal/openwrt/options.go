// SPDX-License-Identifier: GPL-3.0-or-later

package openwrt

import (
	"fmt"
	"strconv"
	"strings"

	"dhcpd-tui/internal/config"
)

var optNames = map[string]int{
	"time-offset": 2, "router": 3, "dns-server": 6, "domain-name": 15, "mtu": 26,
	"broadcast": 28, "ntp-server": 42, "netbios-ns": 44, "tftp-server": 66,
	"bootfile-name": 67, "domain-search": 119, "classless-static-route": 121,
}

// parseOptions convierte entradas `dhcp_option` de dnsmasq en config.Options.
// Lo que no se puede representar sin pérdida (tag:, vendor:, valores raros...)
// se devuelve en opaque y se conserva intacto al guardar.
func parseOptions(entries []string) (o config.Options, opaque []string) {
	seen := map[int]bool{}
	for _, e := range entries {
		code, val, ok := splitOption(e)
		if !ok || seen[code] || !setOpt(&o, code, val) {
			opaque = append(opaque, e)
			continue
		}
		seen[code] = true
	}
	return
}

func splitOption(e string) (code int, val string, ok bool) {
	head, val, _ := strings.Cut(strings.TrimSpace(e), ",")
	if n, found := strings.CutPrefix(head, "option:"); found {
		c, known := optNames[n]
		return c, val, known
	}
	c, err := strconv.Atoi(head)
	return c, val, err == nil && c > 0 && c < 255
}

func ipList(v string) ([]string, bool) {
	l := config.SplitList(v)
	for _, s := range l {
		if config.ParseIPv4(s) == nil {
			return nil, false
		}
	}
	return l, len(l) > 0
}

func unquote(s string) string {
	s = strings.TrimSpace(s)
	if len(s) >= 2 && s[0] == '"' && s[len(s)-1] == '"' {
		return s[1 : len(s)-1]
	}
	return s
}

// setOpt aplica la opción; false si el valor no es representable.
func setOpt(o *config.Options, code int, val string) bool {
	switch code {
	case 3:
		l, ok := ipList(val)
		o.Routers = l
		return ok
	case 6:
		l, ok := ipList(val)
		o.DNS = l
		return ok
	case 42:
		l, ok := ipList(val)
		o.NTP = l
		return ok
	case 44:
		l, ok := ipList(val)
		o.WINS = l
		return ok
	case 15:
		o.DomainName = unquote(val)
		return o.DomainName != "" && !strings.Contains(o.DomainName, ",")
	case 119:
		o.DomainSearch = config.SplitList(unquote(val))
		return len(o.DomainSearch) > 0
	case 66:
		o.TFTPServer = unquote(val)
		return o.TFTPServer != ""
	case 67:
		o.BootFile = unquote(val)
		return o.BootFile != ""
	case 26:
		n, err := strconv.Atoi(strings.TrimSpace(val))
		o.MTU = n
		return err == nil && n >= 68 && n <= 65535
	case 28:
		o.Broadcast = strings.TrimSpace(val)
		return config.ParseIPv4(o.Broadcast) != nil
	case 2:
		n, err := strconv.Atoi(strings.TrimSpace(val))
		o.TimeOffset = &n
		return err == nil
	case 121:
		parts := config.SplitList(val)
		if len(parts) == 0 || len(parts)%2 != 0 {
			return false
		}
		for i := 0; i < len(parts); i += 2 {
			o.Routes = append(o.Routes, config.Route{Dest: parts[i], Gateway: parts[i+1]})
		}
		return true
	}
	return parseCustom(o, code, val)
}

// parseCustom reconoce solo formas inequívocas: "texto", IPs o hex con ':'.
func parseCustom(o *config.Options, code int, val string) bool {
	val = strings.TrimSpace(val)
	switch {
	case len(val) >= 2 && val[0] == '"' && val[len(val)-1] == '"':
		o.Custom = append(o.Custom, config.CustomOption{Code: code, Type: "string", Value: val[1 : len(val)-1]})
	case isHex(val):
		o.Custom = append(o.Custom, config.CustomOption{Code: code, Type: "hex", Value: val})
	default:
		l, ok := ipList(val)
		if !ok {
			return false
		}
		t := "ips"
		if len(l) == 1 {
			t = "ip"
		}
		o.Custom = append(o.Custom, config.CustomOption{Code: code, Type: t, Value: strings.Join(l, ",")})
	}
	return true
}

func isHex(s string) bool {
	if !strings.Contains(s, ":") {
		return false
	}
	for _, p := range strings.Split(s, ":") {
		if len(p) != 2 {
			return false
		}
		if _, err := strconv.ParseUint(p, 16, 8); err != nil {
			return false
		}
	}
	return true
}

// encodeOptions genera las entradas `dhcp_option` (sin las opacas).
func encodeOptions(o config.Options) ([]string, error) {
	var out []string
	add := func(code int, v string) { out = append(out, fmt.Sprintf("%d,%s", code, v)) }
	if len(o.Routers) > 0 {
		add(3, strings.Join(o.Routers, ","))
	}
	if len(o.DNS) > 0 {
		add(6, strings.Join(o.DNS, ","))
	}
	if o.TimeOffset != nil {
		add(2, strconv.Itoa(*o.TimeOffset))
	}
	if o.DomainName != "" {
		add(15, o.DomainName)
	}
	if o.MTU > 0 {
		add(26, strconv.Itoa(o.MTU))
	}
	if o.Broadcast != "" {
		add(28, o.Broadcast)
	}
	if len(o.NTP) > 0 {
		add(42, strings.Join(o.NTP, ","))
	}
	if len(o.WINS) > 0 {
		add(44, strings.Join(o.WINS, ","))
	}
	if o.TFTPServer != "" {
		add(66, `"`+o.TFTPServer+`"`)
	}
	if o.BootFile != "" {
		add(67, `"`+o.BootFile+`"`)
	}
	if len(o.DomainSearch) > 0 {
		add(119, strings.Join(o.DomainSearch, ","))
	}
	if len(o.Routes) > 0 {
		var p []string
		for _, r := range o.Routes {
			p = append(p, r.Dest, r.Gateway)
		}
		add(121, strings.Join(p, ","))
	}
	for _, c := range o.Custom {
		switch strings.ToLower(c.Type) {
		case "string", "str":
			add(c.Code, `"`+c.Value+`"`)
		case "ip", "ips":
			add(c.Code, strings.Join(config.SplitList(c.Value), ","))
		default: // u8/u16/u32/hex: se envían como bytes en hexadecimal
			b, err := c.Encode()
			if err != nil {
				return nil, err
			}
			parts := make([]string, len(b))
			for i, x := range b {
				parts[i] = fmt.Sprintf("%02x", x)
			}
			add(c.Code, strings.Join(parts, ":"))
		}
	}
	return out, nil
}
