package stream

import (
	"errors"
	"io"
	"net"
	"sync"
)

var ErrListenerAlreadyClosed = errors.New("listener already closed")

type Listener struct {
	inStream  io.Reader
	outStream io.Writer

	closed  chan struct{}
	newConn chan struct{}

	mux sync.Mutex
}

func NewListener(in io.Reader, out io.Writer) *Listener {
	l := &Listener{
		inStream:  in,
		outStream: out,
		closed:    make(chan struct{}),
		newConn:   make(chan struct{}, 1),
	}

	l.newConn <- struct{}{}

	return l
}

func (l *Listener) Accept() (net.Conn, error) {
	select {
	case <-l.closed:
		return nil, net.ErrClosed
	case <-l.newConn:
		return NewConn(l.inStream, l.outStream, func() { l.newConn <- struct{}{} }), nil
	}
}

func (l *Listener) Close() error {
	l.mux.Lock()
	defer l.mux.Unlock()

	select {
	case <-l.closed:
		return ErrListenerAlreadyClosed
	default:
		close(l.closed)

		return nil
	}
}

type addr struct {
	network string
	address string
}

func (a *addr) Network() string {
	return a.network
}

func (a *addr) String() string {
	return a.address
}

func (l *Listener) Addr() net.Addr {
	return &addr{
		network: "stream",
		address: "virtual",
	}
}
