package pilot

import (
	"context"
	"errors"
	"strings"

	"github.com/evolution-foundation/evolution-go/pkg/utils"
	"go.mau.fi/whatsmeow/types"
)

var errCallRecipientNotFound = errors.New("O WhatsApp não encontrou o telefone informado.")

func resolveCallRecipient(ctx context.Context, number string, lookup func(context.Context, []string) ([]types.IsOnWhatsAppResponse, error)) (types.JID, error) {
	international := "+" + strings.TrimPrefix(number, "+")
	formatted, err := utils.PrepareNumberForWhatsAppCheck(international, true)
	if err != nil {
		return types.EmptyJID, err
	}

	candidates := []string{international}
	if formatted != international {
		candidates = append(candidates, formatted)
	}
	for _, candidate := range candidates {
		result, err := lookup(ctx, []string{candidate})
		if err != nil {
			return types.EmptyJID, err
		}
		if len(result) == 0 || len(result) == 1 && !result[0].IsIn {
			continue
		}
		if len(result) != 1 {
			return types.EmptyJID, errors.New("unexpected WhatsApp contact lookup response")
		}
		target := result[0].JID.ToNonAD()
		if target.User == "" || target.Server != types.HiddenUserServer && target.Server != types.DefaultUserServer {
			return types.EmptyJID, errors.New("unexpected WhatsApp contact address")
		}
		return target, nil
	}
	return types.EmptyJID, errCallRecipientNotFound
}
