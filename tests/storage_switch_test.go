//go:build !no_imap1 && integration

package tests_test

import (
	"testing"

	"github.com/foxcpp/maddy/tests"
	"github.com/stretchr/testify/require"
)

func TestImapsqlImapsql2Split(tt *testing.T) {
	tt.Parallel()
	t := tests.NewT(tt)
	// XXX: Causes weird issues. Needs investigation.
	//t.AllowFDSharing()
	t.DNS(nil)
	t.Port("imap")
	t.Config(`
		storage.v1.imapsql test_store {
			driver sqlite3
			dsn imapsql.db
		}
		storage.imapsql2 test_store2 {
			db sqlite imapsql2.db
			blob fs messages
		}

		imap2 {env:TEST_ENDPOINT_imap} {
			tls off
			auth dummy
			storage switch {
				mapping static { }
				named imapsql2 &test_store2
				default &test_store
			}
		}`)
	t.Run(2)

	t.MustRunCLIGroup(
		[]string{"storage", "accounts", "create", "--cfg-block", "test_store2", "--no-specialuse", "migrated@maddy.test"},
		[]string{"imap-acct", "create", "--cfg-block", "test_store", "--no-specialuse", "migrated@maddy.test"},
	)

	cl1, _ := t.IMAP("imap")
	require.NoError(t, cl1.Login("migrated@maddy.test", "1").Wait())
	require.NoError(t, cl1.Create("OriginalFolder", nil).Wait())
	require.NoError(t, cl1.Close())

	// Map into new storage.
	t.Config(`
		storage.v1.imapsql test_store {
			driver sqlite3
			dsn imapsql.db
		}
		storage.imapsql2 test_store2 {
			db sqlite imapsql2.db
			blob fs messages
		}

		imap2 {env:TEST_ENDPOINT_imap} {
			io_debug
			debug

			tls off
			auth dummy
			storage switch {
				mapping static {
					entry migrated@maddy.test imapsql2
				}
				named imapsql2 &test_store2
				default &test_store
			}
		}`)

	cl2, _ := t.IMAP("imap")
	require.NoError(t, cl2.Login("migrated@maddy.test", "1").Wait())
	listData, err := cl2.List("", "%", nil).Collect()
	require.NoError(t, err)
	require.Len(t, listData, 1)
	require.Equal(t, "INBOX", listData[0].Mailbox)
	// OriginalFolder is gone because it does not exist in new storage account.
	require.NoError(t, cl2.Close())
}
