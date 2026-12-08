package whatsmeow_service

import (
	"testing"

	"github.com/evolution-foundation/evolution-go/pkg/runtimestate"
	"go.mau.fi/whatsmeow"
)

func TestStartClientRejectsStoppedGenerationBeforeExternalWork(t *testing.T) {
	signal := runtimestate.NewStopSignal()
	signal.Stop()

	var service whatsmeowService
	service.StartClient(&ClientData{StopSignal: signal})
}

func TestDisconnectedClientIsNotRestartedDuringPairingOrAfterReplacement(t *testing.T) {
	const id = "instance"
	for _, tc := range []struct {
		name    string
		paired  bool
		replace bool
	}{
		{name: "unpaired generation"},
		{name: "paired generation replaced while restart was queued", paired: true, replace: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			clients := runtimestate.New[string, *whatsmeow.Client]()
			signals := runtimestate.New[string, *runtimestate.StopSignal]()
			service := whatsmeowService{clientPointer: clients, killChannel: signals}
			client := &whatsmeow.Client{}
			signal := runtimestate.NewStopSignal()
			clients.Set(id, client)
			signals.Set(id, signal)
			mycli := &MyClient{userID: id, WAClient: client, qrState: qrLifecycle{paired: tc.paired}}
			if tc.replace {
				client = &whatsmeow.Client{}
				signal = runtimestate.NewStopSignal()
				clients.Set(id, client)
				signals.Set(id, signal)
			}
			if err := service.reconnectDisconnectedClient(mycli); err != nil {
				t.Fatal(err)
			}
			if clients.Get(id) != client || signals.Get(id) != signal {
				t.Fatal("disconnect event replaced the current generation")
			}
		})
	}
}
