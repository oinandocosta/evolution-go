package whatsmeow_service

import instance_model "github.com/evolution-foundation/evolution-go/pkg/instance/model"

// Each event uses a detached, consistent runtime configuration.
func (mycli *MyClient) instanceSnapshot() *instance_model.Instance {
	mycli.instanceMu.RLock()
	defer mycli.instanceMu.RUnlock()
	snapshot := *mycli.Instance
	return &snapshot
}

func (mycli *MyClient) replaceInstance(instance *instance_model.Instance) {
	mycli.instanceMu.Lock()
	defer mycli.instanceMu.Unlock()
	snapshot := *instance
	mycli.Instance = &snapshot
}

func (mycli *MyClient) setConnectionState(connected bool, reason string) *instance_model.Instance {
	mycli.instanceMu.Lock()
	defer mycli.instanceMu.Unlock()
	mycli.Instance.Connected = connected
	mycli.Instance.DisconnectReason = reason
	snapshot := *mycli.Instance
	return &snapshot
}
