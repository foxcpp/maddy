//go:build darwin || dragonfly || freebsd || linux || netbsd || openbsd || solaris
// +build darwin dragonfly freebsd linux netbsd openbsd solaris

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

package maddy

import (
	"os"
	"os/signal"
	"syscall"

	"github.com/foxcpp/maddy/framework/hooks"
	"github.com/foxcpp/maddy/framework/log"
)

// listenSignals creates signal handler channel but does not listen to them.
// The registration lives until stopSignals is called, so a reload loop can
// re-enter handleSignals without losing the handler.
func listenSignals() chan os.Signal {
	sig := make(chan os.Signal, 5)
	signal.Notify(sig, os.Interrupt, syscall.SIGTERM, syscall.SIGHUP, syscall.SIGINT, syscall.SIGUSR1, syscall.SIGUSR2)
	return sig
}

// stopSignals unregisters the handler created by listenSignals. The caller of
// listenSignals owns that lifetime; handleSignals deliberately does not stop
// it, see the comment there.
func stopSignals(sig chan os.Signal) {
	signal.Stop(sig)
}

// handleSignals function listens on OS signals channel.
//
// OS-specific signals that correspond to the program termination
// (SIGTERM, SIGHUP, SIGINT) will cause this function to return.
//
// SIGUSR1 will call reinitLogging without returning.
//
// It does not stop signal handling when it returns, and must not: moduleMain
// calls it again after every reload, and a signal.Stop on the way out would
// leave the running server with no handler at all - SIGINT would kill it
// without the graceful shutdown path, and the next SIGUSR2 would be ignored.
// The caller owns the registration lifetime (listenSignals/stopSignals).
func handleSignals(sig chan os.Signal) (reload bool) {
	for {
		switch s := <-sig; s {
		case syscall.SIGUSR1:
			log.Printf("signal received (%s), rotating logs", s.String())
			systemdStatus(SDReloading, "Reopening logs...")
			hooks.RunHooks(hooks.EventLogRotate)
			systemdStatus(SDReady, "Listening for incoming connections...")
		case syscall.SIGUSR2:
			log.Printf("signal received (%s), reloading configuration", s.String())
			return true
		default:
			go func() {
				s := handleSignals(sig)
				log.Printf("forced shutdown due to signal (%v)!", s)
				os.Exit(1)
			}()

			log.Printf("signal received (%v), next signal will force immediate shutdown.", s)
			return false
		}
	}
}
