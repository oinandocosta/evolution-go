package whatsmeow_service

import (
	"encoding/json"
	"github.com/evolution-foundation/evolution-go/pkg/config"
	logger_wrapper "github.com/evolution-foundation/evolution-go/pkg/logger"
	"github.com/evolution-foundation/evolution-go/pkg/runtimestate"
	"go.mau.fi/whatsmeow"
	"sync"
	"testing"
	"time"

	instance_model "github.com/evolution-foundation/evolution-go/pkg/instance/model"
	"go.mau.fi/whatsmeow/proto/waCommon"
	"go.mau.fi/whatsmeow/proto/waE2E"
	"go.mau.fi/whatsmeow/types"
	"go.mau.fi/whatsmeow/types/events"
	"google.golang.org/protobuf/proto"
)

func TestRuntimeInstanceConcurrentUpdatesAndSnapshots(t *testing.T) {
	client := &MyClient{Instance: &instance_model.Instance{Id: "fixture"}}
	var workers sync.WaitGroup
	for worker := 0; worker < 10; worker++ {
		workers.Add(1)
		go func() {
			defer workers.Done()
			for i := 0; i < 100; i++ {
				ignored := i%2 == 0
				client.replaceInstance(&instance_model.Instance{Id: "fixture", IgnoreGroups: ignored, ReadMessages: ignored})
				snapshot := client.instanceSnapshot()
				if snapshot.IgnoreGroups != snapshot.ReadMessages {
					t.Error("snapshot contains mixed configurations")
				}
				client.setConnectionState(true, "")
			}
		}()
	}
	workers.Wait()
	original := client.instanceSnapshot()
	detached := client.instanceSnapshot()
	detached.IgnoreGroups = !original.IgnoreGroups
	if client.instanceSnapshot().IgnoreGroups != original.IgnoreGroups {
		t.Fatal("event snapshot changed runtime configuration")
	}
}

func TestIgnoredGroupOnlyForwardsTargetedMessageMutations(t *testing.T) {
	group := types.NewJID("fixture", types.GroupServer)
	for _, tt := range []struct {
		name    string
		message *waE2E.Message
		want    string
		legacy  bool
	}{
		{"ordinary", &waE2E.Message{Conversation: proto.String("new")}, "", false},
		{"edit", editTestProtocol("updated"), "edit", false},
		{"revoke", &waE2E.Message{ProtocolMessage: &waE2E.ProtocolMessage{Type: waE2E.ProtocolMessage_REVOKE.Enum(), Key: &waCommon.MessageKey{ID: proto.String(editTestTargetID)}}}, "revoke", false},
		{"missing_target", &waE2E.Message{ProtocolMessage: &waE2E.ProtocolMessage{Type: waE2E.ProtocolMessage_REVOKE.Enum()}}, "", false},
		{"legacy_opt_out", editTestProtocol("updated"), "", true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			mycli, capture := editHandlerFixture(t, nil)
			mycli.config.EventIgnoreGroup = true
			mycli.config.IgnoreGroupMutations = tt.legacy
			mycli.config.WebhookFiles = true // Ignored mutations must never fetch media or group details.
			info := editTestInfo()
			info.IsGroup, info.Chat = true, group
			mycli.myEventHandler(&events.Message{Info: info, Message: tt.message, RawMessage: tt.message})
			if tt.want == "" {
				select {
				case <-capture.data:
					t.Fatal("ignored message emitted a webhook")
				case <-time.After(50 * time.Millisecond):
				}
				return
			}
			data := capturedEditWebhook(t, capture)
			if data["groupReceptionIgnored"] != true || data["messageType"] != tt.want || data["groupData"] != nil || data["RawMessage"] != nil {
				t.Fatalf("unexpected ignored mutation: %#v", data)
			}
		})
	}
}

func TestGroupWebhookSummaryOmitsRosterAndKeepsCount(t *testing.T) {
	info := &types.GroupInfo{GroupName: types.GroupName{Name: "fixture"}, Participants: make([]types.GroupParticipant, 1200)}
	for _, include := range []bool{false, true} {
		payload, err := json.Marshal(groupDataForWebhook(info, include))
		if err != nil {
			t.Fatal(err)
		}
		var raw map[string]interface{}
		if err := json.Unmarshal(payload, &raw); err != nil {
			t.Fatal(err)
		}
		_, present := raw["Participants"]
		if present != include || raw["Name"] != "fixture" {
			t.Fatalf("unexpected summary: participants=%t", present)
		}
		if !include && raw["ParticipantCount"] != float64(1200) {
			t.Fatal("missing participant count")
		}
	}
	if len(info.Participants) != 1200 {
		t.Fatal("shared group cache snapshot modified")
	}
}

func TestRefreshAdvancedSettingsUsesCurrentGeneration(t *testing.T) {
	const id = "runtime-settings-fixture"
	repo := &qrTestRepository{instance: instance_model.Instance{Id: id, IgnoreGroups: true}}
	loggers := logger_wrapper.NewLoggerManager(&config.Config{LogDirectory: t.TempDir(), LogMaxSize: 1})
	t.Cleanup(func() { _ = loggers.GetLogger(id).Close() })
	service := whatsmeowService{
		instanceRepository: repo, loggerWrapper: loggers,
		clientPointer:   runtimestate.New[string, *whatsmeow.Client](),
		myClientPointer: runtimestate.New[string, *MyClient](),
		killChannel:     runtimestate.New[string, *runtimestate.StopSignal](),
	}
	if err := service.UpdateInstanceAdvancedSettings(id); err != nil {
		t.Fatal("offline instance should accept persisted update", err)
	}
	if applied := service.IgnoreGroupsRuntimeApplied(id, true); applied != nil {
		t.Fatal("offline instance reported settings applied")
	}
	wa := &whatsmeow.Client{}
	runtime := &MyClient{WAClient: wa, Instance: &instance_model.Instance{Id: id}}
	signal := runtimestate.NewStopSignal()
	service.clientPointer.Set(id, wa)
	service.myClientPointer.Set(id, runtime)
	service.killChannel.Set(id, signal)
	if err := service.UpdateInstanceAdvancedSettings(id); err != nil {
		t.Fatal(err)
	}
	if !runtime.instanceSnapshot().IgnoreGroups {
		t.Fatal("persisted setting did not reach live generation")
	}
	signal.Stop()
	repo.instance.IgnoreGroups = false
	if err := service.UpdateInstanceAdvancedSettings(id); err != nil {
		t.Fatal(err)
	}
	if !runtime.instanceSnapshot().IgnoreGroups {
		t.Fatal("stopping generation should not receive the update")
	}
}
