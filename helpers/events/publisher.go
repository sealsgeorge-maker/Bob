package events

import (
	"context"
	"fmt"

	"google.golang.org/protobuf/proto"
)

//go:generate mockery --name=brokerClient --inpackage --with-expecter
type brokerClient interface {
	Publish(topic string, data []byte) error
}

type Publisher struct {
	client brokerClient
}

func NewPublisher(client brokerClient) *Publisher {
	return &Publisher{
		client: client,
	}
}

func (p *Publisher) publish(ctx context.Context, topic string, data proto.Message) error {
	dataBytes, err := proto.Marshal(data)
	if err != nil {
		return fmt.Errorf("marshaling protobuf message: %w", err)
	}

	errCh := make(chan error, 1)
	go func() {
		errCh <- p.client.Publish(topic, dataBytes)
	}()

	select {
	case err := <-errCh:
		if err != nil {
			return fmt.Errorf("publishing message: %w", err)
		}

		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}
