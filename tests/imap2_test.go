//go:build integration

package tests_test

import (
	"testing"

	"github.com/emersion/go-imap/v2"
	"github.com/foxcpp/maddy/tests"
	"github.com/stretchr/testify/require"
)

func TestIMAP2EndpointAuthMap(tt *testing.T) {
	tt.Parallel()
	t := tests.NewT(tt)
	t.AllowFDSharing()

	t.DNS(nil)
	t.Port("imap")
	t.Config(`
		storage.imapsql2 test_store {
			db sqlite imapsql2.db
			blob fs messages
		}

		imap2 {env:TEST_ENDPOINT_imap} {
			tls off

			auth_map email_localpart
			auth pass_table static {
				entry "user" "bcrypt:$2a$10$E.AuCH3oYbaRrETXfXwc0.4jRAQBbanpZiCfudsJz9bHzLr/qj6ti" # password: 123
			}
			storage &test_store
		}
	`)
	t.Run(1)
	defer t.Close()

	imapConn, _ := t.IMAP("imap")
	require.NoError(t, imapConn.Login("user@example.org", "123").Wait())
	_, err := imapConn.Select("INBOX", nil).Wait()
	require.NoError(t, err)
}

func TestIMAP2EndpointStorageMap(tt *testing.T) {
	tt.Parallel()
	t := tests.NewT(tt)
	t.AllowFDSharing()

	t.DNS(nil)
	t.Port("imap")
	t.Config(`
		storage.imapsql2 test_store {
			db sqlite imapsql.db
			blob fs messages
		}

		imap2 {env:TEST_ENDPOINT_imap} {
			tls off

			storage_map email_localpart

			auth_map email_localpart
			auth pass_table static {
				entry "user" "bcrypt:$2a$10$z9SvUwUjkY8wKOWd9IbISeEmbJua2cXRPqw7s2BnLXJuc6pIMPncK" # password: 123
			}
			storage &test_store
		}
	`)
	t.Run(1)
	defer t.Close()

	imapConn, _ := t.IMAP("imap")
	require.NoError(t, imapConn.Login("user@example.org", "123").Wait())
	require.NoError(t, imapConn.Create("testbox", nil).Wait())

	imapConn2, _ := t.IMAP("imap")
	require.NoError(t, imapConn2.Login("user@example.com", "123").Wait())
	listData, err := imapConn2.List("", "*", nil).Collect()
	require.NoError(t, err)

	require.ElementsMatch(t, []string{"testbox", "INBOX"}, mailboxNames(listData))
}

func mailboxNames(listData []*imap.ListData) []string {
	names := make([]string, len(listData))
	for i, list := range listData {
		names[i] = list.Mailbox
	}
	return names
}
