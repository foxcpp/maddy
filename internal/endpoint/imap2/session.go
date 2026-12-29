/*
Maddy Mail Server - Composable all-in-one email server.
Copyright © 2019-2026 Max Mazurov <fox.cpp@disroot.org>, Maddy Mail Server contributors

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

package imap2

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"

	"github.com/emersion/go-imap/v2/imapserver"
	"github.com/emersion/go-sasl"
	"github.com/foxcpp/maddy/framework/module"
	"github.com/foxcpp/maddy/framework/module/storage"
	"github.com/foxcpp/maddy/internal/auth"
)

func (endp *Endpoint) NewSession(conn *imapserver.Conn) (imapserver.Session, *imapserver.GreetingData, error) {
	storageSession, data, err := endp.Store.NewSession(context.TODO(), conn)
	if err != nil {
		return nil, nil, err
	}

	storageSession.SetLoginCallback(func(ctx context.Context, username, password string) error {
		return endp.Login(storageSession, username, password)
	})

	storageSession = storageSession.WithSASL(endp.saslAuth.SASLMechanisms(), func(mech string) (sasl.Server, error) {
		return endp.Authenticate(storageSession, mech)
	}).(storage.Session)

	return storageSession, data, nil
}

func (endp *Endpoint) Login(session storage.Session, username, password string) error {
	// saslAuth handles AuthMap calling.
	err := endp.saslAuth.AuthPlain(endp.authContext(session.Conn()), username, password)
	if err != nil {
		endp.log.Error("authentication failed", err,
			"username", username, "src_ip", session.Conn().NetConn().RemoteAddr())
		return imapserver.ErrAuthFailed
	}

	storageUsername, err := endp.usernameForStorage(context.TODO(), username)
	if err != nil {
		if errors.Is(err, imapserver.ErrAuthFailed) {
			return err
		}
		endp.log.Error("authentication failed due to an internal error", err,
			"username", username, "src_ip", session.Conn().NetConn().RemoteAddr())
		return fmt.Errorf("internal server error")
	}

	return session.SetAccount(context.TODO(), storageUsername)
}

func (endp *Endpoint) authContext(conn *imapserver.Conn) *module.AuthContext {
	// saslAuth handles AuthMap calling.
	var tlsState *tls.ConnectionState
	if tlsConn, ok := conn.NetConn().(*tls.Conn); ok {
		tlsState = new(tlsConn.ConnectionState())
	}

	return &module.AuthContext{
		Service:    "IMAP",
		LocalAddr:  conn.NetConn().LocalAddr(),
		RemoteAddr: conn.NetConn().RemoteAddr(),
		TLS:        tlsState,
		ProxiedTLS: nil,
	}
}

func (endp *Endpoint) Authenticate(session storage.Session, mech string) (sasl.Server, error) {
	srv := endp.saslAuth.CreateSASL(
		mech, (*auth.SASLContext)(endp.authContext(session.Conn())),
		func(identity string, data auth.ContextData) error {
			return session.SetAccount(context.TODO(), identity)
		},
	)
	return srv, nil
}
