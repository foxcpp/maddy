//go:build integration && !no_imap1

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
	"bufio"
	"bytes"
	"io"
	"net"
	"strconv"
	"testing"
	"time"

	"github.com/emersion/go-imap/v2"
	"github.com/emersion/go-message/textproto"
	"github.com/emersion/go-smtp"
	"github.com/foxcpp/go-mockdns"
	"github.com/foxcpp/maddy/tests"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type forwardingLMTP struct{ smtpAddr string }
type forwardingLMTPSession struct{ smtpAddr string }

func (b forwardingLMTP) NewSession(*smtp.Conn) (smtp.Session, error) {
	return &forwardingLMTPSession{smtpAddr: b.smtpAddr}, nil
}
func (*forwardingLMTPSession) Reset()                               {}
func (*forwardingLMTPSession) Logout() error                        { return nil }
func (*forwardingLMTPSession) Mail(string, *smtp.MailOptions) error { return nil }
func (*forwardingLMTPSession) Rcpt(string, *smtp.RcptOptions) error { return nil }
func (s *forwardingLMTPSession) Data(r io.Reader) error {
	client, err := smtp.Dial(s.smtpAddr)
	if err != nil {
		return err
	}
	defer client.Close()

	if err := client.Mail("forwarder@maddy.test", nil); err != nil {
		return err
	}
	if err := client.Rcpt("testusr@maddy.test", nil); err != nil {
		return err
	}

	w, err := client.Data()
	if err != nil {
		return err
	}
	if _, err := io.Copy(w, r); err != nil {
		return err
	}
	return w.Close()
}

func TestImapsqlSynchronousLMTPForwarding(tt *testing.T) {
	// This test will trigger multiple parallel deliveries to the same
	// mailbox in storage.imapsql. We check that all messages
	// are successfully delivered without temporary failures.

	tt.Parallel()

	t := tests.NewT(tt)
	t.AllowFDSharing()
	t.DNS(nil)

	smtpPort := t.Port("smtp")
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Env("TEST_LMTP_ADDR=" + listener.Addr().String())

	server := smtp.NewServer(forwardingLMTP{smtpAddr: "127.0.0.1:" + strconv.Itoa(int(smtpPort))})
	server.LMTP = true
	go func() { _ = server.Serve(listener) }()
	defer server.Close()

	t.Port("imap")
	t.Config(`
		hostname maddy.test

		storage.imapsql test_store {
			driver sqlite3
			dsn imapsql.db
			sqlite3_busy_timeout 100
		}

		imap {env:TEST_ENDPOINT_imap} {
			tls off
			auth dummy
			storage &test_store
		}

		smtp {env:TEST_ENDPOINT_smtp} {
			tls off
			destination list@maddy.test {
				deliver_to lmtp tcp://{env:TEST_LMTP_ADDR}
			}
			destination maddy.test {
				deliver_to &test_store
			}
			default_destination { reject }
		}
	`)
	t.Run(2)

	imapConn := t.Conn("imap")
	defer imapConn.Close()
	imapConn.ExpectPattern(`\* OK *`)
	imapConn.Writeln(". LOGIN testusr@maddy.test 1234")
	imapConn.ExpectPattern(". OK *")

	smtpConn := t.Conn("smtp")
	defer smtpConn.Close()

	smtpConn.SMTPNegotation("localhost", nil, nil)
	for range 10 {
		smtpConn.Writeln("MAIL FROM:<sender@maddy.test>")
		smtpConn.ExpectPattern("250 *")
		for _, rcpt := range []string{"testusr@maddy.test", "list@maddy.test"} {
			smtpConn.Writeln("RCPT TO:<" + rcpt + ">")
			smtpConn.ExpectPattern("250 *")
		}
		smtpConn.Writeln("DATA")
		smtpConn.ExpectPattern("354 *")
		smtpConn.Writeln("From: <sender@maddy.test>")
		smtpConn.Writeln("Subject: forwarded message")
		smtpConn.Writeln("")
		smtpConn.Writeln("hello")
		smtpConn.Writeln(".")
		smtpConn.ExpectPattern("250 *")
	}

	imapConn.Writeln(". STATUS INBOX (MESSAGES)")
	imapConn.Expect(`* STATUS INBOX (MESSAGES 20)`)
	imapConn.ExpectPattern(". OK *")
}

// Smoke test to ensure message delivery is handled correctly.

func TestImapsqlDelivery(tt *testing.T) {
	tt.Parallel()

	t := tests.NewT(tt)
	t.AllowFDSharing()

	t.DNS(map[string]mockdns.Zone{
		"100.97.109.127.in-addr.arpa.": {PTR: []string{"client.maddy.test."}},
	})
	t.Port("imap")
	t.Port("smtp")
	t.Config(`
		storage.imapsql test_store {
			driver sqlite3
			dsn imapsql.db
		}

		imap {env:TEST_ENDPOINT_imap} {
			tls off

			auth dummy
			storage &test_store
		}

		smtp {env:TEST_ENDPOINT_smtp} {
			hostname maddy.test
			tls off

			deliver_to &test_store
		}
	`)
	t.Run(2)
	defer t.Close()

	imapConn := t.Conn("imap")
	defer imapConn.Close()
	imapConn.ExpectPattern(`\* OK *`)
	imapConn.Writeln(". LOGIN testusr@maddy.test 1234")
	imapConn.ExpectPattern(". OK *")
	imapConn.Writeln(". SELECT INBOX")
	imapConn.ExpectPattern(`\* *`)
	imapConn.ExpectPattern(`\* *`)
	imapConn.ExpectPattern(`\* *`)
	imapConn.ExpectPattern(`\* *`)
	imapConn.ExpectPattern(`\* *`)
	imapConn.ExpectPattern(`\* *`)
	imapConn.ExpectPattern(`. OK *`)

	smtpConn := t.Conn("smtp")
	defer smtpConn.Close()
	smtpConn.SMTPNegotation("localhost", nil, nil)
	smtpConn.Writeln("MAIL FROM:<sender@maddy.test>")
	smtpConn.ExpectPattern("2*")
	smtpConn.Writeln("RCPT TO:<testusr@maddy.test>")
	smtpConn.ExpectPattern("2*")
	smtpConn.Writeln("DATA")
	smtpConn.ExpectPattern("354 *")
	smtpConn.Writeln("From: <sender@maddy.test>")
	smtpConn.Writeln("To: <testusr@maddy.test>")
	smtpConn.Writeln("Subject: Hi!")
	smtpConn.Writeln("")
	smtpConn.Writeln("Hi!")
	smtpConn.Writeln(".")
	smtpConn.ExpectPattern("2*")

	time.Sleep(500 * time.Millisecond)

	imapConn.Writeln(". NOOP")
	imapConn.ExpectPattern(`\* 1 EXISTS`)
	imapConn.ExpectPattern(`\* 1 RECENT`)
	imapConn.ExpectPattern(". OK *")

	imapConn.Writeln(". FETCH 1 (BODY.PEEK[])")
	imapConn.ExpectPattern(`\* 1 FETCH (BODY\[\] {*}*`)
	imapConn.Expect(`Delivered-To: testusr@maddy.test`)
	imapConn.Expect(`Return-Path: <sender@maddy.test>`)
	imapConn.ExpectPattern(`Received: from localhost (client.maddy.test \[` + tests.DefaultSourceIP.String() + `\]) by maddy.test`)
	imapConn.ExpectPattern(` (envelope-sender <sender@maddy.test>) with ESMTP id *; *`)
	imapConn.ExpectPattern(` *`)
	imapConn.Expect("From: <sender@maddy.test>")
	imapConn.Expect("To: <testusr@maddy.test>")
	imapConn.Expect("Subject: Hi!")
	imapConn.Expect("")
	imapConn.Expect("Hi!")
	imapConn.Expect(")")
	imapConn.ExpectPattern(`. OK *`)
}

// TestImapsqlRerouteAndDirectDelivery covers issue #786: the same SMTP
// transaction reaches the SQLite store both directly and through rerouting.
func TestImapsqlRerouteAndDirectDelivery(tt *testing.T) {
	tt.Parallel()
	t := tests.NewT(tt)
	t.AllowFDSharing()
	t.DNS(nil)
	t.Port("imap")
	t.Port("smtp")
	t.Config(`
		hostname maddy.test
		storage.imapsql test_store {
			driver sqlite3
			dsn imapsql.db
		}
		imap {env:TEST_ENDPOINT_imap} {
			tls off
			auth dummy
			storage &test_store
		}
		msgpipeline local_routing {
			destination list@maddy.test {
				modify {
					replace_rcpt static {
						entry list@maddy.test testusr@maddy.test
					}
				}
				reroute {
					destination maddy.test {
						deliver_to &test_store
					}
					default_destination {
						reject
					}
				}
			}
			destination maddy.test {
				deliver_to &test_store
			}
			default_destination {
				reject
			}
		}
		smtp {env:TEST_ENDPOINT_smtp} {
			hostname maddy.test
			tls off
			deliver_to &local_routing
		}
	`)
	t.Run(2)
	defer t.Close()

	imapConn := t.Conn("imap")
	defer imapConn.Close()
	imapConn.ExpectPattern(`\* OK *`)
	imapConn.Writeln(". LOGIN testusr@maddy.test 1234")
	imapConn.ExpectPattern(". OK *")

	smtpConn := t.Conn("smtp")
	defer smtpConn.Close()
	smtpConn.SMTPNegotation("localhost", nil, nil)
	for _, recipients := range [][]string{
		{"list@maddy.test", "testusr@maddy.test"},
		{"testusr@maddy.test"},
	} {
		smtpConn.Writeln("MAIL FROM:<sender@maddy.test>")
		smtpConn.ExpectPattern("250 *")
		for _, recipient := range recipients {
			smtpConn.Writeln("RCPT TO:<" + recipient + ">")
			smtpConn.ExpectPattern("250 *")
		}
		smtpConn.Writeln("DATA")
		smtpConn.ExpectPattern("354 *")
		smtpConn.Writeln("From: <sender@maddy.test>")
		smtpConn.Writeln("To: <testusr@maddy.test>, <list@maddy.test>")
		smtpConn.Writeln("Subject: Issue 786")
		smtpConn.Writeln("")
		smtpConn.Writeln("Test message")
		smtpConn.Writeln(".")
		smtpConn.ExpectPattern("250 *")
	}

	imapConn.Writeln(". STATUS INBOX (MESSAGES)")
	// Depending on recipient deduplication, the first message can be stored
	// once or twice; the subsequent message must also be present.
	imapConn.ExpectPattern(`\* STATUS INBOX (MESSAGES [23])`)
	imapConn.ExpectPattern(". OK *")
}

func TestImapsqlDeliveryMap(tt *testing.T) {
	tt.Parallel()
	t := tests.NewT(tt)
	t.AllowFDSharing()

	t.DNS(nil)
	t.Port("imap")
	t.Port("smtp")
	t.Config(`
		storage.imapsql test_store {
			delivery_map email_localpart
			auth_normalize precis

			driver sqlite3
			dsn imapsql.db
		}

		imap {env:TEST_ENDPOINT_imap} {
			tls off

			auth dummy
			storage &test_store
		}

		smtp {env:TEST_ENDPOINT_smtp} {
			hostname maddy.test
			tls off

			deliver_to &test_store
		}
	`)
	t.Run(2)
	defer t.Close()

	imapConn := t.Conn("imap")
	defer imapConn.Close()
	imapConn.ExpectPattern(`\* OK *`)
	imapConn.Writeln(". LOGIN testusr 1234")
	imapConn.ExpectPattern(". OK *")
	imapConn.Writeln(". SELECT INBOX")
	imapConn.ExpectPattern(`\* *`)
	imapConn.ExpectPattern(`\* *`)
	imapConn.ExpectPattern(`\* *`)
	imapConn.ExpectPattern(`\* *`)
	imapConn.ExpectPattern(`\* *`)
	imapConn.ExpectPattern(`\* *`)
	imapConn.ExpectPattern(`. OK *`)

	smtpConn := t.Conn("smtp")
	defer smtpConn.Close()
	smtpConn.SMTPNegotation("localhost", nil, nil)
	smtpConn.Writeln("MAIL FROM:<sender@maddy.test>")
	smtpConn.ExpectPattern("2*")
	smtpConn.Writeln("RCPT TO:<testusr@maddy.test>")
	smtpConn.ExpectPattern("2*")
	smtpConn.Writeln("DATA")
	smtpConn.ExpectPattern("354 *")
	smtpConn.Writeln("From: <sender@maddy.test>")
	smtpConn.Writeln("To: <testusr@maddy.test>")
	smtpConn.Writeln("Subject: Hi!")
	smtpConn.Writeln("")
	smtpConn.Writeln("Hi!")
	smtpConn.Writeln(".")
	smtpConn.ExpectPattern("2*")

	time.Sleep(500 * time.Millisecond)

	imapConn.Writeln(". NOOP")
	imapConn.ExpectPattern(`\* 1 EXISTS`)
	imapConn.ExpectPattern(`\* 1 RECENT`)
	imapConn.ExpectPattern(". OK *")
}

func TestImapsqlAuthMap(tt *testing.T) {
	tt.Parallel()
	t := tests.NewT(tt)
	t.AllowFDSharing()

	t.DNS(nil)
	t.Port("imap")
	t.Port("smtp")
	t.Config(`
		storage.imapsql test_store {
			auth_map regexp "(.*)" "$1@maddy.test"
			auth_normalize precis

			driver sqlite3
			dsn imapsql.db
		}

		imap {env:TEST_ENDPOINT_imap} {
			tls off

			auth dummy
			storage &test_store
		}

		smtp {env:TEST_ENDPOINT_smtp} {
			hostname maddy.test
			tls off

			deliver_to &test_store
		}
	`)
	t.Run(2)
	defer t.Close()

	imapConn := t.Conn("imap")
	defer imapConn.Close()
	imapConn.ExpectPattern(`\* OK *`)
	imapConn.Writeln(". LOGIN testusr 1234")
	imapConn.ExpectPattern(". OK *")
	imapConn.Writeln(". SELECT INBOX")
	imapConn.ExpectPattern(`\* *`)
	imapConn.ExpectPattern(`\* *`)
	imapConn.ExpectPattern(`\* *`)
	imapConn.ExpectPattern(`\* *`)
	imapConn.ExpectPattern(`\* *`)
	imapConn.ExpectPattern(`\* *`)
	imapConn.ExpectPattern(`. OK *`)

	smtpConn := t.Conn("smtp")
	defer smtpConn.Close()
	smtpConn.SMTPNegotation("localhost", nil, nil)
	smtpConn.Writeln("MAIL FROM:<sender@maddy.test>")
	smtpConn.ExpectPattern("2*")
	smtpConn.Writeln("RCPT TO:<testusr@maddy.test>")
	smtpConn.ExpectPattern("2*")
	smtpConn.Writeln("DATA")
	smtpConn.ExpectPattern("354 *")
	smtpConn.Writeln("From: <sender@maddy.test>")
	smtpConn.Writeln("To: <testusr@maddy.test>")
	smtpConn.Writeln("Subject: Hi!")
	smtpConn.Writeln("")
	smtpConn.Writeln("Hi!")
	smtpConn.Writeln(".")
	smtpConn.ExpectPattern("2*")

	time.Sleep(500 * time.Millisecond)

	imapConn.Writeln(". NOOP")
	imapConn.ExpectPattern(`\* 1 EXISTS`)
	imapConn.ExpectPattern(`\* 1 RECENT`)
	imapConn.ExpectPattern(". OK *")
}

func TestImapsqlViaImap2Compat(tt *testing.T) {
	tt.Parallel()
	t := tests.NewT(tt)
	t.AllowFDSharing()
	t.DNS(nil)
	t.Port("imap")
	t.Port("smtp")
	t.Config(`
		storage.imapsql test_store {
			driver sqlite3
			dsn imapsql.db
		}

		imap2 {env:TEST_ENDPOINT_imap} {
			tls off

			auth dummy
			storage &test_store
		}

		smtp {env:TEST_ENDPOINT_smtp} {
			hostname maddy.test
			tls off

			deliver_to &test_store
		}
	`)
	t.Run(2)
	defer t.Close()

	imapConn, collector := t.IMAP("imap")
	defer imapConn.Close()

	require.NoError(t, imapConn.Login("testusr@maddy.test", "1234").Wait())
	_, err := imapConn.Select("INBOX", nil).Wait()
	require.NoError(t, err)

	smtpConn := t.Conn("smtp")
	defer smtpConn.Close()
	smtpConn.SMTPNegotation("localhost", nil, nil)
	smtpConn.SMTPSimpleMessage("sender@maddy.test", "testusr@maddy.test")

	time.Sleep(500 * time.Millisecond)

	require.NoError(t, imapConn.Noop().Wait())
	require.Len(t, collector.Mailboxes, 1)
	assert.EqualValues(t, *collector.Mailboxes[0].NumMessages, 1)

	body, err := imapConn.Fetch(imap.SeqSetNum(1), &imap.FetchOptions{
		BodySection: []*imap.FetchItemBodySection{{}},
	}).Collect()
	require.NoError(t, err)
	require.Len(t, body, 1)

	r := bufio.NewReader(bytes.NewBuffer(body[0].BodySection[0].Bytes))
	hdr, err := textproto.ReadHeader(r)
	require.NoError(t, err)
	assert.Equal(t, hdr.Get("Delivered-To"), "testusr@maddy.test")
	assert.Equal(t, hdr.Get("Return-Path"), "<sender@maddy.test>")
	assert.Equal(t, hdr.Get("From"), "<sender.body@maddy.test>")
	assert.Equal(t, hdr.Get("To"), "<testusr.body@maddy.test>")
	assert.Equal(t, hdr.Get("Subject"), "Hi!")

	bodyBlob, err := io.ReadAll(r)
	require.NoError(t, err)
	assert.Equal(t, string(bodyBlob), "Hi!\r\n")
}
