// Package config holds the settings of a process and their checks.
package config

import (
	"errors"
	"fmt"
	"net"
	"net/netip"
	"regexp"
	"strconv"
	"strings"
)

const (
	// DefaultAddr is where the remote server listens unless told otherwise: on
	// this computer only.
	DefaultAddr = "127.0.0.1:8080"
	// MaxHaciendaPerSecond is the limit towards Hacienda. Hacienda blocks an IP
	// that asks too much, so a setting can lower it and never raise it.
	MaxHaciendaPerSecond = 2

	envPrefix = "COSTA_RICA_MCP_"
)

// Config is what the remote server is started with.
type Config struct {
	Addr              string
	PublicHost        string // the only name, besides the loopback ones, or empty
	TrustedProxies    int
	HaciendaPerSecond int
	BCCROnRemote      bool
	BCCRToken         string // of BCCR_TOKEN, whether or not the BCCR is on
}

// Lookup returns the value of a name, and whether it was given.
type Lookup func(name string) (string, bool)

// Remote reads the settings of the remote server. flag knows the flags that the
// caller gave, and env the environment. A flag wins over its variable, and a
// variable over the default. The token comes from the environment only: a flag
// would show up in the list of processes.
func Remote(flag, env Lookup) (Config, error) {
	c := Config{Addr: DefaultAddr, HaciendaPerSecond: MaxHaciendaPerSecond}
	if token, ok := env("BCCR_TOKEN"); ok {
		c.BCCRToken = strings.TrimSpace(token)
	}

	settings := []struct {
		name string // of the flag
		set  func(value string) error
	}{
		{"addr", func(v string) error {
			_, port, err := net.SplitHostPort(v)
			if err == nil {
				_, err = strconv.ParseUint(port, 10, 16)
			}
			if err != nil {
				return errors.New("must be host:port, with the port as a number")
			}
			c.Addr = v
			return nil
		}},
		{"public-host", func(v string) error {
			// A name may be written with the dot of the root. It is dropped here and
			// from the host of each request, as a client may send it or not.
			host := strings.TrimSuffix(v, ".")
			if v != "" && !isHost(host) {
				return errors.New("must be a host name or an IP address, without scheme, port or path")
			}
			c.PublicHost = host
			return nil
		}},
		{"trusted-proxies", func(v string) error {
			n, err := strconv.Atoi(v)
			if err != nil || n < 0 {
				return errors.New("must be a number, 0 or more")
			}
			c.TrustedProxies = n
			return nil
		}},
		{"hacienda-rps", func(v string) error {
			n, err := strconv.Atoi(v)
			if err != nil || n < 1 || n > MaxHaciendaPerSecond {
				return errors.New("must be 1 or 2")
			}
			c.HaciendaPerSecond = n
			return nil
		}},
		{"bccr", func(v string) error {
			on, err := strconv.ParseBool(v)
			if err != nil {
				return errors.New("must be true or false")
			}
			if on && c.BCCRToken == "" {
				return errors.New("needs a token of the BCCR in BCCR_TOKEN")
			}
			c.BCCROnRemote = on
			return nil
		}},
	}
	for _, s := range settings {
		from := "--" + s.name
		value, ok := flag(s.name)
		if !ok {
			from = envPrefix + strings.ToUpper(strings.ReplaceAll(s.name, "-", "_"))
			// A container often defines a variable with nothing in it.
			value, ok = env(from)
			ok = ok && value != ""
		}
		if !ok {
			continue
		}
		if err := s.set(value); err != nil {
			return Config{}, fmt.Errorf("%s %w", from, err)
		}
	}
	return c, nil
}

// A label of a DNS name: letters, digits and hyphens, with none of the last at
// its ends.
var label = regexp.MustCompile(`^[a-zA-Z0-9]([a-zA-Z0-9-]{0,61}[a-zA-Z0-9])?$`)

// isHost reports whether a request can name host. A value that no request can
// match would refuse them all, and a refusal isn't logged.
func isHost(host string) bool {
	if ip, err := netip.ParseAddr(host); err == nil {
		return ip.Zone() == "" // a zone means something on this computer only
	}
	if len(host) > 253 {
		return false
	}
	for part := range strings.SplitSeq(host, ".") {
		if !label.MatchString(part) {
			return false
		}
	}
	return true
}
