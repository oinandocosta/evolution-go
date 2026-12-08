package nats_producer

import "testing"

func TestProducerWithoutURLStaysDisabled(t *testing.T) {
	for _, url := range []string{"", " \t "} {
		producer := NewNatsProducer(url, true, []string{"Message"}, nil).(*natsProducer)
		if producer.conn != nil || producer.natsGlobalEnabled {
			t.Fatal("a blank URL must leave NATS disabled")
		}
		if err := producer.Produce("messages", []byte("test"), "global", "fixture"); err != nil {
			t.Fatalf("disabled producer returned an error: %v", err)
		}
	}
}
