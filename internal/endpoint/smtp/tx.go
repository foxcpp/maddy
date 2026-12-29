package smtp

import (
	"context"
	"io"

	"github.com/emersion/go-smtp"
	"github.com/foxcpp/maddy/framework/module"
	smtptx "github.com/foxcpp/maddy/internal/endpoint/smtp/tx"
)

func (s *Session) startDelivery(ctx context.Context, from string, opts *smtp.MailOptions) error {
	var err error
	connState := s.connState.DeepCopy()
	msgMeta := &module.MsgMetadata{
		Conn:     connState,
		SMTPOpts: *opts,
	}
	msgMeta.ID, err = module.GenerateMsgID()
	if err != nil {
		return err
	}

	log := s.log.Sublogger("tx")
	log.Fields = map[string]any{
		"msg_id": msgMeta.ID,
	}

	if s.connState.AuthUser != "" {
		s.log.Msg("incoming message",
			"src_host", msgMeta.Conn.Hostname,
			"src_ip", msgMeta.Conn.RemoteAddr.String(),
			"sender", from,
			"msg_id", msgMeta.ID,
			"username", s.connState.AuthUser,
		)
	} else {
		s.log.Msg("incoming message",
			"src_host", msgMeta.Conn.Hostname,
			"src_ip", msgMeta.Conn.RemoteAddr.String(),
			"sender", from,
			"msg_id", msgMeta.ID,
		)
	}

	msgMeta.OriginalFrom = from

	tx := smtptx.NewDelivery(&smtptx.DeliveryCfg{
		BufferFunc:        s.endp.buffer,
		MaxReceivedCount:  s.endp.maxReceived,
		SubmissionPrepare: s.endp.submission,
		MaxHeaderBytes:    s.endp.maxHeaderBytes,
		SubmissionDomain:  s.endp.serv.Domain,
	}, s.endp.pipeline, log, msgMeta)

	tx = smtptx.NewSMTPUTF8(tx)
	if s.endp.deferServerReject {
		tx = smtptx.NewDeferred(tx)
	}
	tx = smtptx.NewLimited(tx, s.endp.limits, connState)

	s.tx = smtptx.NewTrace(s.sessionCtx, tx)

	startedSMTPTransactions.WithLabelValues(s.endp.name).Inc()

	return nil
}

func (s *Session) Mail(from string, opts *smtp.MailOptions) error {
	if s.endp.authAlwaysRequired && s.connState.AuthUser == "" {
		return smtp.ErrAuthRequired
	}

	s.txLock.Lock()
	defer s.txLock.Unlock()

	if s.tx != nil {
		return &smtp.SMTPError{
			Code:         502,
			EnhancedCode: smtp.EnhancedCode{5, 5, 1},
			Message:      "Second MAIL FROM not allowed",
		}
	}

	if err := s.startDelivery(s.sessionCtx, from, opts); err != nil {
		return err
	}

	utf8 := opts != nil && opts.UTF8

	if err := s.tx.Mail(from, opts); err != nil {
		defer s.cleanSession()
		return s.endp.wrapErr(s.tx.ID(), !utf8, "MAIL", err)
	}

	s.smtpUtf8 = utf8

	return nil
}

func (s *Session) Rcpt(to string, opts *smtp.RcptOptions) error {
	s.txLock.Lock()
	defer s.txLock.Unlock()

	if s.tx == nil {
		return &smtp.SMTPError{
			Code:         502,
			EnhancedCode: smtp.EnhancedCode{5, 5, 1},
			Message:      "SMTP transaction not started",
		}
	}

	if err := s.tx.Rcpt(to, opts); err != nil {
		if s.loggedRcptErrors < s.endp.maxLoggedRcptErrors {
			s.log.Error("RCPT error", err, "rcpt", to, "msg_id", s.tx.ID())
			s.loggedRcptErrors++
			if s.loggedRcptErrors == s.endp.maxLoggedRcptErrors {
				s.log.Msg("too many RCPT errors, possible dictonary attack", "src_ip", s.connState.RemoteAddr, "msg_id", s.tx.ID())
			}
		}
		return s.endp.wrapErr(s.tx.ID(), !s.smtpUtf8, "RCPT", err)
	}
	s.endp.log.Msg("RCPT ok", "rcpt", to, "msg_id", s.tx.ID())
	return nil
}

func (s *Session) Data(r io.Reader) error {
	s.txLock.Lock()
	defer s.txLock.Unlock()

	if s.tx == nil {
		return &smtp.SMTPError{
			Code:         502,
			EnhancedCode: smtp.EnhancedCode{5, 5, 1},
			Message:      "SMTP transaction not started",
		}
	}

	if err := s.tx.Data(r); err != nil {
		return s.endp.wrapErr(s.tx.ID(), !s.smtpUtf8, "DATA", err)
	}

	s.log.Msg("accepted", "msg_id", s.tx.ID())

	s.cleanSession()

	return nil
}

type statusWrapper struct {
	sc smtp.StatusCollector
	s  *Session
}

func (sw statusWrapper) SetStatus(rcpt string, err error) {
	sw.sc.SetStatus(rcpt, sw.s.endp.wrapErr(sw.s.tx.ID(), !sw.s.smtpUtf8, "DATA", err))
}

func (s *Session) LMTPData(r io.Reader, sc smtp.StatusCollector) error {
	s.txLock.Lock()
	defer s.txLock.Unlock()

	if err := s.tx.LMTPData(r, statusWrapper{sc: sc, s: s}); err != nil {
		s.log.Error("DATA error", err, "msg_id", s.tx.ID())
		return s.endp.wrapErr(s.tx.ID(), !s.smtpUtf8, "DATA", err)
	}

	s.log.Msg("accepted", "msg_id", s.tx.ID())

	s.cleanSession()

	return nil
}
