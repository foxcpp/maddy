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

package milter

import (
	"encoding/binary"
	"io"
	"net"
	"testing"
	"time"

	"github.com/emersion/go-milter"
	"github.com/foxcpp/maddy/framework/config"
)

func TestAcceptValidEndpoints(t *testing.T) {
	for _, endpoint := range []string{
		"tcp://0.0.0.0:10025",
		"tcp://[::]:10025",
		"tcp:127.0.0.1:10025",
		"unix://path",
		"unix:path",
		"unix:/path",
		"unix:///path",
		"unix://also/path",
		"unix:///also/path",
	} {
		c := &Check{milterUrl: endpoint}

		err := c.Configure(nil, &config.Map{})
		if err != nil {
			t.Errorf("Unexpected failure for %s: %v", endpoint, err)
			return
		}
	}
}

func TestRejectInvalidEndpoints(t *testing.T) {
	for _, endpoint := range []string{
		"tls://0.0.0.0:10025",
		"tls:0.0.0.0:10025",
	} {
		c := &Check{milterUrl: endpoint}
		err := c.Configure(nil, &config.Map{})
		if err == nil {
			t.Errorf("Accepted invalid endpoint: %s", endpoint)
			return
		}
	}
}

func TestNegotiationOffersAllV2SkipFlags(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	defer ln.Close()

	gotMask := make(chan uint32, 1)
	go func() {
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		defer conn.Close()

		var length uint32
		if err := binary.Read(conn, binary.BigEndian, &length); err != nil {
			gotMask <- 0
			return
		}
		data := make([]byte, length)
		if _, err := io.ReadFull(conn, data); err != nil || len(data) < 13 || milter.Code(data[0]) != milter.CodeOptNeg {
			gotMask <- 0
			return
		}
		// data: code(1) version(4) actionMask(4) protocolMask(4)
		gotMask <- binary.BigEndian.Uint32(data[9:13])

		// Reply with our own OPTNEG: version 6, all supported actions, all
		// protocol flags accepted.
		reply := make([]byte, 13)
		reply[0] = byte(milter.CodeOptNeg)
		binary.BigEndian.PutUint32(reply[1:5], 6)
		binary.BigEndian.PutUint32(reply[5:9], uint32(milter.OptAddHeader|milter.OptQuarantine))
		binary.BigEndian.PutUint32(reply[9:13], 0x7f)
		lenBuf := make([]byte, 4)
		binary.BigEndian.PutUint32(lenBuf, uint32(len(reply)))
		_, _ = conn.Write(append(lenBuf, reply...))
		time.Sleep(100 * time.Millisecond)
	}()

	c := &Check{milterUrl: "tcp://" + ln.Addr().String()}
	if err := c.Configure(nil, &config.Map{}); err != nil {
		t.Fatalf("Configure: %v", err)
	}
	session, err := c.cl.Session()
	if err != nil {
		t.Fatalf("Session: %v", err)
	}
	defer c.cl.Close()
	_ = session

	want := uint32(milter.OptNoConnect | milter.OptNoHelo | milter.OptNoMailFrom |
		milter.OptNoRcptTo | milter.OptNoBody | milter.OptNoHeaders | milter.OptNoEOH)
	select {
	case mask := <-gotMask:
		if mask != want {
			t.Fatalf("client ProtocolMask = %#x, want %#x", mask, want)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for client OPTNEG")
	}
}
