package imapsql

import (
	"context"

	"github.com/emersion/go-imap/v2"
	"github.com/emersion/go-imap/v2/imapserver"
	"github.com/foxcpp/go-imap-sql/imap2"
	"github.com/foxcpp/maddy/framework/module/storage"
)

func (store *Storage) NewSession(ctx context.Context, conn *imapserver.Conn) (storage.Session, *imapserver.GreetingData, error) {
	imapSession, greetingData, err := store.Back2.NewSession(conn)
	if err != nil {
		return nil, nil, err
	}
	maddySession, ok := imapSession.(storage.Session)
	if !ok {
		panic("imap session does not implement storage.Session")
	}

	return maddySession, greetingData, nil
}

func (store *Storage) AvailableCaps() imap.CapSet {
	return imap2.Caps()
}
