package stream

import (
	"context"
	"io"
	"net"
)

type Dialer struct {
	inStream  io.Reader
	outStream io.Writer
}

func NewDialer(inStream io.Reader, outStream io.Writer) *Dialer {
	return &Dialer{
		inStream:  inStream,
		outStream: outStream,
	}
}

func (d *Dialer) DialContext(_ context.Context, _ string) (net.Conn, error) {
	return NewConn(d.inStream, d.outStream, func() {}), nil
}
