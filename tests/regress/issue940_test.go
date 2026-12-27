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
			defer_sender_reject yes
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
	conn.Writeln("DATA")
	conn.ExpectPattern("354 *")
	conn.Writeln("From: <legit@sender.test>")
	conn.Writeln("To: <postmaster@mx.maddy.test>")
	conn.Writeln("Subject: issue 940")
	conn.Writeln("")
	conn.Writeln("RSET clears deferred delivery state.")
	conn.Writeln(".")
	conn.ExpectPattern("250 *")

	// The issue report also reproduces stale state when starting a new
	// transaction without an intervening RSET.
	conn.Writeln("MAIL FROM:<usér@example.org>")
	conn.ExpectPattern("250 *")
	conn.Writeln("RCPT TO:<postmaster@mx.maddy.test>")
	conn.ExpectPattern("550 5.6.7 *")
	conn.Writeln("MAIL FROM:<legit@sender.test>")
	conn.ExpectPattern("250 *")
	conn.Writeln("RCPT TO:<postmaster@mx.maddy.test>")
	reply, err = conn.Readln()
	if err != nil {
		tt.Fatal("I/O error reading RCPT response after new MAIL:", err)
	}
	if !strings.HasPrefix(reply, "250 ") {
		tt.Fatalf("stale deferred delivery error survived new MAIL: got %q, want 250", reply)
	}

	conn.Writeln("QUIT")
	conn.ExpectPattern("221 *")
}
