package dashboard

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/evolution-foundation/evolution-go/pkg/call/pilot"
	"github.com/evolution-foundation/evolution-go/pkg/config"
	instance_model "github.com/evolution-foundation/evolution-go/pkg/instance/model"
	auth_middleware "github.com/evolution-foundation/evolution-go/pkg/middleware"
	"github.com/gin-gonic/gin"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func TestDashboardAPIRequiresGlobalKeyAndOmitsPrivateFields(t *testing.T) {
	d := Dashboard{
		version: "fixture",
		getInstances: func() ([]*instance_model.Instance, error) {
			return []*instance_model.Instance{
				{Id: "alpha", Name: "Atendimento", Connected: true, Token: "private-token", Jid: "private-jid", Webhook: "https://fixture.invalid/private-url", NatsEnable: "enabled"},
				{Id: "beta", Name: "Financeiro", Jid: "private-jid"},
				{Id: "gamma", Name: "Suporte"},
			}, nil
		},
		callsEnabled: func(instance *instance_model.Instance) bool { return instance.Id == "alpha" },
	}
	router := gin.New()
	auth := auth_middleware.NewMiddleware(&config.Config{GlobalApiKey: "fixture-admin"}, nil)
	d.RegisterRoutes(router, auth.AuthAdmin)

	request := func(path, key string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		req.Header.Set("apikey", key)
		res := httptest.NewRecorder()
		router.ServeHTTP(res, req)
		return res
	}
	for _, path := range []string{"/dashboard/api/overview", "/dashboard/api/history"} {
		if response := request(path, "private-token"); response.Code != http.StatusUnauthorized {
			t.Fatalf("%s accepted an instance key: %d", path, response.Code)
		}
	}
	response := request("/dashboard/api/overview", "fixture-admin")
	if response.Code != http.StatusOK || response.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("unexpected overview response: %d", response.Code)
	}
	for _, secret := range []string{"private-token", "private-jid", "private-url"} {
		if strings.Contains(response.Body.String(), secret) {
			t.Fatal("overview returned a private field")
		}
	}
	var actual overview
	if err := json.Unmarshal(response.Body.Bytes(), &actual); err != nil {
		t.Fatal(err)
	}
	if actual.Totals != (instanceTotals{Total: 3, Online: 1, Disconnected: 1, Unpaired: 1, WithChannels: 1, WithCalls: 1}) {
		t.Fatalf("unexpected totals: %+v", actual.Totals)
	}
	if actual.Instances[0].State != "online" || strings.Join(actual.Instances[0].Channels, ",") != "Webhook,NATS" || !actual.Instances[0].CallsEnabled {
		t.Fatalf("unexpected online instance summary: %+v", actual.Instances[0])
	}
	if code := request("/dashboard/api/history?range=invalid", "fixture-admin").Code; code != http.StatusBadRequest {
		t.Fatalf("unexpected invalid period status: %d", code)
	}
	if code := request("/dashboard/api/history", "fixture-admin").Code; code != http.StatusServiceUnavailable {
		t.Fatalf("unexpected unavailable history status: %d", code)
	}
}

func TestPostgresHistoryKeepsLatestIntervalSampleAndCountsEachCallOnce(t *testing.T) {
	dsn := os.Getenv("EVOGO_DASHBOARD_TEST_DSN")
	if dsn == "" {
		t.Skip("local PostgreSQL fixture unavailable")
	}
	ctx := context.Background()
	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	defer sqlDB.Close()
	db = db.Begin()
	defer db.Rollback()
	if db.Error != nil {
		t.Fatal(db.Error)
	}

	d := New(ctx, db, "dashboard-fixture", "test", nil, nil)
	if d.db == nil {
		t.Fatal("could not initialize history tables")
	}
	now := time.Date(2026, time.December, 8, 16, 51, 0, 0, time.FixedZone("UTC-3", -3*60*60))
	start := now.Add(-45 * time.Minute)
	if err := db.Create(&[]instanceSample{
		{Scope: d.scope, Slot: start.Truncate(sampleInterval), Captured: start, Total: 3, Online: 1},
		{Scope: d.scope, Slot: start.Add(sampleInterval).Truncate(sampleInterval), Captured: start.Add(sampleInterval), Total: 5, Online: 3},
		{Scope: "unrelated", Slot: start.Add(2 * sampleInterval).Truncate(sampleInterval), Captured: start.Add(2 * sampleInterval), Total: 29, Online: 24},
	}).Error; err != nil {
		t.Fatal(err)
	}
	outgoing := pilot.CallReport{
		InstanceID: "alpha", CallID: "outgoing", Direction: "outgoing",
		StartedAt: start, ConnectedAt: start.Add(5 * time.Second), EndedAt: start.Add(19 * time.Second),
	}
	incoming := pilot.CallReport{
		InstanceID: "beta", CallID: "incoming", Direction: "incoming",
		StartedAt: start.Add(time.Minute), EndedAt: start.Add(2 * time.Minute),
	}
	for _, report := range []pilot.CallReport{outgoing, outgoing, incoming} {
		if err := d.saveCall(ctx, report); err != nil {
			t.Fatal(err)
		}
	}
	history, err := d.historical(ctx, "24h", now)
	if err != nil {
		t.Fatal(err)
	}
	points := history.Points
	last := points[len(points)-1]
	wantCalls := callTotals{Incoming: 1, Outgoing: 1, Connected: 1, ConnectedSeconds: 14}
	if len(points) != 24 || points[0].Samples != 0 || last.Samples != 2 || last.Total != 5 || last.Online != 3 {
		t.Fatalf("unexpected resulting samples: first=%+v last=%+v", points[0], last)
	}
	if history.Calls != wantCalls || last.Calls != wantCalls {
		t.Fatalf("unexpected resulting calls: total=%+v last=%+v", history.Calls, last.Calls)
	}
}
