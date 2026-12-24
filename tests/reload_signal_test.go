//go:build integration
// +build integration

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

package tests_test

import (
	"testing"

	"github.com/foxcpp/maddy/tests"
)

// handleSignals used to unregister the signal handler on every return while
// moduleMain re-entered it after each reload, so the first SIGUSR2 left the
// running server without any handler: the next SIGUSR2 was ignored (reload
// silently stops working) and SIGINT/SIGTERM killed the process without the
// graceful shutdown path.
//
// Reload twice, which is what the second t.Config call does - the harness
// sends SIGUSR2 and waits for the reload to be confirmed, so an ignored
// SIGUSR2 fails here with "Server reload is taking too long". Then let the
// test end: the harness stops the server with SIGINT and fails the test if the
// process did not shut down cleanly, which is what the missing handler broke.
func TestReloadKeepsSignalHandling(tt *testing.T) {
	tt.Parallel()

	t := tests.NewT(tt)
	t.DNS(nil)
	t.Port("smtp")
	t.Config(`
		smtp {env:TEST_ENDPOINT_smtp} {
			hostname mx.maddy.test
			tls off

			deliver_to dummy
		}`)
	t.Run(2)

	t.Config(`
		smtp {env:TEST_ENDPOINT_smtp} {
			hostname mx.maddy.test
			tls off

			deliver_to dummy
		}`)
	t.Config(`
		smtp {env:TEST_ENDPOINT_smtp} {
			hostname mx.maddy.test
			tls off

			deliver_to dummy
		}`)
}
