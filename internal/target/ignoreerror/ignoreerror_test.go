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

package ignoreerror

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/emersion/go-message/textproto"
	"github.com/emersion/go-smtp"
	"github.com/foxcpp/maddy/framework/buffer"
	"github.com/foxcpp/maddy/framework/config"
	"github.com/foxcpp/maddy/framework/config/module"
	"github.com/foxcpp/maddy/framework/container"
	"github.com/foxcpp/maddy/framework/module"
	"github.com/foxcpp/maddy/internal/msgpipeline"
	_ "github.com/foxcpp/maddy/internal/target/smtp"
	"github.com/foxcpp/maddy/internal/testutils"
)

type recorder struct {
	fail   []string
	calls  []string
	meta   *module.MsgMetadata
	from   string
	opts   smtp.RcptOptions
	header textproto.Header
	body   buffer.Buffer
}

func (r *recorder) record(call string) error {
	r.calls = append(r.calls, call)
	for _, failure := range r.fail {
		if failure == call {
			return errors.New(call)
		}
	}
	return nil
}

func (r *recorder) StartDelivery(ctx context.Context, meta *module.MsgMetadata, from string) (module.Delivery, error) {
	r.meta, r.from = meta, from
	return r, r.record("start")
}

func (r *recorder) AddRcpt(ctx context.Context, to string, opts smtp.RcptOptions) error {
	r.opts = opts
	return r.record(to)
}

func (r *recorder) Body(ctx context.Context, header textproto.Header, body buffer.Buffer) error {
	r.header, r.body = header, body
	return r.record("body")
}

func (r *recorder) Commit(context.Context) error { return r.record("commit") }
func (r *recorder) Abort(context.Context) error  { return r.record("abort") }

func TestDelivery(t *testing.T) {
	for _, tc := range []struct {
		name   string
		fail   []string
		cancel bool
		want   string
	}{
		{"success", nil, false, "start a b body commit"},
		{"start", []string{"start"}, false, "start"},
		{"first rejected", []string{"a"}, false, "start a b body commit"},
		{"last rejected", []string{"b"}, false, "start a b body commit"},
		{"all rejected", []string{"a", "b"}, false, "start a b abort"},
		{"body", []string{"body"}, false, "start a b body abort"},
		{"commit", []string{"commit", "abort"}, false, "start a b body commit abort"},
		{"cancel", nil, true, "start a b abort"},
		{"abort", []string{"abort"}, true, "start a b abort"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := &recorder{fail: tc.fail}
			wrapper := Target{wrapped: r, log: testutils.Logger(t, modName)}
			ctx := t.Context()
			meta := &module.MsgMetadata{ID: "test-id"}
			d, err := wrapper.StartDelivery(ctx, meta, "sender@example.org")
			if err != nil {
				t.Fatal(err)
			}
			requireSuccess := func(err error) {
				t.Helper()
				if err != nil {
					t.Fatal(err)
				}
			}
			opts := smtp.RcptOptions{OriginalRecipient: "original@example.org"}
			requireSuccess(d.AddRcpt(ctx, "a", opts))
			requireSuccess(d.AddRcpt(ctx, "b", opts))
			if tc.cancel {
				requireSuccess(d.Abort(ctx))
			}
			var header textproto.Header
			header.Add("Subject", "copy")
			body := &buffer.MemoryBuffer{Slice: []byte("message")}
			requireSuccess(d.Body(ctx, header, body))
			requireSuccess(d.Commit(ctx))
			requireSuccess(d.Abort(ctx))
			requireSuccess(d.AddRcpt(ctx, "late", smtp.RcptOptions{}))
			requireSuccess(d.Body(ctx, header, body))
			requireSuccess(d.Commit(ctx))
			if got := strings.Join(r.calls, " "); got != tc.want {
				t.Fatalf("calls = %q, want %q", got, tc.want)
			}
			if tc.name == "success" {
				if r.meta != meta || r.from != "sender@example.org" || !reflect.DeepEqual(r.opts, opts) ||
					!reflect.DeepEqual(r.header, header) || r.body != body {
					t.Error("delivery arguments changed")
				}
			}
		})
	}
}

func setupContainer(t *testing.T) {
	previous := container.Global
	container.Global = container.New()
	t.Cleanup(func() { container.Global = previous })
}

func TestConfigure(t *testing.T) {
	setupContainer(t)
	globals := map[string]interface{}{"hostname": "mx.example.org"}
	for _, args := range [][]string{{"ignore_error"}, {"ignore_error", "&missing"}, {"ignore_error", "smtp"}} {
		if _, err := modconfig.DeliveryTarget(globals, args, config.Node{}); err == nil {
			t.Errorf("accepted invalid target %v", args)
		}
	}
	block := config.Node{Children: []config.Node{{Name: "starttls", Args: []string{"no"}}}}
	args := []string{"ignore_error", "smtp", "tcp://127.0.0.1:5353"}
	if _, err := modconfig.DeliveryTarget(globals, args, block); err != nil {
		t.Fatal(err)
	}
	block.Children[0].Name = "unknown_directive"
	if _, err := modconfig.DeliveryTarget(globals, args, block); err == nil {
		t.Error("ignored invalid inline configuration")
	}
}

type statuses map[string]error

func (s statuses) SetStatus(to string, err error) { s[to] = err }

func TestPipeline(t *testing.T) {
	setupContainer(t)
	const from = "sender@example.org"
	const to = "recipient@example.org"
	primary := &testutils.Target{InstName: "primary"}
	secondary := &testutils.Target{
		InstName:       "secondary",
		PartialBodyErr: map[string]error{to: errors.New("copy failed")},
	}
	for _, tgt := range []*testutils.Target{primary, secondary} {
		if err := container.Global.Modules.Register(tgt, nil); err != nil {
			t.Fatal(err)
		}
	}
	pipeline, err := msgpipeline.New(nil, []config.Node{
		{Name: "deliver_to", Args: []string{"&primary"}},
		{Name: "deliver_to", Args: []string{"ignore_error", "&secondary"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	results := statuses{}
	testutils.DoTestDeliveryNonAtomic(t, results, pipeline, from, []string{to})
	if len(results) != 0 {
		t.Fatalf("unexpected recipient statuses: %v", results)
	}
	testutils.DoTestDelivery(t, pipeline, from, []string{to})
	if len(primary.Messages) != 2 || len(secondary.Messages) != 0 {
		t.Fatalf("committed primary=%d secondary=%d", len(primary.Messages), len(secondary.Messages))
	}
	primary.BodyErr = errors.New("primary failed")
	if _, err := testutils.DoTestDeliveryErr(t, pipeline, from, []string{to}); !errors.Is(err, primary.BodyErr) {
		t.Fatalf("expected primary error, got %v", err)
	}
}
