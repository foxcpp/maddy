//go:build integration

package tests_test

import (
	"strings"
	"testing"

	"github.com/foxcpp/maddy/tests"
)

func TestIssue940ResetClearsDeferredDeliveryError(tt *testing.T) {
	tt.Parallel()

	t := tests.NewT(tt)
	t.AllowFDSharing()
	t.DNS(nil)
	t.Port("smtp")
	t.Config(`
		hostname mx.maddy.test
		tls off
		smtp {env:TEST_ENDPOINT_smtp} {
			deliver_to dummy
		}`)
	t.Run(1)
	defer t.Close()

	conn := t.Conn("smtp")
	defer conn.Close()
	conn.SMTPNegotation("client.maddy.test", nil, nil)

	// Trigger a deferred sender rejection on the first RCPT TO.
	conn.Writeln("MAIL FROM:<usér@example.org>")
	conn.ExpectPattern("250 *")
	conn.Writeln("RCPT TO:<postmaster@mx.maddy.test>")
	conn.ExpectPattern("550 5.6.7 *")

	conn.Writeln("RSET")
	conn.ExpectPattern("250 *")

	// RFC 5321 section 4.1.1.5: RSET aborts the transaction and clears state.
	conn.Writeln("MAIL FROM:<legit@sender.test>")
	conn.ExpectPattern("250 *")
	conn.Writeln("RCPT TO:<postmaster@mx.maddy.test>")
	reply, err := conn.Readln()
	if err != nil {
		tt.Fatal("I/O error reading RCPT response:", err)
	}
	if !strings.HasPrefix(reply, "250 ") {
		tt.Fatalf("stale deferred delivery error survived RSET: got %q, want 250", reply)
	}

	conn.Writeln("QUIT")
	conn.ExpectPattern("221 *")
}
