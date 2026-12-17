package _switch

import (
	"context"

	"github.com/emersion/go-imap/v2"
	"github.com/emersion/go-imap/v2/imapserver"
	"github.com/emersion/go-sasl"
	"github.com/foxcpp/maddy/framework/module/storage"
)

type deferredSession struct {
	S storage.Session

	s    *split
	conn *imapserver.Conn

	loginCb func(ctx context.Context, username, password string) error
}

var errAuthenticateFirst = &imap.Error{
	Type: imap.StatusResponseTypeBad,
	Code: imap.ResponseCodeClientBug,
	Text: "Authenticate first",
}

func (s *deferredSession) SetLoginCallback(callback func(ctx context.Context, username, password string) error) {
	s.loginCb = callback
}

type saslSession struct {
	*deferredSession
	mechanisms []string
	cb         func(mech string) (sasl.Server, error)
}

func (s *deferredSession) WithSASL(mechanisms []string, cb func(mech string) (sasl.Server, error)) imapserver.SessionSASL {
	return &saslSession{
		deferredSession: s,
		mechanisms:      mechanisms,
		cb:              cb,
	}
}

func (s saslSession) AuthenticateMechanisms() []string {
	return s.mechanisms
}

func (s saslSession) Authenticate(mech string) (sasl.Server, error) {
	return s.cb(mech)
}

func (s *deferredSession) Login(username, password string) error {
	if s.loginCb != nil {
		return s.loginCb(context.Background(), username, password)
	}

	panic("Login call for deferredSession is invalid without loginCb provided")
}

func (s *deferredSession) SetAccount(ctx context.Context, accountID string) error {
	if s.S != nil {
		if err := s.S.Close(); err != nil {
			return err
		}
	}

	back, err := s.s.storeForAccount(ctx, accountID)
	if err != nil {
		return err
	}

	sess, data, err := back.NewSession(ctx, s.conn)
	if err != nil {
		return err
	}
	if data.PreAuth {
		panic("PreAuth cannot be used by storage backend directly")
	}

	if err := sess.SetAccount(ctx, accountID); err != nil {
		_ = sess.Close()
		return err
	}

	s.S = sess
	return nil
}

func (s *deferredSession) Move(w *imapserver.MoveWriter, numSet imap.NumSet, dest string) error {
	if s.S == nil {
		return errAuthenticateFirst
	}
	return s.S.(imapserver.SessionMove).Move(w, numSet, dest)
}

func (s *deferredSession) AppendLimit() uint32 {
	if s.S == nil {
		panic(errAuthenticateFirst)
	}
	return s.S.(imapserver.SessionAppendLimit).AppendLimit()
}

func (s *deferredSession) Namespace() (*imap.NamespaceData, error) {
	if s.S == nil {
		return nil, errAuthenticateFirst
	}
	return s.S.(imapserver.SessionNamespace).Namespace()
}

func (s *deferredSession) Unauthenticate() error {
	if s.S == nil {
		return nil
	}
	if err := s.S.Close(); err != nil {
		return err
	}
	s.S = nil
	return nil
}

func (s *deferredSession) Close() error {
	if s.S == nil {
		return nil
	}

	return s.S.Close()
}

// we rely on imapserver to check connection state and now call session

func (s *deferredSession) Select(mailbox string, options *imap.SelectOptions) (*imap.SelectData, error) {
	return s.S.Select(mailbox, options)
}

func (s *deferredSession) Create(mailbox string, options *imap.CreateOptions) error {
	return s.S.Create(mailbox, options)
}

func (s *deferredSession) Delete(mailbox string) error {
	return s.S.Delete(mailbox)
}

func (s *deferredSession) Rename(mailbox, newName string, options *imap.RenameOptions) error {
	return s.S.Rename(mailbox, newName, options)
}

func (s *deferredSession) Subscribe(mailbox string) error {
	return s.S.Subscribe(mailbox)
}

func (s *deferredSession) Unsubscribe(mailbox string) error {
	return s.S.Unsubscribe(mailbox)
}

func (s *deferredSession) List(w *imapserver.ListWriter, ref string, patterns []string, options *imap.ListOptions) error {
	return s.S.List(w, ref, patterns, options)
}

func (s *deferredSession) Status(mailbox string, options *imap.StatusOptions) (*imap.StatusData, error) {
	return s.S.Status(mailbox, options)
}

func (s *deferredSession) Append(mailbox string, r imap.LiteralReader, options *imap.AppendOptions) (*imap.AppendData, error) {
	return s.S.Append(mailbox, r, options)
}

func (s *deferredSession) Poll(w *imapserver.UpdateWriter, allowExpunge bool) error {
	return s.S.Poll(w, allowExpunge)
}

func (s *deferredSession) Idle(w *imapserver.UpdateWriter, stop <-chan struct{}) error {
	return s.S.Unselect()
}

func (s *deferredSession) Unselect() error {
	return s.S.Unselect()
}

func (s *deferredSession) Expunge(w *imapserver.ExpungeWriter, uids *imap.UIDSet) error {
	return s.S.Expunge(w, uids)
}

func (s *deferredSession) Search(kind imapserver.NumKind, criteria *imap.SearchCriteria, options *imap.SearchOptions) (*imap.SearchData, error) {
	return s.S.Search(kind, criteria, options)
}

func (s *deferredSession) Fetch(w *imapserver.FetchWriter, numSet imap.NumSet, options *imap.FetchOptions) error {
	return s.S.Fetch(w, numSet, options)
}

func (s *deferredSession) Store(w *imapserver.FetchWriter, numSet imap.NumSet, flags *imap.StoreFlags, options *imap.StoreOptions) (*imap.StoreData, error) {
	return s.S.Store(w, numSet, flags, options)
}

func (s *deferredSession) Copy(numSet imap.NumSet, dest string) (*imap.CopyData, error) {
	return s.S.Copy(numSet, dest)
}

func (s *deferredSession) Conn() *imapserver.Conn {
	return s.conn
}

func (s *deferredSession) UnsetAccountID(ctx context.Context) error {
	_ = s.S.Close()
	s.S = nil
	return nil
}
