package stream

import (
	"errors"
	"io"
	"net"
	"sync"
	"time"
)

var ErrConnAlreadyClosed = errors.New("connection already closed")

type Conn struct {
	inStream  io.Reader
	outStream io.Writer

	closed  chan struct{}
	onClose func()

	mux sync.Mutex
}

func NewConn(in io.Reader, out io.Writer, onClose func()) *Conn {
	return &Conn{
		inStream:  in,
		outStream: out,
		closed:    make(chan struct{}),
		onClose:   onClose,
	}
}

func (c *Conn) Read(b []byte) (n int, err error) {
	select {
	case <-c.closed:
		return 0, net.ErrClosed
	default:
		return c.inStream.Read(b)
	}
}

func (c *Conn) Write(b []byte) (n int, err error) {
	select {
	case <-c.closed:
		return 0, net.ErrClosed
	default:
		return c.outStream.Write(b)
	}
}

func (c *Conn) Close() error {
	c.mux.Lock()
	defer c.mux.Unlock()

	select {
	case <-c.closed:
		return ErrConnAlreadyClosed
	default:
		close(c.closed)
		c.onClose()

		return nil
	}
}

func (c *Conn) LocalAddr() net.Addr                { return nil }
func (c *Conn) RemoteAddr() net.Addr               { return nil }
func (c *Conn) SetDeadline(t time.Time) error      { return nil }
func (c *Conn) SetReadDeadline(t time.Time) error  { return nil }
func (c *Conn) SetWriteDeadline(t time.Time) error { return nil }
