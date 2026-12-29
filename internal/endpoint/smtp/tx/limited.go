package smtptx

import (
	"context"
	"io"
	"net"

	"github.com/emersion/go-smtp"
	"github.com/foxcpp/maddy/framework/address"
	"github.com/foxcpp/maddy/framework/exterrors"
	"github.com/foxcpp/maddy/framework/module"
	"github.com/foxcpp/maddy/internal/limits"
)

type limitedTx struct {
	tx     Tx
	limits *limits.Group
	conn   *module.ConnState

	release limits.ReleaseFunc
}

func NewLimited(tx Tx, limits *limits.Group, conn *module.ConnState) Tx {
	return &limitedTx{
		tx:     tx,
		limits: limits,
		conn:   conn,
	}
}

func (tx *limitedTx) ID() string {
	return tx.tx.ID()
}

func (tx *limitedTx) Mail(ctx context.Context, from string, opts *smtp.MailOptions) error {
	domain := ""
	if from != "" {
		var err error
		_, domain, err = address.Split(from)
		if err != nil {
			return err
		}
	}
	remoteIP, ok := tx.conn.RemoteAddr.(*net.TCPAddr)
	if !ok {
		remoteIP = &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1)}
	}
	releaseMsg, err := tx.limits.TakeMsg(context.Background(), remoteIP.IP, domain)
	if err != nil {
		if limits.IsErrHighLoad(err) {
			return &exterrors.SMTPError{
				Code:         451,
				EnhancedCode: exterrors.EnhancedCode{4, 4, 5},
				Message:      "High load, try again later",
			}
		}
		return err
	}
	tx.release = releaseMsg

	return tx.tx.Mail(ctx, from, opts)
}

func (tx *limitedTx) Rcpt(ctx context.Context, to string, opts *smtp.RcptOptions) error {
	return tx.tx.Rcpt(ctx, to, opts)
}

func (tx *limitedTx) Data(ctx context.Context, r io.Reader) error {
	return tx.tx.Data(ctx, r)
}

func (tx *limitedTx) LMTPData(ctx context.Context, r io.Reader, sc smtp.StatusCollector) error {
	return tx.tx.LMTPData(ctx, r, sc)
}

func (tx *limitedTx) Close() error {
	err := tx.tx.Close()
	if tx.release != nil {
		tx.release()
	}
	return err
}
