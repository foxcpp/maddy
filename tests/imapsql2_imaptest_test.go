//go:build integration

package tests_test

import (
	"flag"
	"strconv"
	"sync/atomic"
	"testing"

	"github.com/foxcpp/go-imaptest"
	"github.com/foxcpp/maddy/tests"
)

var (
	flagImaptestBinary     = flag.String("integration.imaptest", "", "Path to imaptest binary")
	flagImaptestScriptDir  = flag.String("integration.imaptest-dir", "", "Path to imaptest scripted tests directory")
	flagImaptestStress     = flag.Bool("integration.imaptest-stress", false, "Run imaptest stress testing")
	flagImaptestStressMbox = flag.String("integration.imaptest-stress-mbox", "", "Mailbox file to use for imaptest stress tests")
)

func TestImapsql2ImaptestScripted(tt *testing.T) {
	if flagImaptestScriptDir == nil || *flagImaptestScriptDir == "" {
		tt.Skip("No integration test scripts directory specified")
	}

	t := tests.NewT(tt)
	t.AllowFDSharing()
	t.Parallel()
	imapPort := t.Port("imap")
	t.Config(`
		storage.imapsql2 local_mailboxes {
			db sqlite imapsql.db
			blob fs messages
		}

		imap2 {env:TEST_ENDPOINT_imap} {
			tls off

			auth dummy
			storage &local_mailboxes
		}
	`)
	t.DNS(nil)
	t.Run(1)

	accountIndex := atomic.Int32{}

	imaptest.RunScriptedDir(tt, imaptest.ScriptedConfig{
		ImaptestPath: *flagImaptestBinary,
		Server: func(tt testing.TB) imaptest.TestServer {
			curAccountIndex := accountIndex.Add(1)
			acctName := "foxcpp" + strconv.Itoa(int(curAccountIndex)) + "@maddy.test"
			t.MustRunCLI("storage", "accounts", "create", acctName)

			return imaptest.TestServer{
				Host:     "127.0.0.1",
				Port:     int(imapPort),
				Username: acctName,
				Password: "any-password",
			}
		},
		NoParallel:       true,
		FailOnStateError: false,
	}, *flagImaptestScriptDir)
}

func TestImapsql2ImaptestStress(tt *testing.T) {
	if !*flagImaptestStress {
		tt.Skip("imaptest stress disabled")
	}

	t := tests.NewT(tt)
	t.AllowFDSharing()
	t.Parallel()
	if !tests.DebugLog {
		t.DisableServerLog() // too noisy
	}
	imapPort := t.Port("imap")
	t.Config(`
		storage.imapsql2 local_mailboxes {
			db sqlite imapsql.db
			blob fs messages
		}

		imap2 {env:TEST_ENDPOINT_imap} {
			tls off

			auth dummy
			storage &local_mailboxes
		}
	`)
	t.DNS(nil)
	t.Run(1)

	t.MustRunCLI("storage", "accounts", "create", "foxcpp@maddy.test")

	imaptest.RunStress(tt, imaptest.StressCfg{
		ImaptestPath: *flagImaptestBinary,
		Server: func(tt testing.TB) imaptest.TestServer {
			return imaptest.TestServer{
				Host:     "127.0.0.1",
				Port:     int(imapPort),
				Username: "foxcpp@maddy.test",
				Password: "any-password",
			}
		},
		SecondsToRun:     10,
		Clients:          5,
		FailOnStateError: false,
		Additional: &imaptest.Args{
			Mbox: *flagImaptestStressMbox,
		},
	})
}
