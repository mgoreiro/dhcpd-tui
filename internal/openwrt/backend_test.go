package openwrt

import (
	"strings"
	"testing"
	"time"
)

const export = `package dhcp

config dnsmasq 'cfg01411c'
	option domainneeded '1'

config dhcp 'lan'
	option interface 'lan'
	option start '100'
	option limit '50'
	option leasetime '12h'
	list dhcp_option '6,1.1.1.1,8.8.8.8'
	list dhcp_option 'tag:foo,3,10.0.0.1'
	list dhcp_option '224,"hola"'

config host 'cfgaaaaaa'
	option name 'nas'
	option mac 'AA:BB:CC:00:00:01'
	option ip '192.168.1.50'
	list tag 'tui_aabbcc000001'

config tag 'tui_aabbcc000001'
	list dhcp_option '15,casa.lan'

config host 'cfgbbbbbb'
	option mac 'aa:bb:cc:00:00:02'
	option ip 'ignore'
`

type fake struct {
	stdin string
	calls []string
}

func (f *fake) Exec(stdin, name string, args ...string) (string, error) {
	f.calls = append(f.calls, name+" "+strings.Join(args, " "))
	switch {
	case name == "uci" && args[0] == "-n":
		return export, nil
	case name == "ubus":
		return `{"ipv4-address":[{"address":"192.168.1.1","mask":24}]}`, nil
	case name == "uci" && args[0] == "batch":
		f.stdin = stdin
	}
	return "", nil
}

func TestLoadSave(t *testing.T) {
	f := &fake{}
	b := New("lan", "", "")
	b.run = f
	cfg, err := b.Load()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Subnet != "192.168.1.0/24" || cfg.RangeStart != "192.168.1.100" || cfg.RangeEnd != "192.168.1.149" {
		t.Fatalf("red: %+v", cfg)
	}
	if len(cfg.Options.DNS) != 2 || len(cfg.Options.Custom) != 1 || cfg.Options.Custom[0].Type != "string" {
		t.Fatalf("opciones: %+v", cfg.Options)
	}
	if len(cfg.Clients) != 2 || cfg.Clients[0].Options.DomainName != "casa.lan" || !cfg.Clients[1].Deny {
		t.Fatalf("clientes: %+v", cfg.Clients)
	}
	if err := cfg.Validate(); err != nil {
		t.Fatal(err)
	}

	// sin cambios: no se escribe nada
	if err := b.Save(cfg.Clone()); err != nil || f.stdin != "" {
		t.Fatalf("sin cambios: %v %q", err, f.stdin)
	}

	n := cfg.Clone()
	n.LeaseTime = cfg.LeaseTime * 2
	n.Options.DNS = []string{"9.9.9.9"}
	n.Clients[0].IP = "192.168.1.60"
	n.Clients = n.Clients[:1]
	n.Clients = append(n.Clients, cfg.Clients[0])
	n.Clients[1].MAC = "aa:bb:cc:00:00:09"
	n.Clients[1].IP = "192.168.1.61"
	n.Clients[1].Options.DomainName = ""
	n.Clients[1].Options.DNS = []string{"4.4.4.4"}
	if err := n.Validate(); err != nil {
		t.Fatal(err)
	}
	if err := b.Save(n); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"set dhcp.lan.leasetime='24h'",
		"add_list dhcp.lan.dhcp_option='tag:foo,3,10.0.0.1'", // opaca conservada
		"add_list dhcp.lan.dhcp_option='6,9.9.9.9'",
		"set dhcp.cfgaaaaaa.ip='192.168.1.60'",
		"set dhcp.tui_aabbcc000009=host",
		"add_list dhcp.tui_aabbcc000009.tag='tui_aabbcc000009'",
		"add_list dhcp.tui_aabbcc000009.dhcp_option='6,4.4.4.4'",
		"delete dhcp.cfgbbbbbb", "commit dhcp",
	} {
		if !strings.Contains(f.stdin, want) {
			t.Errorf("falta %q en:\n%s", want, f.stdin)
		}
	}
	if !strings.HasSuffix(f.calls[len(f.calls)-1], "reload") {
		t.Errorf("no recarga: %v", f.calls)
	}
}

func TestLeases(t *testing.T) {
	ls := parseLeases("1900000000 aa:bb:cc:dd:ee:ff 192.168.1.101 movil 01:aa\n0 11:22:33:44:55:66 192.168.1.102 * *\nbasura\n", time.Unix(1800000000, 0))
	if len(ls) != 2 || ls[0].Hostname != "movil" || ls[1].Hostname != "" || ls[1].Expiry.Year() < 2030 {
		t.Fatalf("%+v", ls)
	}
}

func TestParseLease(t *testing.T) {
	for in, want := range map[string]time.Duration{"12h": 12 * time.Hour, "30m": 30 * time.Minute, "3600": time.Hour, "2d": 48 * time.Hour} {
		if d, ok := parseLease(in); !ok || d != want {
			t.Errorf("%s -> %v %v", in, d, ok)
		}
	}
}
