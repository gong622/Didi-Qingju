// Package data MQTT consumer 单元测试。
package data

import (
	"context"
	"testing"

	"github.com/go-kratos/kratos/v2/log"

	"qingju-bike/app/bike-service/internal/biz"
)

// fakeMessage paho Message 测试桩
type fakeMessage struct {
	topic   string
	payload []byte
}

func (f *fakeMessage) Duplicate() bool   { return false }
func (f *fakeMessage) Qos() byte         { return 1 }
func (f *fakeMessage) Retained() bool    { return false }
func (f *fakeMessage) Topic() string     { return f.topic }
func (f *fakeMessage) MessageID() uint16 { return 1 }
func (f *fakeMessage) Payload() []byte   { return f.payload }
func (f *fakeMessage) Ack()              {}

// testLogHelper 输出到丢弃 writer 的日志助手
func testLogHelper() *log.Helper {
	return log.NewHelper(log.With(log.NewStdLogger(&discardLogger{}), "module", "test"))
}

type discardLogger struct{}

func (discardLogger) Write(p []byte) (int, error) { return len(p), nil }

// 编译期确认 biz.BikeUseCase 满足消费端上报接口
var _ StatusReporter = biz.NewBikeUseCase(nil, nil)

type memoryReporter struct {
	lastBikeNo string
	lastStatus int32
	lastLat    float64
	lastLng    float64
	err        error
}

func (m *memoryReporter) ReportLockStatus(ctx context.Context, bikeNo string, status int32, lat, lng float64) error {
	m.lastBikeNo = bikeNo
	m.lastStatus = status
	m.lastLat = lat
	m.lastLng = lng
	return m.err
}

func TestParseLockStatus(t *testing.T) {
	data := []byte(`{"bike_no":"B1001","status":1,"battery":86.5,"lat":31.2304,"lng":121.4737}`)
	bikeNo, status, lat, lng, err := parseLockStatus(data)
	if err != nil {
		t.Fatalf("parseLockStatus() error = %v, want nil", err)
	}
	if bikeNo != "B1001" {
		t.Errorf("bikeNo = %q, want %q", bikeNo, "B1001")
	}
	if status != 1 {
		t.Errorf("status = %d, want %d", status, 1)
	}
	if lat != 31.2304 {
		t.Errorf("lat = %v, want %v", lat, 31.2304)
	}
	if lng != 121.4737 {
		t.Errorf("lng = %v, want %v", lng, 121.4737)
	}
}

func TestParseLockStatusInvalid(t *testing.T) {
	if _, _, _, _, err := parseLockStatus([]byte("not-json")); err == nil {
		t.Errorf("parseLockStatus() error = nil, want non-nil for invalid JSON")
	}
}

func TestBikeNoFromTopic(t *testing.T) {
	tests := []struct {
		topic string
		want  string
	}{
		{"bike/lock/B2002/status", "B2002"},
		{"bike/lock/B2002/other", "B2002"},
		{"bike/lock", ""},
		{"", ""},
	}
	for _, tt := range tests {
		if got := bikeNoFromTopic(tt.topic); got != tt.want {
			t.Errorf("bikeNoFromTopic(%q) = %q, want %q", tt.topic, got, tt.want)
		}
	}
}

func TestOnMessageFallsBackToTopic(t *testing.T) {
	m := &MQTTConsumer{reporter: &memoryReporter{}, log: testLogHelper()}
	m.onMessage(nil, &fakeMessage{topic: "bike/lock/B3003/status", payload: []byte(`{"status":1,"lat":1.5,"lng":2.5}`)})
	r := m.reporter.(*memoryReporter)
	if r.lastBikeNo != "B3003" {
		t.Errorf("bikeNo = %q, want %q (fallback to topic)", r.lastBikeNo, "B3003")
	}
	if r.lastStatus != 1 || r.lastLat != 1.5 || r.lastLng != 2.5 {
		t.Errorf("status/lat/lng = %d/%v/%v, want 1/1.5/2.5", r.lastStatus, r.lastLat, r.lastLng)
	}
}

// 非法 payload（坏 JSON）必须跳过且不触发业务上报，消费循环不中断
func TestOnMessageInvalidPayloadSkipsReport(t *testing.T) {
	r := &memoryReporter{}
	m := &MQTTConsumer{reporter: r, log: testLogHelper()}
	m.onMessage(nil, &fakeMessage{topic: "bike/lock/B3001/status", payload: []byte("not-json")})
	m.onMessage(nil, &fakeMessage{topic: "bike/lock/B3001/status", payload: []byte(`[1,2,3]`)})
	if r.lastBikeNo != "" {
		t.Errorf("reporter must not be called on invalid payload, got bike %s", r.lastBikeNo)
	}
}

// 无 bike_no 且 topic 不可提取时跳过上报
func TestOnMessageNoBikeNoSkipsReport(t *testing.T) {
	r := &memoryReporter{}
	m := &MQTTConsumer{reporter: r, log: testLogHelper()}
	m.onMessage(nil, &fakeMessage{topic: "unknown/topic", payload: []byte(`{"status":1}`)})
	if r.lastBikeNo != "" {
		t.Errorf("reporter must not be called without bike_no, got bike %s", r.lastBikeNo)
	}
}

// 上报失败只记日志，不 panic、不影响后续消息处理
func TestOnMessageReporterErrorNotFatal(t *testing.T) {
	r := &memoryReporter{err: context.DeadlineExceeded}
	m := &MQTTConsumer{reporter: r, log: testLogHelper()}
	m.onMessage(nil, &fakeMessage{topic: "bike/lock/B3002/status", payload: []byte(`{"bike_no":"B3002","status":1}`)})
	if r.lastBikeNo != "B3002" {
		t.Errorf("reporter should be called once, got bike %q", r.lastBikeNo)
	}
}
