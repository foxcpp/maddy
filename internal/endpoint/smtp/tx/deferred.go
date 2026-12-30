package smtptx

import (
	"context"
	"fmt"
	"io"

	"github.com/emersion/go-smtp"
)

type deferredTx struct {
	tx Tx

	mailOk bool

	hasFrom  bool
	mailFrom string
	opts     *smtp.MailOptions
	mailErr  error
}

func NewDeferred(tx Tx) Tx {
	return &deferredTx{tx: tx}
}

func (tx *deferredTx) ID() string {
	return tx.tx.ID()
}

func (tx *deferredTx) Mail(_ context.Context, from string, opts *smtp.MailOptions) error {
	tx.mailFrom = from
	tx.opts = opts
	tx.hasFrom = true

	return nil
}

func (tx *deferredTx) Rcpt(ctx context.Context, to string, opts *smtp.RcptOptions) error {
	if !tx.hasFrom {
		panic("Rcpt called before successful Mail")
	}

	if !tx.mailOk {
		if tx.mailErr != nil {
			return tx.mailErr
		}

		if err := tx.tx.Mail(ctx, tx.mailFrom, tx.opts); err != nil {
			return fmt.Errorf("deferred MAIL FROM: %w", err)
		}
		tx.mailOk = true
	}

	return tx.tx.Rcpt(ctx, to, opts)
}

func (tx *deferredTx) Data(ctx context.Context, r io.Reader) error {
	if tx.tx == nil {
		panic("Data called before successful Rcpt")
	}

	return tx.tx.Data(ctx, r)
}

func (tx *deferredTx) LMTPData(ctx context.Context, r io.Reader, sc smtp.StatusCollector) error {
	if tx.tx == nil {
		panic("LMTPData called before successful Rcpt")
	}

	return tx.tx.LMTPData(ctx, r, sc)
}

func (tx *deferredTx) Close() error {
	if tx.tx != nil {
		return tx.tx.Close()
	}
	return nil
}
