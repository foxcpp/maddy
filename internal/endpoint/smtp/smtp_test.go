/*
Maddy Mail Server - Composable all-in-one email server.
Copyright © 2019-2020 Max Mazurov <fox.cpp@disroot.org>, Maddy Mail Server contributors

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

package smtp

import (
	"context"
	"errors"
	"flag"
	"math/rand"
	"net"
	"os"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/emersion/go-message/textproto"
	"github.com/emersion/go-sasl"
	"github.com/emersion/go-smtp"
	"github.com/foxcpp/go-mockdns"
	"github.com/foxcpp/maddy/framework/buffer"
	"github.com/foxcpp/maddy/framework/config"
	"github.com/foxcpp/maddy/framework/container"
	"github.com/foxcpp/maddy/framework/exterrors"
	"github.com/foxcpp/maddy/framework/module"
	"github.com/foxcpp/maddy/framework/module/modules"
	"github.com/foxcpp/maddy/internal/auth"
	"github.com/foxcpp/maddy/internal/msgpipeline"
	"github.com/foxcpp/maddy/internal/testutils"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var testPort string

const testMsg = "From: <sender@example.org>\r\n" +
	"Subject: Hello there!\r\n" +
	"\r\n" +
	"foobar\r\n"

func testEndpoint(t *testing.T, modName string, authMod module.PlainAuth, tgt module.DeliveryTarget, checks []module.Check, cfg []config.Node) *Endpoint {
	t.Helper()

	mod, err := New(container.New(), modName, []string{"tcp://127.0.0.1:" + testPort})
	if err != nil {
		t.Fatal(err)
	}
	endp := mod.(*Endpoint)

	endp.resolver = &mockdns.Resolver{
		Zones: map[string]mockdns.Zone{
			"mx.example.org.": {
				A: []string{"127.0.0.1"},
			},
			"1.0.0.127.in-addr.arpa.": {
				PTR: []string{"mx.example.org"},
			},
		},
	}
	endp.log = testutils.Logger(t, "smtp")

	cfg = append(cfg,
		config.Node{
			Name: "hostname",
			Args: []string{"mx.example.com"},
		},
		config.Node{
			Name: "tls",
			Args: []string{"off"},
		},
		config.Node{ // To make it succeed, pipeline is actually replaced below.
			Name: "deliver_to",
			Args: []string{"dummy"},
		},
	)

	if authMod != nil {
		cfg = append(cfg, config.Node{
			Name: "auth",
			Args: []string{"dummy"},
		})
	}

	err = endp.Configure(nil, config.NewMap(nil, config.Node{
		Children: cfg,
	}))
	if err != nil {
		t.Fatal(err)
	}

	endp.saslAuth = auth.SASLAuth{
		Log:   testutils.Logger(t, "smtp/saslauth"),
		Plain: []module.PlainAuth{authMod},
	}

	endp.pipeline = msgpipeline.Mock(tgt, checks)
	endp.pipeline.Hostname = "mx.example.com"
	endp.pipeline.Resolver = endp.resolver
	endp.pipeline.FirstPipeline = true
	endp.pipeline.Log = testutils.Logger(t, "smtp/pipeline")

	if err := endp.Start(); err != nil {
		t.Fatal(err)
	}

	return endp
}

func submitMsg(t *testing.T, cl *smtp.Client, from string, rcpts []string, msg string) error {
	return submitMsgOpts(t, cl, from, rcpts, nil, msg)
}

func submitMsgOpts(t *testing.T, cl *smtp.Client, from string, rcpts []string, opts *smtp.MailOptions, msg string) error {
	t.Helper()

	// Error for this one is ignored because it fails if EHLO was already sent
	// and submitMsg can happen multiple times.
	_ = cl.Hello("mx.example.org")
	if err := cl.Mail(from, opts); err != nil {
		return err
	}
	for _, rcpt := range rcpts {
		if err := cl.Rcpt(rcpt, &smtp.RcptOptions{}); err != nil {
			return err
		}
	}
	data, err := cl.Data()
	if err != nil {
		return err
	}
	if _, err := data.Write([]byte(msg)); err != nil {
		return err
	}

	return data.Close()
}

func TestSMTPDelivery(t *testing.T) {
	tgt := testutils.Target{}
	endp := testEndpoint(t, "smtp", nil, &tgt, nil, nil)
	defer func() {
		assert.NoError(t, endp.Stop())
	}()

	cl, err := smtp.Dial("127.0.0.1:" + testPort)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		assert.NoError(t, cl.Close())
	}()

	err = submitMsg(t, cl, "sender@example.org", []string{"rcpt1@example.com", "rcpt2@example.com"}, testMsg)
	if err != nil {
		t.Fatal(err)
	}

	if len(tgt.Messages) != 1 {
		t.Fatal("Expected a message, got", len(tgt.Messages))
	}
	msg := tgt.Messages[0]
	msgID := testutils.CheckMsgID(t, &msg, "sender@example.org", []string{"rcpt1@example.com", "rcpt2@example.com"}, "")

	receivedPrefix := `from mx.example.org (mx.example.org [127.0.0.1]) by mx.example.com (envelope-sender <sender@example.org>) with ESMTP id ` + msgID

	if !strings.HasPrefix(msg.Header.Get("Received"), receivedPrefix) {
		t.Error("Wrong Received contents:", msg.Header.Get("Received"))
	}

	if msg.MsgMeta.Conn.Proto != "ESMTP" {
		t.Error("Wrong SrcProto:", msg.MsgMeta.Conn.Proto)
	}

	rdnsName, _ := msg.MsgMeta.Conn.RDNSName.Get()
	if rdnsName, _ := rdnsName.(string); rdnsName != "mx.example.org" {
		t.Error("Wrong rDNS name:", rdnsName)
	}
}

func TestSMTPDelivery_rDNSLookupDisabled(t *testing.T) {
	tgt := testutils.Target{}
	endp := testEndpoint(t, "smtp", nil, &tgt, nil, []config.Node{
		{Name: "rdns_lookup", Args: []string{"no"}},
	})
	defer func() {
		assert.NoError(t, endp.Stop())
	}()

	cl, err := smtp.Dial("127.0.0.1:" + testPort)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		assert.NoError(t, cl.Close())
	}()

	err = submitMsg(t, cl, "sender@example.org", []string{"rcpt1@example.com"}, testMsg)
	if err != nil {
		t.Fatal(err)
	}

	if len(tgt.Messages) != 1 {
		t.Fatal("Expected a message, got", len(tgt.Messages))
	}
	if tgt.Messages[0].MsgMeta.Conn.RDNSName != nil {
		t.Error("rDNS lookup was performed")
	}
}

func TestSMTPDelivery_rDNSError(t *testing.T) {
	tgt := testutils.Target{}
	endp := testEndpoint(t, "smtp", nil, &tgt, nil, nil)
	defer func() {
		assert.NoError(t, endp.Stop())
	}()

	endp.resolver.(*mockdns.Resolver).Zones["1.0.0.127.in-addr.arpa."] = mockdns.Zone{
		Err: &net.DNSError{
			Name:       "1.0.0.127.in-addr.arpa.",
			Server:     "127.0.0.1:53",
			Err:        "bad",
			IsNotFound: false,
		},
	}

	cl, err := smtp.Dial("127.0.0.1:" + testPort)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		assert.NoError(t, cl.Close())
	}()

	err = submitMsg(t, cl, "sender@example.org", []string{"rcpt1@example.com", "rcpt2@example.com"}, testMsg)
	if err != nil {
		t.Fatal(err)
	}

	if len(tgt.Messages) != 1 {
		t.Fatal("Expected a message, got", len(tgt.Messages))
	}
	msg := tgt.Messages[0]
	testutils.CheckMsgID(t, &msg, "sender@example.org", []string{"rcpt1@example.com", "rcpt2@example.com"}, "")

	rdnsName, err := msg.MsgMeta.Conn.RDNSName.Get()
	if rdnsName != nil || err == nil {
		t.Errorf("Wrong rDNS result: %#+v (%v)", rdnsName, err)
	}
}

func TestSMTPDelivery_EarlyCheck_Fail(t *testing.T) {
	tgt := testutils.Target{}
	endp := testEndpoint(t, "smtp", nil, &tgt, []module.Check{
		&testutils.Check{
			EarlyErr: &exterrors.SMTPError{
				Code:    523,
				Message: "Hey",
			},
		},
	}, nil)
	defer func() {
		assert.NoError(t, endp.Stop())
	}()

	cl, err := smtp.Dial("127.0.0.1:" + testPort)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		assert.NoError(t, cl.Close())
	}()

	err = cl.Mail("sender@example.org", nil)
	if err == nil {
		t.Fatal("Expected an error, got none")
	}

	smtpErr, ok := err.(*smtp.SMTPError)
	if !ok {
		t.Fatal("Non-SMTPError returned")
	}

	if smtpErr.Code != 523 {
		t.Fatal("Wrong SMTP code:", smtpErr.Code)
	}
	if smtpErr.Message != "Hey" {
		t.Fatal("Wrong SMTP message:", smtpErr.Message)
	}
}

func TestSMTPDeliver_CheckError(t *testing.T) {
	tgt := testutils.Target{}
	endp := testEndpoint(t, "smtp", nil, &tgt, []module.Check{
		&testutils.Check{
			ConnRes: module.CheckResult{
				Reason: &exterrors.SMTPError{
					Code:    523,
					Message: "Hey",
				},
				Reject: true,
			},
		},
	}, nil)
	endp.deferServerReject = false
	defer func() {
		assert.NoError(t, endp.Stop())
	}()

	cl, err := smtp.Dial("127.0.0.1:" + testPort)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		assert.NoError(t, cl.Close())
	}()

	err = cl.Mail("sender@example.org", nil)
	if err == nil {
		t.Fatal("Expected an error, got none")
	}
	smtpErr, ok := err.(*smtp.SMTPError)
	if !ok {
		t.Fatal("Non-SMTPError returned")
	}

	if smtpErr.Code != 523 {
		t.Fatal("Wrong SMTP code:", smtpErr.Code)
	}
	if !strings.HasPrefix(smtpErr.Message, "Hey") {
		t.Fatal("Wrong SMTP message:", smtpErr.Message)
	}
}

func TestSMTPDeliver_CheckError_Deferred(t *testing.T) {
	tgt := testutils.Target{}
	endp := testEndpoint(t, "smtp", nil, &tgt, []module.Check{
		&testutils.Check{
			ConnRes: module.CheckResult{
				Reason: &exterrors.SMTPError{
					Code:    523,
					Message: "Hey",
				},
				Reject: true,
			},
		},
	}, nil)
	endp.deferServerReject = true
	defer func() {
		assert.NoError(t, endp.Stop())
	}()

	cl, err := smtp.Dial("127.0.0.1:" + testPort)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		assert.NoError(t, cl.Close())
	}()

	err = cl.Mail("sender@example.org", nil)
	if err != nil {
		t.Fatal(err)
	}

	checkErr := func(err error) {
		if err == nil {
			t.Fatal("Expected an error, got none")
		}
		smtpErr, ok := err.(*smtp.SMTPError)
		if !ok {
			t.Error("Non-SMTPError returned")
			return
		}

		if smtpErr.Code != 523 {
			t.Error("Wrong SMTP code:", smtpErr.Code)
		}
		if !strings.HasPrefix(smtpErr.Message, "Hey") {
			t.Error("Wrong SMTP message:", smtpErr.Message)
		}
	}

	checkErr(cl.Rcpt("test1@example.org", &smtp.RcptOptions{}))
	checkErr(cl.Rcpt("test1@example.org", &smtp.RcptOptions{}))
	checkErr(cl.Rcpt("test2@example.org", &smtp.RcptOptions{}))
}

func TestSMTPDelivery_Multi(t *testing.T) {
	tgt := testutils.Target{}
	endp := testEndpoint(t, "smtp", nil, &tgt, nil, nil)
	defer func() {
		assert.NoError(t, endp.Stop())
	}()

	cl, err := smtp.Dial("127.0.0.1:" + testPort)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		assert.NoError(t, cl.Close())
	}()

	err = submitMsg(t, cl, "sender1@example.org", []string{"rcpt1@example.com", "rcpt2@example.com"}, testMsg)
	if err != nil {
		t.Fatal(err)
	}
	err = submitMsg(t, cl, "sender2@example.org", []string{"rcpt3@example.com", "rcpt4@example.com"}, testMsg)
	if err != nil {
		t.Fatal(err)
	}

	if len(tgt.Messages) != 2 {
		t.Fatal("Expected two messages, got", len(tgt.Messages))
	}
	msg := tgt.Messages[0]
	msgID := testutils.CheckMsgID(t, &msg, "sender1@example.org", []string{"rcpt1@example.com", "rcpt2@example.com"}, "")
	receivedPrefix := `from mx.example.org (mx.example.org [127.0.0.1]) by mx.example.com (envelope-sender <sender1@example.org>) with ESMTP id ` + msgID
	if !strings.HasPrefix(msg.Header.Get("Received"), receivedPrefix) {
		t.Error("Wrong Received contents:", msg.Header.Get("Received"))
	}

	msg = tgt.Messages[1]
	msgID = testutils.CheckMsgID(t, &msg, "sender2@example.org", []string{"rcpt3@example.com", "rcpt4@example.com"}, "")
	receivedPrefix = `from mx.example.org (mx.example.org [127.0.0.1]) by mx.example.com (envelope-sender <sender2@example.org>) with ESMTP id ` + msgID
	if !strings.HasPrefix(msg.Header.Get("Received"), receivedPrefix) {
		t.Error("Wrong Received contents:", msg.Header.Get("Received"))
	}
}

func TestSMTPDelivery_AbortData(t *testing.T) {
	tgt := testutils.Target{}
	endp := testEndpoint(t, "smtp", nil, &tgt, nil, nil)
	defer func() {
		assert.NoError(t, endp.Stop())
	}()

	cl, err := smtp.Dial("127.0.0.1:" + testPort)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		_ = cl.Close()
	}()

	if err := cl.Hello("mx.example.org"); err != nil {
		t.Fatal(err)
	}
	if err := cl.Mail("sender@example.org", nil); err != nil {
		t.Fatal(err)
	}
	if err := cl.Rcpt("test@example.com", &smtp.RcptOptions{}); err != nil {
		t.Fatal(err)
	}
	data, err := cl.Data()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := data.Write([]byte(testMsg)); err != nil {
		t.Fatal(err)
	}

	// Then.. Suddenly, close the connection without sending the final dot.
	require.NoError(t, cl.Close())

	time.Sleep(250 * time.Millisecond)

	if len(tgt.Messages) != 0 {
		t.Fatal("Expected no messages, got", len(tgt.Messages))
	}
}

func TestSMTPDelivery_EmptyMessage(t *testing.T) {
	tgt := testutils.Target{}
	endp := testEndpoint(t, "smtp", nil, &tgt, nil, nil)
	defer func() {
		assert.NoError(t, endp.Stop())
	}()

	cl, err := smtp.Dial("127.0.0.1:" + testPort)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		assert.NoError(t, cl.Close())
	}()

	if err := cl.Hello("mx.example.org"); err != nil {
		t.Fatal(err)
	}
	if err := cl.Mail("sender@example.org", nil); err != nil {
		t.Fatal(err)
	}
	if err := cl.Rcpt("test@example.com", &smtp.RcptOptions{}); err != nil {
		t.Fatal(err)
	}
	data, err := cl.Data()
	if err != nil {
		t.Fatal(err)
	}
	if err := data.Close(); err != nil {
		t.Fatal(err)
	}

	time.Sleep(250 * time.Millisecond)

	if len(tgt.Messages) != 1 {
		t.Fatal("Expected 1 message, got", len(tgt.Messages))
	}
	msg := tgt.Messages[0]
	if len(msg.Body) != 0 {
		t.Fatal("Expected an empty body, got", len(msg.Body))
	}
}

func TestSMTPDelivery_AbortLogout(t *testing.T) {
	tgt := testutils.Target{}
	endp := testEndpoint(t, "smtp", nil, &tgt, nil, nil)
	defer func() {
		assert.NoError(t, endp.Stop())
	}()

	cl, err := smtp.Dial("127.0.0.1:" + testPort)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		_ = cl.Close()
	}()

	if err := cl.Hello("mx.example.org"); err != nil {
		t.Fatal(err)
	}
	if err := cl.Mail("sender@example.org", nil); err != nil {
		t.Fatal(err)
	}
	if err := cl.Rcpt("test@example.com", &smtp.RcptOptions{}); err != nil {
		t.Fatal(err)
	}

	// Then.. Suddenly, close the connection.
	require.NoError(t, cl.Close())

	time.Sleep(250 * time.Millisecond)

	if len(tgt.Messages) != 0 {
		t.Fatal("Expected no messages, got", len(tgt.Messages))
	}
}

func TestSMTPDelivery_Reset(t *testing.T) {
	tgt := testutils.Target{}
	endp := testEndpoint(t, "smtp", nil, &tgt, nil, nil)
	defer func() {
		assert.NoError(t, endp.Stop())
	}()

	cl, err := smtp.Dial("127.0.0.1:" + testPort)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		assert.NoError(t, cl.Close())
	}()

	if err := cl.Mail("from-garbage@example.org", nil); err != nil {
		t.Fatal(err)
	}
	if err := cl.Rcpt("to-garbage@example.org", &smtp.RcptOptions{}); err != nil {
		t.Fatal(err)
	}
	if err := cl.Reset(); err != nil {
		t.Fatal(err)
	}

	// then submit the message as if nothing happened.

	err = submitMsg(t, cl, "sender@example.org", []string{"rcpt1@example.com", "rcpt2@example.com"}, testMsg)
	if err != nil {
		t.Fatal(err)
	}

	if len(tgt.Messages) != 1 {
		t.Fatal("Expected a message, got", len(tgt.Messages))
	}
	msg := tgt.Messages[0]
	testutils.CheckMsgID(t, &msg, "sender@example.org", []string{"rcpt1@example.com", "rcpt2@example.com"}, "")
}

func TestSMTPDelivery_NestedMail(t *testing.T) {
	for _, tc := range []struct {
		name     string
		deferred bool
		from     string
		rcpt     bool
	}{
		{name: "deferred", deferred: true, from: "sender@example.org"},
		{name: "deferred, null reverse-path", deferred: true, from: ""},
		{name: "deferred, after RCPT", deferred: true, from: "sender@example.org", rcpt: true},
		{name: "not deferred", from: "sender@example.org"},
		{name: "not deferred, null reverse-path", from: ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tgt := testutils.Target{}
			endp := testEndpoint(t, "smtp", nil, &tgt, nil, nil)
			endp.deferServerReject = tc.deferred
			defer func() {
				assert.NoError(t, endp.Stop())
			}()

			cl, err := smtp.Dial("127.0.0.1:" + testPort)
			require.NoError(t, err)
			defer func() {
				assert.NoError(t, cl.Close())
			}()

			require.NoError(t, cl.Mail(tc.from, nil))
			rcpts := []string{"rcpt@example.com"}
			if tc.rcpt {
				require.NoError(t, cl.Rcpt("first@example.com", &smtp.RcptOptions{}))
				rcpts = []string{"first@example.com", "rcpt@example.com"}
			}

			var smtpErr *smtp.SMTPError
			require.ErrorAs(t, cl.Mail("other@example.org", nil), &smtpErr)
			assert.Equal(t, 503, smtpErr.Code)
			assert.Equal(t, smtp.EnhancedCode{5, 5, 1}, smtpErr.EnhancedCode)

			// The rejected command must not affect the open transaction.
			require.NoError(t, cl.Rcpt("rcpt@example.com", &smtp.RcptOptions{}))
			wc, err := cl.Data()
			require.NoError(t, err)
			_, err = wc.Write([]byte(testMsg))
			require.NoError(t, err)
			require.NoError(t, wc.Close())

			require.Len(t, tgt.Messages, 1)
			testutils.CheckMsgID(t, &tgt.Messages[0], tc.from, rcpts, "")

			// And the next one can be started as usual.
			require.NoError(t, submitMsg(t, cl, "other@example.org", []string{"rcpt@example.com"}, testMsg))
			require.Len(t, tgt.Messages, 2)
		})
	}
}

func TestSMTPDelivery_ResetBeforeRcpt(t *testing.T) {
	tgt := testutils.Target{}
	endp := testEndpoint(t, "smtp", nil, &tgt, nil, nil)
	endp.deferServerReject = true
	defer func() {
		assert.NoError(t, endp.Stop())
	}()

	cl, err := smtp.Dial("127.0.0.1:" + testPort)
	require.NoError(t, err)
	defer func() {
		assert.NoError(t, cl.Close())
	}()

	require.NoError(t, cl.Mail("from-garbage@example.org", nil))
	require.NoError(t, cl.Reset())

	require.NoError(t, submitMsg(t, cl, "sender@example.org", []string{"rcpt@example.com"}, testMsg))
	require.Len(t, tgt.Messages, 1)
	testutils.CheckMsgID(t, &tgt.Messages[0], "sender@example.org", []string{"rcpt@example.com"}, "")
}

func TestSMTPDelivery_ResetAfterDeferredError(t *testing.T) {
	tgt := testutils.Target{}
	endp := testEndpoint(t, "smtp", nil, &tgt, nil, nil)
	endp.deferServerReject = true
	defer func() {
		assert.NoError(t, endp.Stop())
	}()

	cl, err := smtp.Dial("127.0.0.1:" + testPort)
	require.NoError(t, err)
	defer func() {
		assert.NoError(t, cl.Close())
	}()

	// Rejected on RCPT since SMTPUTF8 is not used.
	require.NoError(t, cl.Mail("тест@example.org", nil))
	require.Error(t, cl.Rcpt("rcpt@example.com", &smtp.RcptOptions{}))
	require.NoError(t, cl.Reset())

	require.NoError(t, submitMsg(t, cl, "sender@example.org", []string{"rcpt@example.com"}, testMsg))
	require.Len(t, tgt.Messages, 1)
	testutils.CheckMsgID(t, &tgt.Messages[0], "sender@example.org", []string{"rcpt@example.com"}, "")
}

func TestSMTPMessageConnStateIsSnapshot(t *testing.T) {
	tgt := testutils.Target{}
	endp := testEndpoint(t, "smtp", nil, &tgt, nil, nil)
	defer func() {
		assert.NoError(t, endp.Stop())
	}()

	s := endp.newSession(nil)
	s.connState.Hostname = "client-one.example.org"
	s.connState.RemoteAddr = &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1)}
	mod := &modules.Dummy{}
	s.connState.ModData.Set(mod, true, "first")
	defer func() {
		if s.delivery != nil {
			s.Reset()
		}
	}()

	_, err := s.startDelivery(context.Background(), "sender@example.org", smtp.MailOptions{})
	require.NoError(t, err)
	firstMeta := s.msgMeta
	require.NotSame(t, &s.connState, firstMeta.Conn)
	assert.Equal(t, "first", firstMeta.Conn.ModData.Get(mod, true))

	s.connState.Hostname = "client-two.example.org"
	s.connState.ModData.Set(mod, true, "second")
	assert.Equal(t, "client-one.example.org", firstMeta.Conn.Hostname)
	assert.Equal(t, "first", firstMeta.Conn.ModData.Get(mod, true))

	s.Reset()
	_, err = s.startDelivery(context.Background(), "sender@example.org", smtp.MailOptions{})
	require.NoError(t, err)
	secondMeta := s.msgMeta
	require.NotSame(t, firstMeta.Conn, secondMeta.Conn)
	assert.Equal(t, "client-two.example.org", secondMeta.Conn.Hostname)
	assert.Equal(t, "second", secondMeta.Conn.ModData.Get(mod, true))
}

func TestSMTPDelivery_SubmissionAuthRequire(t *testing.T) {
	tgt := testutils.Target{}
	endp := testEndpoint(t, "submission", &modules.Dummy{}, &tgt, nil, nil)
	defer func() {
		assert.NoError(t, endp.Stop())
	}()

	cl, err := smtp.Dial("127.0.0.1:" + testPort)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		assert.NoError(t, cl.Close())
	}()

	if err := cl.Mail("from-garbage@example.org", nil); err == nil {
		t.Fatal("Expected an error, got none")
	}
}

func TestSMTPDelivery_SubmissionAuthOK(t *testing.T) {
	tgt := testutils.Target{}
	endp := testEndpoint(t, "submission", &modules.Dummy{}, &tgt, nil, nil)
	defer func() {
		assert.NoError(t, endp.Stop())
	}()

	cl, err := smtp.Dial("127.0.0.1:" + testPort)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		assert.NoError(t, cl.Close())
	}()

	if err := cl.Auth(sasl.NewPlainClient("", "user", "password")); err != nil {
		t.Fatal(err)
	}

	if err := submitMsg(t, cl, "sender@example.org", []string{"rcpt@example.org"}, testMsg); err != nil {
		t.Fatal(err)
	}

	if len(tgt.Messages) != 1 {
		t.Fatal("Expected a message, got", len(tgt.Messages))
	}
	msg := tgt.Messages[0]
	msgID := testutils.CheckMsgID(t, &msg, "sender@example.org", []string{"rcpt@example.org"}, "")

	if msg.MsgMeta.Conn.AuthUser != "user" {
		t.Error("Wrong AuthUser:", msg.MsgMeta.Conn.AuthUser)
	}
	if msg.MsgMeta.Conn.AuthPassword != "password" {
		t.Error("Wrong AuthPassword:", msg.MsgMeta.Conn.AuthPassword)
	}

	receivedPrefix := `by mx.example.com (envelope-sender <sender@example.org>) with ESMTP id ` + msgID
	if !strings.HasPrefix(msg.Header.Get("Received"), receivedPrefix) {
		t.Error("Wrong Received contents:", msg.Header.Get("Received"))
	}

	if msg.Header.Get("Message-ID") == "" {
		t.Error("No submissionPrepare run")
	}
}

func TestSMTPDelivery_SubmissionConfiguredLargeMessageSize(t *testing.T) {
	tgt := testutils.Target{}
	endp := testEndpoint(t, "submission", &modules.Dummy{}, &tgt, nil, []config.Node{
		{Name: "max_message_size", Args: []string{"50M"}},
	})
	defer func() {
		assert.NoError(t, endp.Stop())
	}()

	cl, err := smtp.Dial("127.0.0.1:" + testPort)
	require.NoError(t, err)
	defer func() {
		assert.NoError(t, cl.Close())
	}()
	gotSize, sizeParam := cl.Extension("SIZE")
	require.True(t, gotSize, "server did not advertise the SIZE extension")
	assert.Equal(t, "52428800", sizeParam)
	require.NoError(t, cl.Auth(sasl.NewPlainClient("", "user", "password")))

	// An attachment around 30 MiB is sent as roughly 40 MiB of base64 data.
	// Use short lines so the test exercises the message-size limit, not the
	// independent SMTP line-length limit.
	line := strings.Repeat("x", 3998) + "\r\n"
	msg := testMsg + strings.Repeat(line, (40*1024*1024)/len(line))
	require.NoError(t, submitMsg(t, cl, "sender@example.org", []string{"rcpt@example.org"}, msg))
	require.Len(t, tgt.Messages, 1)
}

func TestSMTPDelivery_MaxMessageSizeError(t *testing.T) {
	tgt := testutils.Target{}
	endp := testEndpoint(t, "smtp", nil, &tgt, nil, []config.Node{
		{Name: "max_message_size", Args: []string{"128b"}},
	})
	defer func() {
		assert.NoError(t, endp.Stop())
	}()

	cl, err := smtp.Dial("127.0.0.1:" + testPort)
	require.NoError(t, err)
	defer func() {
		assert.NoError(t, cl.Close())
	}()

	err = submitMsg(t, cl, "sender@example.org", []string{"rcpt@example.org"}, testMsg+strings.Repeat("x", 128))
	require.Error(t, err)

	smtpErr, ok := err.(*smtp.SMTPError)
	require.True(t, ok, "expected an SMTP error, got %T: %v", err, err)
	assert.Equal(t, 552, smtpErr.Code)
	assert.True(t, strings.HasPrefix(smtpErr.Message, "Maximum message size exceeded"), smtpErr.Message)
}

func TestMain(m *testing.M) {
	remoteSmtpPort := flag.String("test.smtpport", "random", "(maddy) SMTP port to use for connections in tests")
	flag.Parse()

	if *remoteSmtpPort == "random" {
		*remoteSmtpPort = strconv.Itoa(rand.Intn(65536-10000) + 10000)
	}

	testPort = *remoteSmtpPort
	os.Exit(m.Run())
}

type stagedFailureTarget struct {
	hasUncleanData atomic.Bool
	stage          string
}

func (tgt *stagedFailureTarget) StartDelivery(_ context.Context, _ *module.MsgMetadata, _ string) (module.Delivery, error) {
	return &stagedFailureDelivery{target: tgt}, nil
}

type stagedFailureDelivery struct{ target *stagedFailureTarget }

func (d *stagedFailureDelivery) AddRcpt(context.Context, string, smtp.RcptOptions) error { return nil }
func (d *stagedFailureDelivery) Body(_ context.Context, _ textproto.Header, _ buffer.Buffer) error {
	d.target.hasUncleanData.Store(true)
	if d.target.stage == "body" {
		return errors.New("body failed")
	}
	return nil
}
func (d *stagedFailureDelivery) Commit(context.Context) error {
	if d.target.stage == "commit" {
		return errors.New("commit failed")
	}
	return nil
}
func (d *stagedFailureDelivery) Abort(context.Context) error {
	d.target.hasUncleanData.Store(false)
	return nil
}

func TestSMTPFailedDeliveryCleansStagedData(t *testing.T) {
	for _, stage := range []string{"body", "commit"} {
		t.Run(stage, func(t *testing.T) {
			tgt := &stagedFailureTarget{stage: stage}
			endp := testEndpoint(t, "smtp", nil, tgt, nil, nil)
			defer func() { assert.NoError(t, endp.Stop()) }()
			cl, err := smtp.Dial("127.0.0.1:" + testPort)
			if err != nil {
				t.Fatal(err)
			}
			defer func() { assert.NoError(t, cl.Close()) }()
			if err := submitMsg(t, cl, "sender@example.org", []string{"rcpt@example.com"}, testMsg); err == nil {
				t.Fatal("expected delivery to fail")
			}
			// go-smtp resets the transaction after writing the DATA reply.
			// A subsequent command ensures that reset has completed.
			if err := cl.Noop(); err != nil {
				t.Fatal(err)
			}
			if tgt.hasUncleanData.Load() {
				t.Fatalf("unclean data still exists after failure: %v", err)
			}
		})
	}
}

func TestSMTPFailedDataRemainsPendingUntilReset(t *testing.T) {
	tgt := &stagedFailureTarget{stage: "body"}
	endp := testEndpoint(t, "smtp", nil, tgt, nil, nil)
	defer func() { assert.NoError(t, endp.Stop()) }()
	endp.pipeline.FirstPipeline = false
	s := endp.newSession(nil)
	s.connState.RemoteAddr = &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1)}
	if err := s.Mail("sender@example.org", &smtp.MailOptions{}); err != nil {
		t.Fatal(err)
	}
	if err := s.Rcpt("rcpt@example.com", &smtp.RcptOptions{}); err != nil {
		t.Fatal(err)
	}
	if err := s.Data(strings.NewReader(testMsg)); err == nil {
		t.Fatal("expected DATA failure")
	}
	if !tgt.hasUncleanData.Load() {
		t.Fatal("failed DATA cleaned up before Reset")
	}
	s.Reset()
	if tgt.hasUncleanData.Load() {
		t.Fatal("Reset did not abort the failed delivery")
	}
}

func TestLMTPFailedDeliveryCleansStagedData(t *testing.T) {
	tgt := &stagedFailureTarget{stage: "commit"}
	endp := testEndpoint(t, "lmtp", nil, tgt, nil, nil)
	defer func() { assert.NoError(t, endp.Stop()) }()
	conn, err := net.Dial("tcp", "127.0.0.1:"+testPort)
	if err != nil {
		t.Fatal(err)
	}
	cl := smtp.NewClientLMTP(conn)
	defer func() { assert.NoError(t, cl.Close()) }()
	if err := cl.Mail("sender@example.org", nil); err != nil {
		t.Fatal(err)
	}
	if err := cl.Rcpt("rcpt@example.com", nil); err != nil {
		t.Fatal(err)
	}
	w, err := cl.Data()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.Write([]byte(testMsg)); err != nil {
		t.Fatal(err)
	}
	if err := w.Close(); err == nil {
		t.Fatal("expected DATA failure")
	}
	if err := cl.Noop(); err != nil {
		t.Fatal(err)
	}
	if tgt.hasUncleanData.Load() {
		t.Fatal("LMTP reset did not clean staged data")
	}
}

func TestSMTPResetDoesNotAbortCommittedDelivery(t *testing.T) {
	tgt := &stagedFailureTarget{}
	endp := testEndpoint(t, "smtp", nil, tgt, nil, nil)
	defer func() { assert.NoError(t, endp.Stop()) }()
	cl, err := smtp.Dial("127.0.0.1:" + testPort)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { assert.NoError(t, cl.Close()) }()
	if err := submitMsg(t, cl, "sender@example.org", []string{"rcpt@example.com"}, testMsg); err != nil {
		t.Fatal(err)
	}
	if err := cl.Noop(); err != nil {
		t.Fatal(err)
	}
	if !tgt.hasUncleanData.Load() {
		t.Fatal("Reset aborted the committed delivery")
	}
}
