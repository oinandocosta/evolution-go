package pilot

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	instance_model "github.com/evolution-foundation/evolution-go/pkg/instance/model"
	"github.com/gin-gonic/gin"
	"github.com/purpshell/meowcaller"
)

type testManagerInstances map[string]instance_model.Instance

func (instances testManagerInstances) CallInstance(_ context.Context, id string) (*instance_model.Instance, error) {
	instance, ok := instances[id]
	if !ok {
		return nil, instance_model.ErrInstanceNotFound
	}
	return &instance, nil
}

func (instances testManagerInstances) EnableCallInstance(ctx context.Context, id string) (*instance_model.Instance, error) {
	instance, err := instances.CallInstance(ctx, id)
	if err != nil {
		return nil, err
	}
	if instance.Jid == "" {
		return nil, ErrUnpaired
	}
	instance.VoIPEnabled = true
	instances[id] = *instance
	return instance, nil
}

func TestManagerCallRoutesScopeTicketsAndActivationToSelectedInstance(t *testing.T) {
	const first = "e3417923-89ac-430c-bd93-20baaa8f674b"
	const second = "a99b829a-634d-4c7c-9762-89618fc194b8"
	const unpaired = "b07c2923-814a-4987-9fda-160059a29925"
	p := New("")
	instances := testManagerInstances{
		first:    {Id: first, Jid: "100@lid", Token: "first-only-key", VoIPEnabled: true},
		second:   {Id: second, Jid: "200@lid", Token: "second-only-key"},
		unpaired: {Id: unpaired},
	}
	p.bindings[first] = &binding{instanceID: first, ctx: t.Context(), ready: func() bool { return true }}
	p.bindings[second] = &binding{instanceID: second, ctx: t.Context(), ready: func() bool { return true }}
	router := gin.New()
	p.RegisterRoutes(router, func(c *gin.Context) { c.AbortWithStatus(http.StatusUnauthorized) })
	p.RegisterManagerRoutes(router, func(c *gin.Context) {
		if c.GetHeader("apikey") != "admin-fixture-key" {
			c.AbortWithStatus(http.StatusUnauthorized)
		}
	}, instances)
	server := httptest.NewServer(router)
	defer server.Close()
	request := func(method, path, key string, code int) []byte {
		t.Helper()
		req := httptest.NewRequest(method, "/call/pilot/instances/"+path, nil)
		req.Header.Set("apikey", key)
		res := httptest.NewRecorder()
		router.ServeHTTP(res, req)
		if res.Code != code || res.Header().Get("Cache-Control") != "no-store" {
			t.Fatalf("%s %s got status %d, expected %d (%s)", method, path, res.Code, code, res.Body)
		}
		return res.Body.Bytes()
	}
	request(http.MethodPost, second+"/enable", "second-only-key", http.StatusUnauthorized)
	request(http.MethodPost, first+"/ticket", "second-only-key", http.StatusUnauthorized)
	request(http.MethodPost, unpaired+"/enable", "admin-fixture-key", http.StatusConflict)
	request(http.MethodPost, second+"/ticket", "admin-fixture-key", http.StatusNotFound)
	data := request(http.MethodPost, second+"/enable", "admin-fixture-key", http.StatusAccepted)
	var status instanceCallStatus
	if err := json.Unmarshal(data, &status); err != nil || status.InstanceID != second || !status.Paired || !status.Enabled || strings.Contains(string(data), "second-only-key") {
		t.Fatalf("activation returned an unexpected status: %s (%v)", data, err)
	}
	for _, id := range []string{first, second} {
		payload := request(http.MethodPost, id+"/ticket", "admin-fixture-key", http.StatusOK)
		var result ticketResponse
		if err := json.Unmarshal(payload, &result); err != nil || result.Ticket == "" {
			t.Fatalf("invalid ticket: %s (%v)", payload, err)
		}
		ws := openConsole(t, server.URL, result.Ticket)
		if state := waitPhase(t, ws, "idle"); state.InstanceID != id {
			t.Fatalf("selected %s but received state for %s", id, state.InstanceID)
		}
	}
}

func TestCallStateReportsNumberAndFreezesConnectedDuration(t *testing.T) {
	started := time.Now()
	fixture := newTestCall("timing", meowcaller.CallPhaseCalling)
	call := &consoleCall{
		call: fixture, direction: "outgoing",
		number: "+15550100001", startedAt: started,
	}
	if state := call.snapshot(started); state.Number != call.number || state.StartedAt == nil || !state.StartedAt.Equal(started) || state.ConnectedAt != nil || state.DurationSeconds != 0 {
		t.Fatalf("unexpected dialing state: %+v", state)
	}
	connected := started.Add(3 * time.Second)
	fixture.setPhase(meowcaller.CallPhaseActive)
	call.snapshot(connected)
	if state := call.snapshot(connected.Add(2 * time.Second)); state.ConnectedAt == nil || !state.ConnectedAt.Equal(connected) || state.DurationSeconds != 2 || state.EndedAt != nil {
		t.Fatalf("unexpected active state: %+v", state)
	}
	ended := connected.Add(5 * time.Second)
	fixture.setPhase(meowcaller.CallPhaseEnded)
	call.snapshot(ended)
	if state := call.snapshot(ended.Add(time.Minute)); state.EndedAt == nil || !state.EndedAt.Equal(ended) || state.DurationSeconds != 5 || state.Phase != "ended" {
		t.Fatalf("unexpected final state: %+v", state)
	}
}
