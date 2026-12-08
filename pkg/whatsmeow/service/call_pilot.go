package whatsmeow_service

import (
	"context"
	"errors"
	"strings"

	call_pilot "github.com/evolution-foundation/evolution-go/pkg/call/pilot"
	instance_model "github.com/evolution-foundation/evolution-go/pkg/instance/model"
	"gorm.io/gorm"
)

func (w *whatsmeowService) CallInstance(ctx context.Context, id string) (*instance_model.Instance, error) {
	instance, err := w.instanceRepository.GetInstanceByIDContext(ctx, id)
	if errors.Is(err, gorm.ErrRecordNotFound) || (err == nil && (instance == nil || instance.ClientName != w.config.ClientName)) {
		return nil, instance_model.ErrInstanceNotFound
	}
	return instance, err
}

func (w *whatsmeowService) EnableCallInstance(ctx context.Context, id string) (*instance_model.Instance, error) {
	unlock, err := w.killChannel.LockKeyContext(ctx, id)
	if err != nil {
		return nil, err
	}
	defer unlock()

	instance, err := w.CallInstance(ctx, id)
	if err != nil || w.callPilot.Enabled(instance) {
		return instance, err
	}
	if strings.TrimSpace(instance.Jid) == "" {
		return nil, call_pilot.ErrUnpaired
	}
	if err := w.instanceRepository.UpdateConnectSettings(id, map[string]interface{}{"voip_enabled": true}); err != nil {
		return nil, err
	}
	instance.VoIPEnabled = true

	// The call adapter needs to be installed before Whatsmeow starts reading.
	// Relaunch only this generation, using the stored WhatsApp session.
	if w.killChannel.Get(id) != nil || w.clientPointer.Get(id) != nil {
		err = w.reconnectClientLocked(id)
	} else {
		err = w.startInstanceLocked(id)
	}
	return instance, err
}
