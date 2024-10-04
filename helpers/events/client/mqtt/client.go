package mqtt

import (
	"fmt"

	mqtt "github.com/eclipse/paho.mqtt.golang"
	"github.com/sirupsen/logrus"
)

type Client struct {
	client mqtt.Client
}

func NewClient(
	log logrus.Ext1FieldLogger,
	brokerAddress string,
	clientID string,
	o ...func(options *mqtt.ClientOptions),
) (*Client, error) {
	llog := log.WithFields(logrus.Fields{
		"broker-address": brokerAddress,
		"client-id":      clientID,
	})

	opts := mqtt.NewClientOptions()
	opts.AddBroker(brokerAddress)
	opts.SetClientID(clientID)

	opts.OnConnect = func(client mqtt.Client) {
		llog.Info("Connected to MQTT")
	}
	opts.OnConnectionLost = func(client mqtt.Client, err error) {
		llog.WithError(err).Warn("Lost connection to MQTT")
	}
	opts.OnReconnecting = func(client mqtt.Client, options *mqtt.ClientOptions) {
		llog.Info("Reconnecting to MQTT")
	}

	for _, opt := range o {
		opt(opts)
	}

	client := mqtt.NewClient(opts)

	token := client.Connect()
	token.Wait()
	if token.Error() != nil {
		return nil, fmt.Errorf("connecting to MQTT broker: %w", token.Error())
	}

	return &Client{client: client}, nil
}

func (w *Client) Publish(topic string, data []byte) error {
	token := w.client.Publish(topic, 0, false, data)
	token.Wait()

	return token.Error()
}
