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

package rspamd

import (
	"net/http"
	"testing"

	"github.com/foxcpp/maddy/framework/module"
)

// RDNSName is nil when reverse DNS lookup is disabled (rdns_lookup no)
// or not applicable for the message source. addConnHeaders must not
// panic in that case, it should simply omit the Hostname header.
func TestAddConnHeadersNilRDNSName(t *testing.T) {
	req, err := http.NewRequest("POST", "http://127.0.0.1:11333/checkv2", nil)
	if err != nil {
		t.Fatal(err)
	}

	meta := &module.MsgMetadata{
		ID: "test-id",
		Conn: &module.ConnState{
			Hostname: "mail.example.org",
			// RDNSName intentionally left nil.
		},
	}

	addConnHeaders(t.Context(), req, meta, "sender@example.org", []string{"rcpt@example.org"})

	if got := req.Header.Get("Hostname"); got != "" {
		t.Errorf("Hostname header = %q, want empty", got)
	}
	if got := req.Header.Get("Helo"); got != "mail.example.org" {
		t.Errorf("Helo header = %q, want mail.example.org", got)
	}
}
