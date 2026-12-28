/*
Maddy Mail Server - Composable all-in-one email server.
Copyright © 2019-2020 Max Mazurov <fox.cpp@disroot.org>, Maddy Mail Server contributors

This program is free software: you can redistribute it and/or modify
it under the terms of the GNU General Public License as published by
the Free Software Foundation, either version 3 of the License, or
(at your option) any later version.

This program is distributed in the hope that it will be useful,
but WITHOUT ANY WARRANTY; without even the implied warranty of
MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE.  See the
GNU General Public License for more details.

You should have received a copy of the GNU General Public License
along with this program.  If not, see <https://www.gnu.org/licenses/>.
*/

package tls

import (
	"crypto/tls"
	"reflect"
	"strings"
	"testing"

	"github.com/foxcpp/maddy/framework/config"
	"github.com/foxcpp/maddy/framework/module"
)

type testTLSLoader struct{}

func (testTLSLoader) ConfigureTLS(*tls.Config) error { return nil }

var _ module.TLSLoader = testTLSLoader{}

func parseCurves(t *testing.T, args ...string) []tls.CurveID {
	t.Helper()

	v, err := TLSCurvesDirective(nil, config.Node{Name: "curves", Args: args})
	if err != nil {
		t.Fatalf("TLSCurvesDirective(%v) failed: %v", args, err)
	}
	curves, ok := v.([]tls.CurveID)
	if !ok {
		t.Fatalf("TLSCurvesDirective(%v) returned %T, want []tls.CurveID", args, v)
	}
	return curves
}

func TestTLSCurvesDirectiveNames(t *testing.T) {
	cases := []struct {
		name string
		want tls.CurveID
	}{
		{"p256", tls.CurveP256},
		{"p384", tls.CurveP384},
		{"p521", tls.CurveP521},
		{"X25519", tls.X25519},
		{"X25519MLKEM768", tls.X25519MLKEM768},
	}
	for _, tc := range cases {
		got := parseCurves(t, tc.name)
		if !reflect.DeepEqual(got, []tls.CurveID{tc.want}) {
			t.Errorf("curves %s: got %v, want [%v]", tc.name, got, tc.want)
		}
	}
}

func TestTLSCurvesDirectiveMLKEMHybrid(t *testing.T) {
	// A user who pins curves explicitly replaces whatever CurvePreferences
	// crypto/tls would have used by default. Where those defaults include
	// the X25519MLKEM768 hybrid group — as the standard library defaults
	// do on Go 1.24 and later, subject to GODEBUG settings — a pinned list
	// without the hybrid silently drops it. The directive must offer a way
	// to keep the hybrid in the pinned list, in the specified order.
	got := parseCurves(t, "X25519MLKEM768", "X25519")
	want := []tls.CurveID{tls.X25519MLKEM768, tls.X25519}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

func TestTLSCurvesDirectiveDuplicates(t *testing.T) {
	// Duplicate names are kept as specified: the directive does not
	// deduplicate, so the resulting list mirrors the configuration.
	got := parseCurves(t, "X25519", "X25519")
	want := []tls.CurveID{tls.X25519, tls.X25519}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

func TestTLSCurvesDirectiveUnknown(t *testing.T) {
	for _, args := range [][]string{
		{"p999"},
		{"X25519", "bogus"},
		{"x25519mlkem768"}, // names are matched exactly, as with X25519
		{""},               // an empty name is not a curve either
	} {
		_, err := TLSCurvesDirective(nil, config.Node{Name: "curves", Args: args})
		if err == nil {
			t.Errorf("curves %v: expected error, got none", args)
			continue
		}
		if !strings.Contains(err.Error(), "unknown curve") {
			t.Errorf("curves %v: error %q does not mention %q", args, err, "unknown curve")
		}
	}
}

func TestTLSCurvesDirectiveNoArgs(t *testing.T) {
	if _, err := TLSCurvesDirective(nil, config.Node{Name: "curves"}); err == nil {
		t.Error("expected error for curves directive without arguments, got none")
	}
}

func TestReadTLSBlockDefaultProtocols(t *testing.T) {
	cfg, err := readTLSBlock(nil, config.Node{})
	if err != nil {
		t.Fatalf("readTLSBlock() failed: %v", err)
	}
	cfg.loader = testTLSLoader{}
	got, err := cfg.Get()
	if err != nil {
		t.Fatalf("TLSConfig.Get() failed: %v", err)
	}
	if got.MinVersion != tls.VersionTLS12 {
		t.Errorf("default MinVersion = %#x, want TLS 1.2 (%#x)", got.MinVersion, tls.VersionTLS12)
	}
	if got.MaxVersion != tls.VersionTLS13 {
		t.Errorf("default MaxVersion = %#x, want TLS 1.3 (%#x)", got.MaxVersion, tls.VersionTLS13)
	}
}
