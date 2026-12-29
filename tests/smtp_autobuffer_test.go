//go:build integration && cgo && !nosqlite3
// +build integration,cgo,!nosqlite3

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
	"io"
	"strings"
	"testing"
	"time"

	"github.com/emersion/go-imap/v2"
	"github.com/foxcpp/go-mockdns"
	"github.com/foxcpp/maddy/tests"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestSMTPEndpoint_LargeMessage(tt *testing.T) {
	if testing.Short() {
		tt.Skip("skipping large message test in short mode")
	}

	// Send 1.44 MiB message to verify it being handled correctly
	// everywhere.
	// (Issue 389)

	tt.Parallel()

	t := tests.NewT(tt)
	t.AllowFDSharing()
	t.DNS(map[string]mockdns.Zone{
		"100.97.109.127.in-addr.arpa.": {PTR: []string{"client.maddy.test."}},
	})
	t.Port("imap")
	t.Port("smtp")
	t.Config(`
		storage.imapsql2 test_store {
			db sqlite imapsql2.db
			blob fs messages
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

	// 3000*502 ~ 1.44 MiB not including header side
	message := tests.CRLF(`From: <sender@maddy.test>
To: <testusr@maddy.test>
Subject: Hi!

` + strings.Repeat(strings.Repeat("A", 500)+"\n", 3000))

	imapConn, collector := t.IMAP("imap")
	require.NoError(t, imapConn.Login("testusr@maddy.test", "1234").Wait())
	_, err := imapConn.Select("INBOX", nil).Wait()
	require.NoError(t, err)

	smtpConn := t.SMTP("smtp")
	require.NoError(t, smtpConn.Hello("localhost"))
	require.NoError(t, smtpConn.Mail("sender@maddy.test", nil))
	require.NoError(t, smtpConn.Rcpt("testusr@maddy.test", nil))
	dataCmd, err := smtpConn.Data()
	_, err = io.WriteString(dataCmd, message)
	require.NoError(t, err)
	require.NoError(t, dataCmd.Close())

	time.Sleep(300 * time.Millisecond)

	require.NoError(t, imapConn.Noop().Wait())
	require.Len(t, collector.Mailboxes, 1)
	require.EqualValues(t, 1, *collector.Mailboxes[0].NumMessages)
	collector.Reset()

	fetchData, err := imapConn.Fetch(imap.SeqSetNum(1), &imap.FetchOptions{
		BodySection: []*imap.FetchItemBodySection{{
			Peek: true,
		}},
	}).Collect()
	require.NoError(t, err)

	require.Len(t, fetchData, 1)
	require.Len(t, fetchData[0].BodySection, 1)
	// maddy has its own headers added, so we check suffix.
	fetchedMessage := string(fetchData[0].BodySection[0].Bytes)
	//require.Equal(t, message, fetchedMessage)
	require.True(t, strings.HasSuffix(fetchedMessage, message),
		"message content mismatch: %v", fetchedMessage)
}

func TestSMTPEndpoint_FileBuffer(tt *testing.T) {
	if testing.Short() {
		tt.Skip("skipping large message tests in short mode")
	}

	run := func(tt *testing.T, bufferOpt string) {
		tt.Parallel()
		t := tests.NewT(tt)
		t.AllowFDSharing()

		t.DNS(map[string]mockdns.Zone{
			"100.97.109.127.in-addr.arpa.": {PTR: []string{"client.maddy.test."}},
		})
		t.Port("imap")
		t.Port("smtp")
		t.Config(`
		storage.imapsql2 test_store {
			db sqlite imapsql2.db
			blob fs messages
		}

		imap2 {env:TEST_ENDPOINT_imap} {
			tls off

			auth dummy
			storage &test_store
		}

		smtp {env:TEST_ENDPOINT_smtp} {
			hostname maddy.test
			tls off
			buffer ` + bufferOpt + `

			deliver_to &test_store
		}
	`)
		t.Run(2)

		// 3000*502 ~ 1.44 MiB not including header side
		message := tests.CRLF(`From: <sender@maddy.test>
To: <testusr@maddy.test>
Subject: Hi!

AAAAABBBBBB
`)

		imapConn, collector := t.IMAP("imap")
		require.NoError(t, imapConn.Login("testusr@maddy.test", "1234").Wait())
		_, err := imapConn.Select("INBOX", nil).Wait()
		require.NoError(t, err)

		smtpConn := t.SMTP("smtp")
		require.NoError(t, smtpConn.Hello("localhost"))
		require.NoError(t, smtpConn.Mail("sender@maddy.test", nil))
		require.NoError(t, smtpConn.Rcpt("testusr@maddy.test", nil))
		dataCmd, err := smtpConn.Data()
		_, err = io.WriteString(dataCmd, message)
		require.NoError(t, err)
		require.NoError(t, dataCmd.Close())

		time.Sleep(300 * time.Millisecond)

		require.NoError(t, imapConn.Noop().Wait())
		require.Len(t, collector.Mailboxes, 1)
		require.EqualValues(t, 1, *collector.Mailboxes[0].NumMessages)
		collector.Reset()

		fetchData, err := imapConn.Fetch(imap.SeqSetNum(1), &imap.FetchOptions{
			BodySection: []*imap.FetchItemBodySection{{
				Peek: true,
			}},
		}).Collect()
		require.NoError(t, err)

		require.Len(t, fetchData, 1)
		require.Len(t, fetchData[0].BodySection, 1)
		// maddy has its own headers added, so we check suffix.
		fetchedMessage := string(fetchData[0].BodySection[0].Bytes)
		//require.Equal(t, message, fetchedMessage)
		require.True(t, strings.HasSuffix(fetchedMessage, message),
			"message content mismatch: %v", fetchedMessage)
	}

	tt.Run("ram", func(tt *testing.T) { run(tt, "ram") })
	tt.Run("fs", func(tt *testing.T) { run(tt, "fs") })
}

func TestSMTPEndpoint_Autobuffer(tt *testing.T) {
	if testing.Short() {
		tt.Skip("skipping large message tests in short mode")
	}

	tt.Parallel()
	t := tests.NewT(tt)
	t.AllowFDSharing()

	t.DNS(map[string]mockdns.Zone{
		"100.97.109.127.in-addr.arpa.": {PTR: []string{"client.maddy.test."}},
	})
	t.Port("imap")
	t.Port("smtp")
	t.Config(`
		storage.imapsql2 test_store {
			db sqlite imapsql2.db
			blob fs messages
		}

		imap2 {env:TEST_ENDPOINT_imap} {
			tls off

			auth dummy
			storage &test_store
		}

		smtp {env:TEST_ENDPOINT_smtp} {
			hostname maddy.test
			tls off
			buffer auto 5b

			deliver_to &test_store
		}
	`)
	t.Run(2)
	defer t.Close()

	var (
		messageHeader = `From: <sender@maddy.test>
To: <testuser@maddy.test>
Subject: Hi!
`
		message1 = tests.CRLF(messageHeader + "\n" + "AAAAABBBBBB\n")
		message2 = tests.CRLF(messageHeader + "\n")
		message3 = tests.CRLF(messageHeader + "\n" + "AAA\n")
	)

	imapConn, _ := t.IMAP("imap")
	require.NoError(t, imapConn.Login("testusr@maddy.test", "1234").Wait())
	_, err := imapConn.Select("INBOX", nil).Wait()
	require.NoError(t, err)

	smtpConn := t.SMTP("smtp")
	require.NoError(t, smtpConn.Hello("localhost"))

	sendMsg := func(m string) {
		require.NoError(t, smtpConn.Mail("sender@maddy.test", nil))
		require.NoError(t, smtpConn.Rcpt("testusr@maddy.test", nil))
		dataCmd, err := smtpConn.Data()
		_, err = io.WriteString(dataCmd, m)
		require.NoError(t, err)
		require.NoError(t, dataCmd.Close())
	}
	sendMsg(message1)
	sendMsg(message2)
	sendMsg(message3)

	time.Sleep(500 * time.Millisecond)

	require.NoError(t, imapConn.Noop().Wait())

	fetchData, err := imapConn.Fetch(imap.SeqSetNum(1, 2, 3), &imap.FetchOptions{
		BodySection: []*imap.FetchItemBodySection{{Peek: true}},
	}).Collect()
	require.NoError(t, err)

	require.Len(t, fetchData, 3)
	for _, msg := range fetchData {
		require.Len(t, msg.BodySection, 1)
		fetchedMessage := string(msg.BodySection[0].Bytes)
		switch msg.SeqNum {
		case 1:
			if !assert.True(t, strings.HasSuffix(fetchedMessage, message1),
				"message content mismatch: %v", fetchedMessage) {
				require.Equal(t, message1, fetchedMessage) // so we will get a fancy diff in log
			}
		case 2:
			if !assert.True(t, strings.HasSuffix(fetchedMessage, message2),
				"message content mismatch: %v", fetchedMessage) {
				require.Equal(t, message2, fetchedMessage)
			}
		case 3:
			if !assert.True(t, strings.HasSuffix(fetchedMessage, message3),
				"message content mismatch: %v", fetchedMessage) {
				require.Equal(t, message3, fetchedMessage)
			}
		}
	}
}
