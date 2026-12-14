// Package varlink implements the Varlink protocol.
//
// See https://varlink.org/
package varlink

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net"
	"sync/atomic"
)

// ErrHijacked is returned when the connection has been hijacked.
var ErrHijacked = errors.New("varlink: connection has been hijacked")

type conn struct {
	net.Conn

	br       *bufio.Reader
	hijacked atomic.Bool
}

func newConn(c net.Conn) *conn {
	return &conn{
		Conn: c,
		br:   bufio.NewReader(c),
	}
}

func (c *conn) Close() error {
	if c.hijacked.Load() {
		return ErrHijacked
	}
	return c.Conn.Close()
}

func (c *conn) hijack() (io.ReadWriteCloser, error) {
	if !c.hijacked.CompareAndSwap(false, true) {
		return nil, ErrHijacked
	}

	var buf bytes.Buffer
	if _, err := io.CopyN(&buf, c.br, int64(c.br.Buffered())); err != nil {
		panic(err) // unreachable
	}

	var r io.Reader
	if buf.Len() > 0 {
		r = io.MultiReader(&buf, c.Conn)
	} else {
		r = c.Conn
	}
	return struct {
		io.Reader
		io.Writer
		io.Closer
	}{r, c.Conn, c.Conn}, nil
}

func (c *conn) writeMessage(v interface{}) error {
	if c.hijacked.Load() {
		return ErrHijacked
	}
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	b = append(b, 0)
	_, err = c.Write(b)
	return err
}

func (c *conn) readMessage(v interface{}) error {
	b, err := c.br.ReadBytes(0)
	if err != nil {
		return err
	}
	b = b[:len(b)-1]
	return json.Unmarshal(b, v)
}
