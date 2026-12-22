package pilot

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"go.mau.fi/whatsmeow/types"
)

func TestResolveCallRecipient(t *testing.T) {
	const raw = "+5582998765432"
	const formatted = "+558298765432"
	contact := types.NewJID("1234", types.HiddenUserServer)
	lookupErr := errors.New("lookup disconnected")

	for _, test := range []struct {
		name    string
		input   string
		found   string
		phone   types.JID
		wantPN  string
		err     error
		queries []string
	}{
		{name: "exact format preferred", input: raw, found: raw, wantPN: raw, queries: []string{raw}},
		{name: "use EvoGo formatting after lookup misses", input: raw[1:], found: formatted, wantPN: formatted, queries: []string{raw, formatted}},
		{name: "use the phone alias returned by WhatsApp", input: raw, found: raw, phone: types.NewJID(formatted[1:], types.DefaultUserServer), wantPN: formatted, queries: []string{raw}},
		{name: "do not repeat unchanged number", input: formatted, err: errCallRecipientNotFound, queries: []string{formatted}},
		{name: "stop on lookup failure", input: raw, err: lookupErr, queries: []string{raw}},
	} {
		t.Run(test.name, func(t *testing.T) {
			var queries []string
			target, phone, err := resolveCallRecipient(context.Background(), test.input, func(_ context.Context, numbers []string) ([]types.IsOnWhatsAppResponse, error) {
				if len(numbers) != 1 {
					t.Fatalf("queried %d numbers at once", len(numbers))
				}
				queries = append(queries, numbers[0])
				if test.err == lookupErr {
					return nil, lookupErr
				}
				if numbers[0] == test.found {
					return []types.IsOnWhatsAppResponse{{JID: contact, IsIn: true, PhoneNumber: test.phone}}, nil
				}
				return []types.IsOnWhatsAppResponse{{IsIn: false}}, nil
			})
			if !reflect.DeepEqual(queries, test.queries) {
				t.Fatalf("phone lookups = %v, want %v", queries, test.queries)
			}
			if !errors.Is(err, test.err) {
				t.Fatalf("error = %v, want %v", err, test.err)
			}
			if test.err == nil && target != contact {
				t.Fatalf("target = %v, want resolved LID", target)
			}
			if got := numberForJID(phone); got != test.wantPN {
				t.Fatalf("phone alias = %q, want %q", got, test.wantPN)
			}
		})
	}
}
