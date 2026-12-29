package smtptx

import (
	"context"
	"io"

	"github.com/emersion/go-smtp"
)

type Tx interface {
	ID() string
	Mail(ctx context.Context, from string, opts *smtp.MailOptions) error
	Rcpt(ctx context.Context, to string, opts *smtp.RcptOptions) error
	Data(ctx context.Context, r io.Reader) error
	LMTPData(ctx context.Context, r io.Reader, sc smtp.StatusCollector) error
	Close() error
}
