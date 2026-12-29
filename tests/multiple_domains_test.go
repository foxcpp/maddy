//go:build integration

/*
Maddy Mail Server - Composable all-in-one email server.
Copyright © 2019-2025 Max Mazurov <fox.cpp@disroot.org>, Maddy Mail Server contributors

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
	"github.com/stretchr/testify/require"
)

// Test cases based on https://maddy.email/multiple-domains/

func TestMultipleDomains_SeparateNamespace(tt *testing.T) {
	tt.Parallel()
	t := tests.NewT(tt)
	t.AllowFDSharing()
	t.DNS(nil)
	t.Port("submission")
	t.Port("imap")
	t.Config(`
		tls off
		hostname test.maddy.email

		auth.pass_table local_authdb {
			table sql_table {
				driver sqlite3
				dsn credentials.db
				table_name passwords
			}
		}
		storage.imapsql2 local_mailboxes {
			db sqlite imapsql2.db
			blob fs messages
		}

		submission {env:TEST_ENDPOINT_submission} {
			auth &local_authdb
			reject
		}
		imap2 {env:TEST_ENDPOINT_imap} {
			auth &local_authdb
			storage &local_mailboxes
		}
	`)
	t.Run(2)

	t.MustRunCLIGroup(
		[]string{"creds", "create", "-p", "user1", "user1@test1.maddy.email"},
		[]string{"creds", "create", "-p", "user2", "user2@test1.maddy.email"},
		[]string{"creds", "create", "-p", "user3", "user1@test2.maddy.email"},
		[]string{"storage", "accounts", "create", "--no-specialuse", "user1@test1.maddy.email"},
		[]string{"storage", "accounts", "create", "--no-specialuse", "user2@test1.maddy.email"},
		[]string{"storage", "accounts", "create", "--no-specialuse", "user1@test2.maddy.email"},
	)

	user1, _ := t.IMAP("imap")
	require.NoError(t, user1.Login("user1@test1.maddy.email", "user1").Wait())
	require.NoError(t, user1.Create("user1", nil).Wait())

	user1SMTP := t.Conn("submission")
	user1SMTP.SMTPNegotation("localhost", []string{"AUTH PLAIN"}, nil)
	user1SMTP.SMTPPlainAuth("user1@test1.maddy.email", "user1", true)

	user2, _ := t.IMAP("imap")
	require.NoError(t, user2.Login("user2@test1.maddy.email", "user2").Wait())
	require.NoError(t, user2.Create("user2", nil).Wait())

	user2SMTP := t.Conn("submission")
	user2SMTP.SMTPNegotation("localhost", []string{"AUTH PLAIN"}, nil)
	user2SMTP.SMTPPlainAuth("user2@test1.maddy.email", "user2", true)

	user3, _ := t.IMAP("imap")
	require.NoError(t, user3.Login("user1@test2.maddy.email", "user3").Wait())
	require.NoError(t, user3.Create("user3", nil).Wait())

	user3SMTP := t.Conn("submission")
	user3SMTP.SMTPNegotation("localhost", []string{"AUTH PLAIN"}, nil)
	user3SMTP.SMTPPlainAuth("user1@test2.maddy.email", "user3", true)

	user1List, err := user1.List("", "*", nil).Collect()
	require.NoError(t, err)
	require.ElementsMatch(t, []string{"INBOX", "user1"}, mailboxNames(user1List))

	user2List, err := user2.List("", "*", nil).Collect()
	require.NoError(t, err)
	require.ElementsMatch(t, []string{"INBOX", "user2"}, mailboxNames(user2List))

	user3List, err := user3.List("", "*", nil).Collect()
	require.NoError(t, err)
	require.ElementsMatch(t, []string{"INBOX", "user3"}, mailboxNames(user3List))
}

func TestMultipleDomains_SharedCredentials_DistinctMailboxes(tt *testing.T) {
	tt.Parallel()
	t := tests.NewT(tt)
	t.AllowFDSharing()
	t.DNS(nil)
	t.Port("submission")
	t.Port("imap")
	t.Config(`
		tls off
		hostname test.maddy.email
		auth_map email_localpart

		auth.pass_table local_authdb {
			table sql_table {
				driver sqlite3
				dsn credentials.db
				table_name passwords
			}
		}
		storage.imapsql2 local_mailboxes {
			db sqlite imapsql.db
			blob fs messages
		}

		submission {env:TEST_ENDPOINT_submission} {
			auth &local_authdb
			reject
		}
		imap2 {env:TEST_ENDPOINT_imap} {
			auth &local_authdb
			storage &local_mailboxes
		}
	`)
	t.Run(2)

	t.MustRunCLIGroup(
		[]string{"creds", "create", "-p", "user1", "user1"},
		[]string{"creds", "create", "-p", "user2", "user2"},
		[]string{"storage", "accounts", "create", "--no-specialuse", "user1@test1.maddy.email"},
		[]string{"storage", "accounts", "create", "--no-specialuse", "user2@test1.maddy.email"},
		[]string{"storage", "accounts", "create", "--no-specialuse", "user1@test2.maddy.email"},
	)

	user1, _ := t.IMAP("imap")
	require.NoError(t, user1.Login("user1@test1.maddy.email", "user1").Wait())
	require.NoError(t, user1.Create("user1", nil).Wait())

	user1SMTP := t.Conn("submission")
	user1SMTP.SMTPNegotation("localhost", []string{"AUTH PLAIN"}, nil)
	user1SMTP.SMTPPlainAuth("user1@test1.maddy.email", "user1", true)

	user2, _ := t.IMAP("imap")
	require.NoError(t, user2.Login("user2@test1.maddy.email", "user2").Wait())
	require.NoError(t, user2.Create("user2", nil).Wait())

	user2SMTP := t.Conn("submission")
	user2SMTP.SMTPNegotation("localhost", []string{"AUTH PLAIN"}, nil)
	user2SMTP.SMTPPlainAuth("user2@test1.maddy.email", "user2", true)

	user3, _ := t.IMAP("imap")
	require.NoError(t, user3.Login("user1@test2.maddy.email", "user1").Wait())
	require.NoError(t, user3.Create("user3", nil).Wait())

	user3SMTP := t.Conn("submission")
	user3SMTP.SMTPNegotation("localhost", []string{"AUTH PLAIN"}, nil)
	user3SMTP.SMTPPlainAuth("user1@test2.maddy.email", "user1", true)

	user1List, err := user1.List("", "*", nil).Collect()
	require.NoError(t, err)
	require.ElementsMatch(t, []string{"INBOX", "user1"}, mailboxNames(user1List))

	user2List, err := user2.List("", "*", nil).Collect()
	require.NoError(t, err)
	require.ElementsMatch(t, []string{"INBOX", "user2"}, mailboxNames(user2List))

	user3List, err := user3.List("", "*", nil).Collect()
	require.NoError(t, err)
	require.ElementsMatch(t, []string{"INBOX", "user3"}, mailboxNames(user3List))
}

func TestMultipleDomains_SharedCredentials_SharedMailboxes(tt *testing.T) {
	tt.Parallel()
	t := tests.NewT(tt)
	t.AllowFDSharing()
	t.DNS(nil)
	t.Port("submission")
	t.Port("imap")
	t.Config(`
		tls off
		hostname test.maddy.email
		auth_map email_localpart_optional

		auth.pass_table local_authdb {
			table sql_table {
				driver sqlite3
				dsn credentials.db
				table_name passwords
			}
		}
		storage.imapsql2 local_mailboxes {
			db sqlite imapsql2.db
			blob fs messages

			delivery_map email_localpart_optional
		}

		submission {env:TEST_ENDPOINT_submission} {
			auth &local_authdb
			reject
		}
		imap2 {env:TEST_ENDPOINT_imap} {
			auth &local_authdb
			storage &local_mailboxes

			storage_map email_localpart_optional
		}
	`)
	t.Run(2)

	t.MustRunCLIGroup(
		[]string{"creds", "create", "-p", "user1", "user1"},
		[]string{"creds", "create", "-p", "user2", "user2"},
		[]string{"storage", "accounts", "create", "--no-specialuse", "user1"},
		[]string{"storage", "accounts", "create", "--no-specialuse", "user2"},
	)

	user1, _ := t.IMAP("imap")
	require.NoError(t, user1.Login("user1", "user1").Wait())
	require.NoError(t, user1.Create("user1", nil).Wait())

	user1SMTP := t.Conn("submission")
	user1SMTP.SMTPNegotation("localhost", []string{"AUTH PLAIN"}, nil)
	user1SMTP.SMTPPlainAuth("user1", "user1", true)

	user2, _ := t.IMAP("imap")
	require.NoError(t, user2.Login("user2@test1.maddy.email", "user2").Wait())
	require.NoError(t, user2.Create("user2", nil).Wait())

	user2SMTP := t.Conn("submission")
	user2SMTP.SMTPNegotation("localhost", []string{"AUTH PLAIN"}, nil)
	user2SMTP.SMTPPlainAuth("user2", "user2", true)

	user12, _ := t.IMAP("imap")
	require.NoError(t, user12.Login("user1@test2.maddy.email", "user1").Wait())
	require.NoError(t, user12.Create("user12", nil).Wait())

	user13, _ := t.IMAP("imap")
	require.NoError(t, user13.Login("user1@test.maddy.email", "user1").Wait())
	require.NoError(t, user13.Create("user13", nil).Wait())

	user12SMTP := t.Conn("submission")
	user12SMTP.SMTPNegotation("localhost", []string{"AUTH PLAIN"}, nil)
	user12SMTP.SMTPPlainAuth("user1", "user1", true)

	user13SMTP := t.Conn("submission")
	user13SMTP.SMTPNegotation("localhost", []string{"AUTH PLAIN"}, nil)
	user13SMTP.SMTPPlainAuth("user1@test.maddy.email", "user1", true)

	user1List, err := user1.List("", "*", nil).Collect()
	require.NoError(t, err)
	require.ElementsMatch(t, []string{"INBOX", "user1", "user12", "user13"}, mailboxNames(user1List))

	user2List, err := user2.List("", "*", nil).Collect()
	require.NoError(t, err)
	require.ElementsMatch(t, []string{"INBOX", "user2"}, mailboxNames(user2List))

	user12List, err := user12.List("", "*", nil).Collect()
	require.NoError(t, err)
	require.ElementsMatch(t, []string{"INBOX", "user1", "user12", "user13"}, mailboxNames(user12List))
}
