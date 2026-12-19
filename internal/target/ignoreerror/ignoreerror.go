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

// Package ignoreerror provides best-effort delivery for optional message copies.
package ignoreerror

import (
	"context"

	"github.com/emersion/go-message/textproto"
	"github.com/emersion/go-smtp"
	"github.com/foxcpp/maddy/framework/buffer"
	"github.com/foxcpp/maddy/framework/config"
	"github.com/foxcpp/maddy/framework/config/module"
	"github.com/foxcpp/maddy/framework/container"
	"github.com/foxcpp/maddy/framework/log"
	"github.com/foxcpp/maddy/framework/module"
	"github.com/foxcpp/maddy/framework/module/modules"
	"github.com/foxcpp/maddy/internal/target"
)

const modName = "target.ignore_error"

func init() {
	modules.Register(modName, New)
}

type Target struct {
	instName string
	log      *log.Logger
	wrapped  module.DeliveryTarget
}

func New(c *container.C, _, instName string) (module.Module, error) {
	return &Target{instName: instName, log: c.DefaultLogger.Sublogger(modName)}, nil
}

func (t *Target) Name() string         { return modName }
func (t *Target) InstanceName() string { return t.instName }

func (t *Target) Configure(args []string, cfg *config.Map) error {
	wrapped, err := modconfig.DeliveryTarget(cfg.Globals, args, cfg.Block)
	if err != nil {
		return err
	}
	t.wrapped = wrapped
	return nil
}

func (t *Target) StartDelivery(ctx context.Context, meta *module.MsgMetadata, from string) (module.Delivery, error) {
	d := &delivery{log: target.DeliveryLogger(t.log, meta)}
	wrapped, err := t.wrapped.StartDelivery(ctx, meta, from)
	if err != nil {
		d.log.Error("ignoring delivery error", err, "stage", "StartDelivery")
		return d, nil
	}
	d.active = wrapped
	return d, nil
}

// Only implement module.Delivery so per-recipient failures never reach the
// pipeline's status collector, even if the wrapped target supports them.
type delivery struct {
	active   module.Delivery
	accepted bool
	log      *log.Logger
}

func (d *delivery) AddRcpt(ctx context.Context, to string, opts smtp.RcptOptions) error {
	if d.active == nil {
		return nil
	}
	if err := d.active.AddRcpt(ctx, to, opts); err != nil {
		d.log.Error("ignoring delivery error", err, "stage", "AddRcpt", "rcpt", to)
		return nil
	}
	d.accepted = true
	return nil
}

func (d *delivery) Body(ctx context.Context, header textproto.Header, body buffer.Buffer) error {
	if d.active == nil {
		return nil
	}
	if !d.accepted {
		return d.Abort(ctx)
	}
	if err := d.active.Body(ctx, header, body); err != nil {
		d.log.Error("ignoring delivery error", err, "stage", "Body")
		return d.Abort(ctx)
	}
	return nil
}

func (d *delivery) Commit(ctx context.Context) error {
	if d.active == nil {
		return nil
	}
	if !d.accepted {
		return d.Abort(ctx)
	}
	if err := d.active.Commit(ctx); err != nil {
		d.log.Error("ignoring delivery error", err, "stage", "Commit")
		return d.Abort(ctx)
	}
	d.active = nil
	return nil
}

func (d *delivery) Abort(ctx context.Context) error {
	if d.active != nil {
		if err := d.active.Abort(ctx); err != nil {
			d.log.Error("ignoring delivery error", err, "stage", "Abort")
		}
		d.active = nil
	}
	return nil
}
