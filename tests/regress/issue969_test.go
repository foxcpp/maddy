//go:build integration

package tests_test

import (
	"os"
	"strconv"
	"testing"

	"github.com/emersion/go-smtp"
	"github.com/foxcpp/maddy/internal/testutils"
	"github.com/foxcpp/maddy/tests"
	"github.com/stretchr/testify/require"
)

func TestIssue969_EmptyMailFrom(tt *testing.T) {
	tt.Parallel()

	t := tests.NewT(tt)
	t.AllowFDSharing()
	t.DNS(nil)
	t.Port("smtp")

	be, s := testutils.SMTPServer(tt, "127.0.0.1:0")
	defer s.Close() // nolint:errcheck
	t.Env("TEST_TARGET_PORT=" + strconv.Itoa(int(testutils.EffectiveSMTPServerPort(tt, s))))

	t.Config(`
		hostname mx.maddy.test
		tls off
		smtp {env:TEST_ENDPOINT_smtp} {
			deliver_to smtp tcp://127.0.0.1:{env:TEST_TARGET_PORT} {
				starttls no
			}
		}
	`)
	t.Run(1)
	defer t.Close()

	c := t.Conn("smtp")
	defer c.Close() // nolint:errcheck
	c.SMTPNegotation("client.maddy.test", nil, nil)
	c.Writeln("MAIL FROM:<>")
	c.ExpectPattern("250 *")
	c.Writeln("RCPT TO:<to@maddy.test>")
	c.ExpectPattern("250 *")
	c.Writeln("DATA")
	c.ExpectPattern("354 *")
	c.Writeln("From: <postmaster>")
	c.Writeln("To: <to@maddy.test>")
	c.Writeln("Subject: Hello!")
	c.Writeln("")
	c.Writeln("Hello!")
	c.Writeln(".")
	c.ExpectPattern("250 2.0.0 OK: queued")
	c.Writeln("QUIT")
	c.ExpectPattern("221 *")

	if len(be.Messages) != 1 {
		t.Fatal("No message sent?", len(be.Messages))
	}

	if be.Messages[0].From != "" {
		t.Fatal("Null MAIL FROM mangled")
	}
}

func TestIssue969_LMTPStatuses(tt *testing.T) {
	tt.Parallel()

	t := tests.NewT(tt)
	t.AllowFDSharing()
	t.DNS(nil)
	t.Port("lmtp")

	be, s := testutils.SMTPServer(tt, "127.0.0.1:0", func(server *smtp.Server) {
		server.LMTP = true
	})
	defer s.Close() // nolint:errcheck
	be.LMTPDataErr = []error{
		&smtp.SMTPError{
			Code:         501,
			EnhancedCode: [3]int{5, 1, 1},
			Message:      "First error",
		},
		&smtp.SMTPError{
			Code:         502,
			EnhancedCode: [3]int{5, 1, 2},
			Message:      "Second error",
		},
		nil, // success
	}
	t.Env("TEST_TARGET_PORT=" + strconv.Itoa(int(testutils.EffectiveSMTPServerPort(tt, s))))

	t.Config(`
		hostname mx.maddy.test
		tls off
		lmtp {env:TEST_ENDPOINT_lmtp} {
			deliver_to lmtp tcp://127.0.0.1:{env:TEST_TARGET_PORT}
		}
	`)
	t.Run(1)
	defer t.Close()

	c := t.Conn("lmtp")
	defer c.Close() // nolint:errcheck
	c.LMTPNegotiation("client.maddy.test", nil, nil)
	c.Writeln("MAIL FROM:<from@maddy.test>")
	c.ExpectPattern("250 *")
	c.Writeln("RCPT TO:<to1@maddy.test>")
	c.ExpectPattern("250 *")
	c.Writeln("RCPT TO:<to2@maddy.test>")
	c.ExpectPattern("250 *")
	c.Writeln("RCPT TO:<to3@maddy.test>")
	c.ExpectPattern("250 *")
	c.Writeln("DATA")
	c.ExpectPattern("354 *")
	c.Writeln("From: <from@maddy.test>")
	c.Writeln("To: <to@maddy.test>")
	c.Writeln("Subject: Hello!")
	c.Writeln("")
	c.Writeln("Hello!")
	c.Writeln(".")
	c.ExpectPattern("501 5.1.1 <to1@maddy.test> First error (msg ID = *)")
	c.ExpectPattern("502 5.1.2 <to2@maddy.test> Second error (msg ID = *)")
	c.ExpectPattern("250 2.0.0 <to3@maddy.test> OK: queued")
	c.Writeln("QUIT")

	c.ExpectPattern("221 *")

	if len(be.Messages) != 1 {
		t.Fatal("No message sent?", len(be.Messages))
	}
}

func TestIssue969_BufferCleanup(tt *testing.T) {
	tt.Parallel()

	t := tests.NewT(tt)
	t.AllowFDSharing()
	t.DNS(nil)
	t.Port("smtp")

	be, s := testutils.SMTPServer(tt, "127.0.0.1:0")
	defer s.Close() // nolint:errcheck

	bufferDir := t.TempDir()
	t.Env("TEST_TARGET_PORT=" + strconv.Itoa(int(testutils.EffectiveSMTPServerPort(tt, s))))
	t.Env("TEST_BUFFER_DIR=" + bufferDir)

	t.Config(`
		hostname mx.maddy.test
		tls off
		smtp {env:TEST_ENDPOINT_smtp} {
			buffer fs {env:TEST_BUFFER_DIR}
			deliver_to smtp tcp://127.0.0.1:{env:TEST_TARGET_PORT} {
				starttls no
			}
		}
	`)
	t.Run(1)
	defer t.Close()

	c := t.Conn("smtp")
	defer c.Close() // nolint:errcheck
	c.SMTPNegotation("client.maddy.test", nil, nil)
	c.Writeln("MAIL FROM:<from@maddy.test>")
	c.ExpectPattern("250 *")
	c.Writeln("RCPT TO:<to@maddy.test>")
	c.ExpectPattern("250 *")
	c.Writeln("DATA")
	c.ExpectPattern("354 *")
	c.Writeln("From: <from@maddy.test>")
	c.Writeln("To: <to@maddy.test>")
	c.Writeln("Subject: Hello!")
	c.Writeln("")
	c.Writeln("Hello!")
	c.Writeln(".")
	c.ExpectPattern("250 2.0.0 OK: queued")
	c.Writeln("QUIT")
	c.ExpectPattern("221 *")

	if len(be.Messages) != 1 {
		t.Fatal("No message sent?", len(be.Messages))
	}

	bufferDirContents, err := os.ReadDir(bufferDir)
	if err != nil {
		t.Fatal(err)
	}
	require.Empty(t, bufferDirContents, "buffer directory is not empty")
}
