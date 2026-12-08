package dashboard

import (
	"context"
	"sort"
	"strings"
	"time"

	"github.com/evolution-foundation/evolution-go/pkg/call/pilot"
	instance_model "github.com/evolution-foundation/evolution-go/pkg/instance/model"
	"github.com/gomessguii/logger"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const sampleInterval = 15 * time.Minute

type Dashboard struct {
	db           *gorm.DB
	scope        string
	version      string
	getInstances func() ([]*instance_model.Instance, error)
	callsEnabled func(*instance_model.Instance) bool
	completed    chan pilot.CallReport
}

type instanceSample struct {
	Scope    string    `gorm:"primaryKey"`
	Slot     time.Time `gorm:"primaryKey"`
	Captured time.Time
	Total    int
	Online   int
}

func (instanceSample) TableName() string { return "evogo_dashboard_samples" }

type callRecord struct {
	Scope       string `gorm:"primaryKey;index:evogo_dashboard_call_period,priority:1"`
	InstanceID  string `gorm:"primaryKey"`
	CallID      string `gorm:"primaryKey"`
	Direction   string
	StartedAt   time.Time `gorm:"index:evogo_dashboard_call_period,priority:2"`
	ConnectedAt *time.Time
	EndedAt     time.Time
}

func (callRecord) TableName() string { return "evogo_dashboard_calls" }

type instanceRow struct {
	ID           string    `json:"id"`
	Name         string    `json:"name"`
	State        string    `json:"state"`
	CreatedAt    time.Time `json:"createdAt"`
	Channels     []string  `json:"channels"`
	CallsEnabled bool      `json:"callsEnabled"`
}

type instanceTotals struct {
	Total        int `json:"total"`
	Online       int `json:"online"`
	Disconnected int `json:"disconnected"`
	Unpaired     int `json:"unpaired"`
	WithChannels int `json:"withChannels"`
	WithCalls    int `json:"withCalls"`
}

type overview struct {
	Version          string         `json:"version"`
	CapturedAt       time.Time      `json:"capturedAt"`
	HistoryAvailable bool           `json:"historyAvailable"`
	CallsAvailable   bool           `json:"callsAvailable"`
	Totals           instanceTotals `json:"totals"`
	Instances        []instanceRow  `json:"instances"`
}

type callTotals struct {
	Incoming         int   `json:"incoming"`
	Outgoing         int   `json:"outgoing"`
	Connected        int   `json:"connected"`
	ConnectedSeconds int64 `json:"connectedSeconds"`
}

type historyPoint struct {
	At      time.Time  `json:"at"`
	Until   time.Time  `json:"-"`
	Label   string     `json:"label"`
	Total   int        `json:"total"`
	Online  int        `json:"online"`
	Samples int        `json:"samples"`
	Calls   callTotals `json:"calls"`
}

type history struct {
	Range                 string         `json:"range"`
	From                  time.Time      `json:"from"`
	Through               time.Time      `json:"through"`
	SampleIntervalMinutes int            `json:"sampleIntervalMinutes"`
	Calls                 callTotals     `json:"calls"`
	Points                []historyPoint `json:"points"`
}

func New(ctx context.Context, db *gorm.DB, scope, version string, getInstances func() ([]*instance_model.Instance, error), callsEnabled func(*instance_model.Instance) bool) *Dashboard {
	d := &Dashboard{scope: scope, version: version, getInstances: getInstances, callsEnabled: callsEnabled}
	migrationCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	if err := db.WithContext(migrationCtx).AutoMigrate(&instanceSample{}, &callRecord{}); err != nil {
		logger.LogWarn("Dashboard history tables are unavailable: %v", err)
		return d
	}
	d.db = db
	d.completed = make(chan pilot.CallReport, 128)
	return d
}

func (d *Dashboard) RecordCall(report pilot.CallReport) {
	if d.completed == nil || report.CallID == "" {
		return
	}
	select {
	case d.completed <- report:
	default:
		logger.LogWarn("Dashboard call report queue is full")
	}
}

func (d *Dashboard) Run(ctx context.Context) {
	if d.db == nil {
		return
	}
	d.capture(ctx)
	ticker := time.NewTicker(sampleInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			d.capture(ctx)
		case report := <-d.completed:
			if err := d.saveCall(ctx, report); err != nil {
				logger.LogWarn("Dashboard could not record a completed call: %v", err)
			}
		}
	}
}

func (d *Dashboard) current() (overview, error) {
	list, err := d.getInstances()
	if err != nil {
		return overview{}, err
	}
	result := overview{
		Version: d.version, CapturedAt: time.Now(), HistoryAvailable: d.db != nil,
		Instances: make([]instanceRow, 0, len(list)),
	}
	for _, item := range list {
		row := instanceRow{
			ID: item.Id, Name: item.Name, CreatedAt: item.CreatedAt,
			Channels: []string{}, CallsEnabled: d.callsEnabled(item),
		}
		result.Totals.Total++
		switch {
		case item.Connected:
			row.State = "online"
			result.Totals.Online++
		case strings.TrimSpace(item.Jid) != "":
			row.State = "disconnected"
			result.Totals.Disconnected++
		default:
			row.State = "unpaired"
			result.Totals.Unpaired++
		}
		if strings.TrimSpace(item.Webhook) != "" {
			row.Channels = append(row.Channels, "Webhook")
		}
		for _, channel := range []struct{ name, value string }{
			{"WebSocket", item.WebSocketEnable}, {"RabbitMQ", item.RabbitmqEnable}, {"NATS", item.NatsEnable},
		} {
			if channel.value == "true" || channel.value == "enabled" || channel.value == "global" {
				row.Channels = append(row.Channels, channel.name)
			}
		}
		if len(row.Channels) != 0 {
			result.Totals.WithChannels++
		}
		if row.CallsEnabled {
			result.Totals.WithCalls++
			result.CallsAvailable = true
		}
		result.Instances = append(result.Instances, row)
	}
	sort.Slice(result.Instances, func(i, j int) bool {
		first, second := result.Instances[i], result.Instances[j]
		if !strings.EqualFold(first.Name, second.Name) {
			return strings.ToLower(first.Name) < strings.ToLower(second.Name)
		}
		return first.ID < second.ID
	})
	return result, nil
}

func (d *Dashboard) capture(ctx context.Context) {
	current, err := d.current()
	if err != nil {
		logger.LogWarn("Dashboard could not sample instance status: %v", err)
		return
	}
	sample := instanceSample{
		Scope: d.scope, Slot: current.CapturedAt.UTC().Truncate(sampleInterval), Captured: current.CapturedAt,
		Total: current.Totals.Total, Online: current.Totals.Online,
	}
	query, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	if err := d.db.WithContext(query).Clauses(clause.OnConflict{UpdateAll: true}).Create(&sample).Error; err != nil {
		logger.LogWarn("Dashboard could not save an instance sample: %v", err)
	}
}

func (d *Dashboard) saveCall(ctx context.Context, report pilot.CallReport) error {
	record := callRecord{
		Scope: d.scope, InstanceID: report.InstanceID, CallID: report.CallID,
		Direction: report.Direction, StartedAt: report.StartedAt, EndedAt: report.EndedAt,
	}
	if !report.ConnectedAt.IsZero() {
		record.ConnectedAt = &report.ConnectedAt
	}
	query, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	return d.db.WithContext(query).Clauses(clause.OnConflict{DoNothing: true}).Create(&record).Error
}

func periodPoints(period string, now time.Time) []historyPoint {
	if period == "24h" {
		start := time.Date(now.Year(), now.Month(), now.Day(), now.Hour(), 0, 0, 0, now.Location()).Add(-23 * time.Hour)
		points := make([]historyPoint, 24)
		for index := range points {
			at := start.Add(time.Duration(index) * time.Hour)
			points[index] = historyPoint{At: at, Until: at.Add(time.Hour), Label: at.Format("15:04")}
		}
		return points
	}
	days := 7
	if period == "30d" {
		days = 30
	}
	start := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location()).AddDate(0, 0, 1-days)
	points := make([]historyPoint, days)
	for index := range points {
		at := start.AddDate(0, 0, index)
		points[index] = historyPoint{At: at, Until: at.AddDate(0, 0, 1), Label: at.Format("02/01")}
	}
	return points
}

func pointAt(points []historyPoint, at time.Time) *historyPoint {
	index := sort.Search(len(points), func(i int) bool { return at.Before(points[i].Until) })
	if index == len(points) || at.Before(points[index].At) {
		return nil
	}
	return &points[index]
}

func (total *callTotals) add(record callRecord) {
	if record.Direction == "incoming" {
		total.Incoming++
	} else {
		total.Outgoing++
	}
	if record.ConnectedAt != nil {
		total.Connected++
		total.ConnectedSeconds += max(0, int64(record.EndedAt.Sub(*record.ConnectedAt)/time.Second))
	}
}

func (d *Dashboard) historical(ctx context.Context, period string, now time.Time) (history, error) {
	result := history{Range: period, Through: now, SampleIntervalMinutes: int(sampleInterval / time.Minute), Points: periodPoints(period, now)}
	result.From = result.Points[0].At
	db := d.db.WithContext(ctx)
	var samples []instanceSample
	if err := db.Where("scope = ? AND slot >= ? AND slot <= ?", d.scope, result.From, now).Order("slot").Find(&samples).Error; err != nil {
		return history{}, err
	}
	for _, sample := range samples {
		if point := pointAt(result.Points, sample.Captured); point != nil {
			point.Total, point.Online = sample.Total, sample.Online
			point.Samples++
		}
	}
	rows, err := db.Model(&callRecord{}).Select("started_at", "direction", "connected_at", "ended_at").
		Where("scope = ? AND started_at >= ? AND started_at <= ?", d.scope, result.From, now).Rows()
	if err != nil {
		return history{}, err
	}
	defer rows.Close()
	for rows.Next() {
		var call callRecord
		if err := rows.Scan(&call.StartedAt, &call.Direction, &call.ConnectedAt, &call.EndedAt); err != nil {
			return history{}, err
		}
		if point := pointAt(result.Points, call.StartedAt); point != nil {
			point.Calls.add(call)
			result.Calls.add(call)
		}
	}
	return result, rows.Err()
}
