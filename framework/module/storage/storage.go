package storage

import (
	"context"

	"github.com/emersion/go-imap/v2"
	"github.com/emersion/go-imap/v2/imapserver"
	"github.com/emersion/go-sasl"
)

type Session interface {
	imapserver.Session

	// may implement other extension interfaces

	Conn() *imapserver.Conn

	// SetLoginCallback and WithSASL are always called by imap2 endpoint to inject
	// authentication provider into existing Session object to avoid hiding
	// extension interfaces.

	SetLoginCallback(callback func(ctx context.Context, username, password string) error)
	WithSASL(mechanisms []string, cb func(mech string) (sasl.Server, error)) imapserver.SessionSASL

	SetAccount(ctx context.Context, accountID string) error
	UnsetAccountID(ctx context.Context) error
}

type Storage interface {
	NewSession(ctx context.Context, conn *imapserver.Conn) (Session, *imapserver.GreetingData, error)
	AvailableCaps() imap.CapSet
}
