package smtptx

import (
	"bufio"
	"context"
	"fmt"
	"io"

	"github.com/emersion/go-message/textproto"
	"github.com/emersion/go-smtp"
	"github.com/foxcpp/maddy/framework/buffer"
	"github.com/foxcpp/maddy/framework/exterrors"
	"github.com/foxcpp/maddy/framework/log"
	"github.com/foxcpp/maddy/framework/module"
)

type DeliveryCfg struct {
	BufferFunc        func(io.Reader) (buffer.Buffer, error)
	MaxReceivedCount  int
	SubmissionPrepare bool
	MaxHeaderBytes    int64
	SubmissionDomain  string // used for domain replacements in submissionPrepare
}

type deliveryTx struct {
	cfg *DeliveryCfg
	tgt module.DeliveryTarget
	log *log.Logger

	meta *module.MsgMetadata
	d    module.Delivery

	committed bool
}

func NewDelivery(
	cfg *DeliveryCfg,
	tgt module.DeliveryTarget,
	log *log.Logger,
	meta *module.MsgMetadata,
) Tx {
	return &deliveryTx{
		cfg:  cfg,
		tgt:  tgt,
		log:  log,
		meta: meta,
	}
}

func (tx *deliveryTx) ID() string {
	return tx.meta.ID
}

func (tx *deliveryTx) Mail(ctx context.Context, from string, opts *smtp.MailOptions) error {
	if tx.meta.OriginalFrom == "" {
		tx.meta.OriginalFrom = from
	}

	d, err := tx.tgt.StartDelivery(ctx, tx.meta, from)
	if err != nil {
		return err
	}
	tx.d = d
	return nil
}

func (tx *deliveryTx) Rcpt(ctx context.Context, to string, opts *smtp.RcptOptions) error {
	if tx.d == nil {
		panic("Rcpt called before successful Mail")
	}

	return tx.d.AddRcpt(ctx, to, *opts)
}

func (tx *deliveryTx) commitBody(ctx context.Context, header textproto.Header, bodyBuffer buffer.Buffer) error {
	if err := tx.d.Body(ctx, header, bodyBuffer); err != nil {
		return fmt.Errorf("body: %w", err)
	}

	return tx.commit(ctx)
}

func (tx *deliveryTx) commit(ctx context.Context) error {
	if err := tx.d.Commit(ctx); err != nil {
		return fmt.Errorf("commit: %w", err)
	}
	tx.committed = true

	return nil
}

func (tx *deliveryTx) Data(ctx context.Context, r io.Reader) error {
	header, body, err := tx.readHeader(r)
	if err != nil {
		return err
	}

	if sd, ok := tx.d.(module.StreamingDelivery); ok && sd.CanStreamBody() {
		if err := sd.BodyStream(ctx, header, body); err != nil {
			return fmt.Errorf("body: %w", err)
		}
		return tx.commit(ctx)
	}

	bodyBuffer, err := tx.bufferBody(body)
	if err != nil {
		return err
	}
	defer func() {
		if err := bodyBuffer.Remove(); err != nil {
			tx.log.Error("body buffer remove failed", err)
		}
	}()

	if err := tx.commitBody(ctx, header, bodyBuffer); err != nil {
		return err
	}

	return nil
}

type statusBuffer struct {
	m map[string]error
}

func (s statusBuffer) SetStatus(rcptTo string, err error) {
	s.m[rcptTo] = err
}

func (tx *deliveryTx) LMTPData(ctx context.Context, r io.Reader, sc smtp.StatusCollector) error {
	header, bodyBuffer, err := tx.prepareBody(ctx, r)
	if err != nil {
		return err
	}
	defer func() {
		if err := bodyBuffer.Remove(); err != nil {
			tx.log.Error("body buffer remove failed", err)
		}
	}()

	pd, ok := tx.d.(module.PartialDelivery)
	if !ok {
		// Don't bother exploding into sc. go-smtp will take care of this.
		return tx.commitBody(ctx, header, bodyBuffer)
	}

	status := statusBuffer{m: make(map[string]error)}
	pd.BodyNonAtomic(ctx, status, header, bodyBuffer)

	if err := tx.d.Commit(ctx); err != nil {
		return err
	}

	for rcpt, rcptStatus := range status.m {
		sc.SetStatus(rcpt, rcptStatus)
	}

	tx.committed = true

	return nil
}

func (tx *deliveryTx) Close() error {
	if tx.committed || tx.d == nil {
		return nil
	}

	return tx.d.Abort(context.TODO())
}

func (tx *deliveryTx) prepareBody(_ context.Context, r io.Reader) (textproto.Header, buffer.Buffer, error) {
	header, body, err := tx.readHeader(r)
	if err != nil {
		return textproto.Header{}, nil, err
	}

	buf, err := tx.bufferBody(body)
	if err != nil {
		return textproto.Header{}, nil, err
	}

	return header, buf, nil
}

func (tx *deliveryTx) readHeader(r io.Reader) (textproto.Header, io.Reader, error) {
	limitr := limitReader(r, tx.cfg.MaxHeaderBytes, &exterrors.SMTPError{
		Code:         552,
		EnhancedCode: exterrors.EnhancedCode{5, 3, 4},
		Message:      "Message header size exceeds limit",
	})

	bufr := bufio.NewReader(limitr)
	header, err := textproto.ReadHeader(bufr)
	if err != nil {
		return textproto.Header{}, nil, fmt.Errorf("I/O error while parsing header: %w", err)
	}

	if err := tx.checkRoutingLoops(header); err != nil {
		return textproto.Header{}, nil, err
	}

	if tx.cfg.SubmissionPrepare {
		// The MsgMetadata is passed by pointer all the way down.
		if err := submissionPrepare(tx.log, tx.cfg.SubmissionDomain, tx.meta, &header); err != nil {
			return textproto.Header{}, nil, err
		}
	}

	// the header size check is done. The message size will be checked by go-smtp
	limitr.Enabled = false

	return header, bufr, nil
}

func (tx *deliveryTx) bufferBody(body io.Reader) (buffer.Buffer, error) {
	buf, err := tx.cfg.BufferFunc(body)
	if err != nil {
		return nil, fmt.Errorf("I/O error while writing buffer: %w", err)
	}

	return buf, nil
}

func (tx *deliveryTx) checkRoutingLoops(header textproto.Header) error {
	// RFC 5321 Section 6.3:
	// >Simple counting of the number of "Received:" header fields in a
	// >message has proven to be an effective, although rarely optimal,
	// >method of detecting loops in mail systems.
	receivedCount := header.FieldsByKey("Received").Len()
	if receivedCount > tx.cfg.MaxReceivedCount {
		return &exterrors.SMTPError{
			Code:         554,
			EnhancedCode: exterrors.EnhancedCode{5, 4, 6},
			Message:      fmt.Sprintf("Too many Received header fields (%d), possible forwarding loop", receivedCount),
		}
	}

	return nil
}
