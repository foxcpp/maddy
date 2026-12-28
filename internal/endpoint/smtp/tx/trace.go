package smtptx

import (
	"context"
	"io"
	"runtime/trace"

	"github.com/emersion/go-smtp"
)

type TraceableTx struct {
	tx  Tx
	ctx context.Context
}

func NewTrace(rootCtx context.Context, tx Tx) *TraceableTx {
	return &TraceableTx{tx: tx, ctx: rootCtx}
}

func (tx *TraceableTx) ID() string {
	return tx.tx.ID()
}

func (tx *TraceableTx) Mail(from string, opts *smtp.MailOptions) error {
	ctx, bodyTask := trace.NewTask(tx.ctx, "MAIL")
	defer bodyTask.End()

	return tx.tx.Mail(ctx, from, opts)
}

func (tx *TraceableTx) Rcpt(to string, opts *smtp.RcptOptions) error {
	ctx, bodyTask := trace.NewTask(tx.ctx, "RCPT")
	defer bodyTask.End()

	return tx.tx.Rcpt(ctx, to, opts)
}

func (tx *TraceableTx) Data(r io.Reader) error {
	ctx, bodyTask := trace.NewTask(tx.ctx, "DATA")
	defer bodyTask.End()

	return tx.tx.Data(ctx, r)
}

func (tx *TraceableTx) LMTPData(r io.Reader, sc smtp.StatusCollector) error {
	ctx, bodyTask := trace.NewTask(tx.ctx, "DATA")
	defer bodyTask.End()

	return tx.tx.LMTPData(ctx, r, sc)
}

func (tx *TraceableTx) Close() error {
	return tx.tx.Close()
}
