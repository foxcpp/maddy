package msgpipeline

import (
	"bufio"
	"context"
	"net"
	"strings"
	"testing"

	"github.com/emersion/go-message/textproto"
	"github.com/emersion/go-smtp"
	"github.com/foxcpp/maddy/framework/buffer"
	"github.com/foxcpp/maddy/framework/module"
	"github.com/foxcpp/maddy/internal/testutils"
)

// TestReceivedHeaderReachesTarget verifies that the Received field generated
// by the first pipeline is visible to delivery targets on both the atomic
// (SMTP) and non-atomic (LMTP) paths.
func TestReceivedHeaderReachesTarget(t *testing.T) {
	for _, atomic := range []bool{true, false} {
		name := "atomic"
		if !atomic {
			name = "non-atomic"
		}
		t.Run(name, func(t *testing.T) {
			tgt := &testutils.Target{}
			p := &MsgPipeline{
				msgpipelineCfg: msgpipelineCfg{
					perSource: map[string]sourceBlock{},
					defaultSource: sourceBlock{
						perRcpt: map[string]*rcptBlock{},
						defaultRcpt: &rcptBlock{
							targets: []module.DeliveryTarget{tgt},
						},
					},
				},
				Hostname:      "maddy.test",
				FirstPipeline: true,
				Log:           testutils.Logger(t, "pipeline"),
			}

			hdr, err := textproto.ReadHeader(bufio.NewReader(strings.NewReader(
				"From: sender@example.org\r\nTo: rcpt@example.org\r\n\r\n")))
			if err != nil {
				t.Fatal(err)
			}
			body := buffer.MemoryBuffer{Slice: []byte("body\r\n")}
			msgMeta := &module.MsgMetadata{
				ID:           "test-id",
				OriginalFrom: "sender@example.org",
				Conn: &module.ConnState{
					Proto:      "ESMTP",
					Hostname:   "client.example.org",
					RemoteAddr: &net.TCPAddr{IP: net.ParseIP("192.0.2.1"), Port: 12345},
				},
			}

			delivery, err := p.StartDelivery(context.Background(), msgMeta, "sender@example.org")
			if err != nil {
				t.Fatal(err)
			}
			if err := delivery.AddRcpt(context.Background(), "rcpt@example.org", smtp.RcptOptions{}); err != nil {
				t.Fatal(err)
			}

			if atomic {
				if err := delivery.Body(context.Background(), hdr, body); err != nil {
					t.Fatal(err)
				}
			} else {
				delivery.(module.PartialDelivery).BodyNonAtomic(context.Background(), multipleErrs{}, hdr, body)
			}
			if err := delivery.Commit(context.Background()); err != nil {
				t.Fatal(err)
			}

			if len(tgt.Messages) != 1 {
				t.Fatalf("delivered %d messages, want 1", len(tgt.Messages))
			}
			var serialized strings.Builder
			if err := textproto.WriteHeader(&serialized, tgt.Messages[0].Header); err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(serialized.String(), "Received: from client.example.org (") {
				t.Errorf("serialized message has no matching Received field:\n%s", serialized.String())
			}
		})
	}
}
