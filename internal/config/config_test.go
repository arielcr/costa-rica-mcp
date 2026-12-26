package config

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// from looks names up in values.
func from(values map[string]string) Lookup {
	return func(name string) (string, bool) {
		v, ok := values[name]
		return v, ok
	}
}

func TestDefaults(t *testing.T) {
	c, err := Remote(from(nil), from(nil))

	require.NoError(t, err)
	assert.Equal(t, Config{Addr: "127.0.0.1:8080", HaciendaPerSecond: 2}, c)
}

func TestEachSettingHasAFlagAndAVariable(t *testing.T) {
	tests := []struct {
		flag, variable string
		fromFlag       string
		fromVariable   string
		wantFlag       Config
		wantVariable   Config
	}{
		{
			"addr", "COSTA_RICA_MCP_ADDR", "0.0.0.0:9000", ":9001",
			Config{Addr: "0.0.0.0:9000", HaciendaPerSecond: 2},
			Config{Addr: ":9001", HaciendaPerSecond: 2},
		},
		{
			"public-host", "COSTA_RICA_MCP_PUBLIC_HOST", "mcp.example.com", "other.example.com",
			Config{Addr: DefaultAddr, PublicHost: "mcp.example.com", HaciendaPerSecond: 2},
			Config{Addr: DefaultAddr, PublicHost: "other.example.com", HaciendaPerSecond: 2},
		},
		{
			"trusted-proxies", "COSTA_RICA_MCP_TRUSTED_PROXIES", "1", "2",
			Config{Addr: DefaultAddr, TrustedProxies: 1, HaciendaPerSecond: 2},
			Config{Addr: DefaultAddr, TrustedProxies: 2, HaciendaPerSecond: 2},
		},
		{
			"hacienda-rps", "COSTA_RICA_MCP_HACIENDA_RPS", "2", "1",
			Config{Addr: DefaultAddr, HaciendaPerSecond: 2},
			Config{Addr: DefaultAddr, HaciendaPerSecond: 1},
		},
		{
			"bccr", "COSTA_RICA_MCP_BCCR", "false", "true",
			Config{Addr: DefaultAddr, HaciendaPerSecond: 2, BCCRToken: "token"},
			Config{Addr: DefaultAddr, HaciendaPerSecond: 2, BCCRToken: "token", BCCROnRemote: true},
		},
	}
	for _, tt := range tests {
		t.Run(tt.flag, func(t *testing.T) {
			env := map[string]string{tt.variable: tt.fromVariable}
			if tt.flag == "bccr" {
				env["BCCR_TOKEN"] = " token\n"
			}

			c, err := Remote(from(nil), from(env))
			require.NoError(t, err)
			assert.Equal(t, tt.wantVariable, c, "the variable")

			c, err = Remote(from(map[string]string{tt.flag: tt.fromFlag}), from(env))
			require.NoError(t, err)
			assert.Equal(t, tt.wantFlag, c, "the flag wins")
		})
	}
}

// A container often defines a variable with nothing in it.
func TestAnEmptyVariableIsUnset(t *testing.T) {
	c, err := Remote(from(nil), from(map[string]string{
		"COSTA_RICA_MCP_ADDR": "", "COSTA_RICA_MCP_HACIENDA_RPS": "", "COSTA_RICA_MCP_BCCR": "",
		"COSTA_RICA_MCP_UNKNOWN": "x",
	}))

	require.NoError(t, err)
	assert.Equal(t, Config{Addr: DefaultAddr, HaciendaPerSecond: 2}, c)
}

func TestBadValues(t *testing.T) {
	tests := []struct {
		flag, value string
		want        string // after the name of the flag or the variable
	}{
		{"addr", "localhost", "host:port"},
		{"addr", "127.0.0.1:99999", "host:port"},
		{"addr", "127.0.0.1:http", "host:port"},
		{"public-host", "https://mcp.example.com", "without"},
		{"public-host", "mcp.example.com:443", "without"},
		{"public-host", "mcp.example.com/mcp", "without"},
		{"public-host", "a b", "without"},
		{"public-host", "*", "without"},
		{"public-host", "*.example.com", "without"},
		{"public-host", "a.example.com,b.example.com", "without"},
		{"public-host", "a?b", "without"},
		{"public-host", "my_host", "without"},
		{"public-host", "mcp..example.com", "without"},
		{"public-host", ".example.com", "without"},
		{"public-host", "-mcp.example.com", "without"},
		{"public-host", "mcp-.example.com", "without"},
		{"public-host", ".", "without"},
		{"public-host", "[2001:db8::1]", "without"},
		{"public-host", "fe80::1%en0", "without"},
		{"public-host", "café.example", "without"},
		{"public-host", strings.Repeat("a", 64) + ".example.com", "without"},
		{"public-host", strings.Repeat("abcdefg.", 32) + "com", "without"},
		{"trusted-proxies", "-1", "0 or more"},
		{"trusted-proxies", "one", "0 or more"},
		{"hacienda-rps", "0", "1 or 2"},
		{"hacienda-rps", "3", "1 or 2"},
		{"hacienda-rps", "1.5", "1 or 2"},
		{"bccr", "maybe", "true or false"},
		{"bccr", "true", "BCCR_TOKEN"},
	}
	variables := map[string]string{
		"addr": "COSTA_RICA_MCP_ADDR", "public-host": "COSTA_RICA_MCP_PUBLIC_HOST",
		"trusted-proxies": "COSTA_RICA_MCP_TRUSTED_PROXIES", "hacienda-rps": "COSTA_RICA_MCP_HACIENDA_RPS",
		"bccr": "COSTA_RICA_MCP_BCCR",
	}
	for _, tt := range tests {
		t.Run(tt.flag+" "+tt.value, func(t *testing.T) {
			_, err := Remote(from(map[string]string{tt.flag: tt.value}), from(nil))
			require.ErrorContains(t, err, "--"+tt.flag+" ")
			assert.ErrorContains(t, err, tt.want)

			_, err = Remote(from(nil), from(map[string]string{variables[tt.flag]: tt.value}))
			require.ErrorContains(t, err, variables[tt.flag]+" ")
			assert.ErrorContains(t, err, tt.want)
		})
	}
}

func TestAPublicHost(t *testing.T) {
	for given, want := range map[string]string{
		"mcp.example.com":  "mcp.example.com",
		"MCP.Example.com":  "MCP.Example.com",
		"mcp.example.com.": "mcp.example.com",
		"my-host":          "my-host",
		"xn--caf-dma":      "xn--caf-dma",
		"192.0.2.1":        "192.0.2.1",
	} {
		c, err := Remote(from(map[string]string{"public-host": given}), from(nil))

		require.NoError(t, err, given)
		assert.Equal(t, want, c.PublicHost, given)
	}
}

// An IPv6 address is a host too.
func TestAnAddressAsPublicHost(t *testing.T) {
	c, err := Remote(from(map[string]string{"public-host": "2001:db8::1"}), from(nil))

	require.NoError(t, err)
	assert.Equal(t, "2001:db8::1", c.PublicHost)
}
