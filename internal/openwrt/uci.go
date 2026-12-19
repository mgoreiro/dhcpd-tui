// SPDX-License-Identifier: GPL-3.0-or-later

// Package openwrt adapta la TUI para administrar el DHCP de un router OpenWrt
// (dnsmasq u odhcpd) a través de UCI, sin ejecutar ningún servidor propio.
package openwrt

import (
	"bytes"
	"fmt"
	"os/exec"
	"strings"
)

// Runner ejecuta órdenes externas (uci, ubus, /etc/init.d/...). Se sustituye en los tests.
type Runner interface {
	Exec(stdin, name string, args ...string) (string, error)
}

type execRunner struct{}

func (execRunner) Exec(stdin, name string, args ...string) (string, error) {
	cmd := exec.Command(name, args...)
	if stdin != "" {
		cmd.Stdin = strings.NewReader(stdin)
	}
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	err := cmd.Run()
	if err != nil && errb.Len() > 0 {
		err = fmt.Errorf("%v: %s", err, strings.TrimSpace(errb.String()))
	}
	return out.String(), err
}

// section es una sección UCI.
type section struct {
	Name, Type string
	Opts       map[string][]string
}

func (s *section) get(k string) string {
	if v := s.Opts[k]; len(v) > 0 {
		return v[0]
	}
	return ""
}

// parseExport interpreta la salida de `uci -n export <config>`.
func parseExport(out string) []*section {
	var secs []*section
	var cur *section
	for _, line := range strings.Split(out, "\n") {
		f := tokenize(strings.TrimSpace(line))
		if len(f) < 2 {
			continue
		}
		switch f[0] {
		case "config":
			cur = &section{Type: f[1], Opts: map[string][]string{}}
			if len(f) > 2 {
				cur.Name = f[2]
			}
			secs = append(secs, cur)
		case "option":
			if cur != nil && len(f) >= 3 {
				cur.Opts[f[1]] = []string{f[2]}
			}
		case "list":
			if cur != nil && len(f) >= 3 {
				cur.Opts[f[1]] = append(cur.Opts[f[1]], f[2])
			}
		}
	}
	return secs
}

// tokenize separa palabras respetando comillas simples/dobles y la forma '\”.
func tokenize(s string) []string {
	var out []string
	var b strings.Builder
	in, quote := false, byte(0)
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case quote != 0:
			if c == quote {
				quote = 0
			} else {
				b.WriteByte(c)
			}
		case c == '\'' || c == '"':
			quote, in = c, true
		case c == '\\' && i+1 < len(s):
			i++
			b.WriteByte(s[i])
			in = true
		case c == ' ' || c == '\t':
			if in {
				out = append(out, b.String())
				b.Reset()
				in = false
			}
		case c == '#' && !in:
			return out
		default:
			b.WriteByte(c)
			in = true
		}
	}
	if in {
		out = append(out, b.String())
	}
	return out
}

// q entrecomilla un valor para `uci batch`.
func q(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }
