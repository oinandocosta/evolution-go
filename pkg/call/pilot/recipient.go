package pilot

import (
	"context"
	"errors"
	"strings"

	"github.com/evolution-foundation/evolution-go/pkg/utils"
	"go.mau.fi/whatsmeow/types"
)

var errCallRecipientNotFound = errors.New("O WhatsApp não encontrou o telefone informado.")

// resolveCallRecipient returns the canonical call target and its phone address.
func resolveCallRecipient(ctx context.Context, number string, lookup func(context.Context, []string) ([]types.IsOnWhatsAppResponse, error)) (types.JID, types.JID, error) {
	international := "+" + strings.TrimPrefix(number, "+")
	formatted, err := utils.PrepareNumberForWhatsAppCheck(international, true)
	if err != nil {
		return types.EmptyJID, types.EmptyJID, err
	}

	candidates := []string{international}
	if formatted != international {
		candidates = append(candidates, formatted)
	}
	for _, candidate := range candidates {
		result, err := lookup(ctx, []string{candidate})
		if err != nil {
			return types.EmptyJID, types.EmptyJID, err
		}
		if len(result) == 0 || len(result) == 1 && !result[0].IsIn {
			continue
		}
		if len(result) != 1 {
			return types.EmptyJID, types.EmptyJID, errors.New("unexpected WhatsApp contact lookup response")
		}
		target := result[0].JID.ToNonAD()
		if target.User == "" || target.Server != types.HiddenUserServer && target.Server != types.DefaultUserServer {
			return types.EmptyJID, types.EmptyJID, errors.New("unexpected WhatsApp contact address")
		}
		phone := result[0].PhoneNumber.ToNonAD()
		if target.Server == types.DefaultUserServer {
			phone = target
		} else if numberForJID(phone) == "" {
			phone = types.NewJID(strings.TrimPrefix(candidate, "+"), types.DefaultUserServer)
		}
		return target, phone, nil
	}
	return types.EmptyJID, types.EmptyJID, errCallRecipientNotFound
}
