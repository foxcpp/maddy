package msgpipeline

import (
	"bufio"
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/emersion/go-message/textproto"
	"github.com/emersion/go-msgauth/authres"
	"github.com/emersion/go-smtp"
	"github.com/foxcpp/go-mockdns"
	"github.com/foxcpp/maddy/framework/buffer"
	"github.com/foxcpp/maddy/framework/module"
	"github.com/foxcpp/maddy/internal/testutils"
)

// countingTarget records what actually reaches a delivery target: bodies,
// commits and aborts. The testutils.Target records a message on Commit even if
// no body was ever handed over, which is not what a real target sees.
type countingTarget struct {
	bodies  int
	commits int
	aborts  int
}

func (c *countingTarget) StartDelivery(ctx context.Context, msgMeta *module.MsgMetadata, mailFrom string) (module.Delivery, error) {
	return &countingDelivery{c}, nil
}

type countingDelivery struct {
	c *countingTarget
}

func (d *countingDelivery) AddRcpt(ctx context.Context, rcpt string, opts smtp.RcptOptions) error {
	return nil
}

func (d *countingDelivery) Body(ctx context.Context, header textproto.Header, body buffer.Buffer) error {
	d.c.bodies++
	return nil
}

func (d *countingDelivery) BodyNonAtomic(ctx context.Context, sc module.StatusCollector, header textproto.Header, body buffer.Buffer) {
	d.c.bodies++
}

func (d *countingDelivery) Abort(ctx context.Context) error {
	d.c.aborts++
	return nil
}

func (d *countingDelivery) Commit(ctx context.Context) error {
	d.c.commits++
	return nil
}

func newPipelineForTest(t *testing.T, globalChecks []module.Check, rcptChecks []module.Check, target *testutils.Target) *MsgPipeline {
	t.Helper()
	return &MsgPipeline{
		msgpipelineCfg: msgpipelineCfg{
			globalChecks: globalChecks,
			perSource:    map[string]sourceBlock{},
			defaultSource: sourceBlock{
				perRcpt: map[string]*rcptBlock{},
				defaultRcpt: &rcptBlock{
					checks:  rcptChecks,
					targets: []module.DeliveryTarget{target},
				},
			},
		},
		Log: testutils.Logger(t, "msgpipeline"),
	}
}

// doNonAtomic drives one message through the non-atomic (LMTP) delivery path
// with a caller supplied header, and collects per-recipient statuses.
func doNonAtomic(t *testing.T, p module.DeliveryTarget, from string, to []string, hdr string, c module.StatusCollector) {
	t.Helper()

	hdrParsed, err := textproto.ReadHeader(bufio.NewReader(strings.NewReader(hdr)))
	if err != nil {
		t.Fatal(err)
	}
	body := buffer.MemoryBuffer{Slice: []byte("foobar\r\n")}
	msgMeta := module.MsgMetadata{
		DontTraceSender: true,
		ID:              "test-message-id",
		OriginalFrom:    from,
	}

	delivery, err := p.StartDelivery(context.Background(), &msgMeta, from)
	if err != nil {
		t.Fatalf("StartDelivery: %v", err)
	}
	for _, rcpt := range to {
		if err := delivery.AddRcpt(context.Background(), rcpt, smtp.RcptOptions{}); err != nil {
			t.Fatalf("AddRcpt %s: %v", rcpt, err)
		}
	}
	delivery.(module.PartialDelivery).BodyNonAtomic(context.Background(), c, hdrParsed, body)
	if err := delivery.Commit(context.Background()); err != nil {
		t.Logf("Commit: %v", err)
	}
}

// TestLMTPPathRunsRcptChecks checks whether per-recipient check groups run on
// the LMTP (non-atomic) delivery path the same way they do on the SMTP path.
func TestLMTPPathRunsRcptChecks(t *testing.T) {
	target := &testutils.Target{}
	rcptCheck := &testutils.Check{}
	d := newPipelineForTest(t, nil, []module.Check{rcptCheck}, target)

	testutils.DoTestDelivery(t, d, "sender@example.org", []string{"rcpt@example.org"})
	atomicCalls := rcptCheck.BodyCalls
	if atomicCalls != 1 {
		t.Fatalf("atomic path: per-recipient check body calls = %d, want 1", atomicCalls)
	}

	target.Messages = nil
	c := multipleErrs{}
	testutils.DoTestDeliveryNonAtomic(t, c, d, "sender@example.org", []string{"rcpt@example.org"})

	if len(target.Messages) != 1 {
		t.Fatalf("non-atomic path delivered %d messages, want 1", len(target.Messages))
	}
	if rcptCheck.BodyCalls != atomicCalls {
		t.Logf("per-recipient check DID run on the LMTP path (calls %d -> %d)", atomicCalls, rcptCheck.BodyCalls)
	} else {
		t.Errorf("per-recipient check body calls still %d after LMTP delivery: the check did not run", rcptCheck.BodyCalls)
	}
}

// TestLMTPPathAppliesQuarantine checks whether a quarantine decision made by a
// check reaches the delivered message on the LMTP path.
func TestLMTPPathAppliesQuarantine(t *testing.T) {
	target := &testutils.Target{}
	globalCheck := &testutils.Check{
		BodyRes: module.CheckResult{
			Quarantine: true,
			Reason:     errors.New("looks like spam"),
		},
	}
	d := newPipelineForTest(t, []module.Check{globalCheck}, nil, target)

	testutils.DoTestDelivery(t, d, "sender@example.org", []string{"rcpt@example.org"})
	if len(target.Messages) != 1 {
		t.Fatalf("atomic path delivered %d messages, want 1", len(target.Messages))
	}
	if !target.Messages[0].MsgMeta.Quarantine {
		t.Fatalf("atomic path: quarantine flag not set on the message")
	}

	target.Messages = nil
	c := multipleErrs{}
	testutils.DoTestDeliveryNonAtomic(t, c, d, "sender@example.org", []string{"rcpt@example.org"})

	if len(target.Messages) != 1 {
		t.Fatalf("non-atomic path delivered %d messages, want 1", len(target.Messages))
	}
	if !target.Messages[0].MsgMeta.Quarantine {
		t.Errorf("non-atomic path: quarantine flag NOT set on the message, atomic path set it")
	}
}

// TestLMTPPathDMARCReject checks whether a DMARC p=reject policy is enforced on
// the LMTP path the way it is on the SMTP path.
func TestLMTPPathDMARCReject(t *testing.T) {
	tgt := &countingTarget{}
	p := &MsgPipeline{
		msgpipelineCfg: msgpipelineCfg{
			globalChecks: []module.Check{
				&testutils.Check{
					BodyRes: module.CheckResult{
						AuthResult: []authres.Result{
							&authres.DKIMResult{Value: authres.ResultPass, Domain: "example.org"},
							&authres.SPFResult{Value: authres.ResultNone, From: "example.org", Helo: "mx.example.org"},
						},
					},
				},
			},
			perSource: map[string]sourceBlock{},
			defaultSource: sourceBlock{
				perRcpt: map[string]*rcptBlock{},
				defaultRcpt: &rcptBlock{
					targets: []module.DeliveryTarget{tgt},
				},
			},
			doDMARC: true,
		},
		Log: testutils.Logger(t, "pipeline"),
		Resolver: &mockdns.Resolver{Zones: map[string]mockdns.Zone{
			"_dmarc.example.com.": {
				TXT: []string{"v=DMARC1; p=reject"},
			},
		}},
	}

	hdr := "From: hello@example.com\r\n\r\n"

	// Atomic path: rejected, nothing delivered.
	if _, err := doTestDelivery(t, p, "test@example.org", []string{"test@example.com"}, hdr); err == nil {
		t.Error("atomic path accepted a DMARC p=reject message")
	} else {
		t.Logf("atomic path error: %v", err)
	}
	if tgt.bodies != 0 {
		t.Errorf("atomic path handed %d bodies to the target for a DMARC p=reject message", tgt.bodies)
	}
	tgt.bodies, tgt.commits, tgt.aborts = 0, 0, 0

	// Non-atomic path: must also be refused.
	c := multipleErrs{}
	doNonAtomic(t, p, "test@example.org", []string{"test@example.com"}, hdr, c)
	if c["test@example.com"] == nil {
		t.Error("no status for the DMARC-rejected recipient on the LMTP path")
	} else {
		t.Logf("status for test@example.com: %v", c["test@example.com"])
	}
	if tgt.bodies != 0 {
		t.Errorf("LMTP path handed %d bodies to the target for a DMARC p=reject message", tgt.bodies)
	}
	if tgt.commits != 0 {
		t.Errorf("LMTP path committed %d deliveries for a DMARC p=reject message", tgt.commits)
	}
	if tgt.aborts != 1 {
		t.Errorf("LMTP path aborted %d deliveries for a DMARC p=reject message, want 1", tgt.aborts)
	}
}
