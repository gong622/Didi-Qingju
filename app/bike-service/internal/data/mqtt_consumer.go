package data

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"time"

	pahomqtt "github.com/eclipse/paho.mqtt.golang"
	"github.com/go-kratos/kratos/v2/log"

	"qingju-bike/app/bike-service/internal/conf"
)

// StatusReporter 车锁上报接口（biz.BikeUseCase 满足，走带守卫的 ReportLockStatus）
type StatusReporter interface {
	ReportLockStatus(ctx context.Context, bikeNo string, status int32, lat, lng float64) error
}

// MQTTConsumer 车锁 MQTT 上报消费者，实现 kratos Service 生命周期。
// 弱依赖：broker 不可达仅告警降级，不影响服务启动（与 Kafka 封装约定一致）。
type MQTTConsumer struct {
	client   pahomqtt.Client
	reporter StatusReporter
	topic    string
	log      *log.Helper
	subCh    chan struct{} // 订阅就绪信号
	subOnce  sync.Once
}

// NewMQTTConsumer 构造消费者；data.mqtt.addr 为空时返回 nil（未启用，调用方跳过注册）。
func NewMQTTConsumer(c *conf.Data, reporter StatusReporter, logger log.Logger) (*MQTTConsumer, error) {
	if c == nil || c.Mqtt == nil || c.Mqtt.GetAddr() == "" {
		return nil, nil
	}
	logHelper := log.NewHelper(log.With(logger, "module", "data/mqtt"))
	mqtt := c.Mqtt
	topic := mqtt.GetTopic()
	if topic == "" {
		topic = "bike/lock/+/status"
	}
	clientID := mqtt.GetClientId()
	if clientID == "" {
		clientID = fmt.Sprintf("qingju-bike-%d", time.Now().UnixMilli())
	}
	mc := &MQTTConsumer{
		reporter: reporter,
		topic:    topic,
		log:      logHelper,
		subCh:    make(chan struct{}),
	}
	opts := pahomqtt.NewClientOptions().
		AddBroker(fmt.Sprintf("tcp://%s", mqtt.GetAddr())).
		SetClientID(clientID).
		SetUsername(mqtt.GetUsername()).
		SetPassword(mqtt.GetPassword()).
		SetCleanSession(true).
		SetAutoReconnect(true).
		SetConnectTimeout(10 * time.Second).
		// 订阅放在 OnConnect 内：连接建立后才执行，断线重连后自动重订阅
		SetOnConnectHandler(func(cli pahomqtt.Client) {
			logHelper.Infof("mqtt connected, subscribing topic %s", topic)
			if token := cli.Subscribe(topic, 1, mc.onMessage); token.Wait() && token.Error() != nil {
				logHelper.Warnf("mqtt subscribe %s failed: %v", topic, token.Error())
				return
			}
			mc.markSubscribed()
			logHelper.Infof("mqtt subscribed topic %s", topic)
		}).
		SetConnectionLostHandler(func(_ pahomqtt.Client, err error) {
			logHelper.Warnf("mqtt connection lost: %v", err)
		})
	mc.client = pahomqtt.NewClient(opts)
	return mc, nil
}

// markSubscribed 通知 Start 订阅已就绪（幂等，重连时重复调用安全）
func (m *MQTTConsumer) markSubscribed() {
	m.subOnce.Do(func() { close(m.subCh) })
}

// Start 连接 broker；订阅在 OnConnect 回调内完成。连接失败仅告警，不阻断服务启动。
func (m *MQTTConsumer) Start(_ context.Context) error {
	if m == nil || m.client == nil {
		return nil
	}
	if token := m.client.Connect(); !token.WaitTimeout(12*time.Second) || token.Error() != nil {
		m.log.Warnf("mqtt broker unreachable, disabled: %v", token.Error())
		return nil
	}
	select {
	case <-m.subCh:
		m.log.Infof("mqtt consumer started, topic=%s", m.topic)
	case <-time.After(5 * time.Second):
		m.log.Warnf("mqtt subscribe not confirmed within 5s, topic=%s", m.topic)
	}
	return nil
}

// Stop 断开 broker 连接
func (m *MQTTConsumer) Stop(_ context.Context) error {
	if m == nil || m.client == nil {
		return nil
	}
	m.client.Disconnect(250)
	m.log.Info("mqtt consumer stopped")
	return nil
}

// onMessage 收到上报消息：解析 JSON，bike_no 缺失时从 topic bike/lock/{no}/status 兜底提取
func (m *MQTTConsumer) onMessage(_ pahomqtt.Client, msg pahomqtt.Message) {
	bikeNo, status, lat, lng, err := parseLockStatus(msg.Payload())
	if err != nil {
		m.log.Warnf("mqtt payload parse failed (topic=%s): %v", msg.Topic(), err)
		return
	}
	if bikeNo == "" {
		bikeNo = bikeNoFromTopic(msg.Topic())
	}
	if bikeNo == "" {
		m.log.Warnf("mqtt message without bike_no (topic=%s)", msg.Topic())
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := m.reporter.ReportLockStatus(ctx, bikeNo, status, lat, lng); err != nil {
		m.log.Warnf("report status bike %s (topic=%s): %v", bikeNo, msg.Topic(), err)
	}
}

// lockStatusPayload 车锁上报消息体
type lockStatusPayload struct {
	BikeNo  string  `json:"bike_no"`
	Status  int32   `json:"status"` // 缺省 0（可骑行）
	Battery float64 `json:"battery"`
	Lat     float64 `json:"lat"`
	Lng     float64 `json:"lng"`
}

// parseLockStatus 解析上报 JSON
func parseLockStatus(data []byte) (bikeNo string, status int32, lat, lng float64, err error) {
	var p lockStatusPayload
	if err = json.Unmarshal(data, &p); err != nil {
		return "", 0, 0, 0, err
	}
	return p.BikeNo, p.Status, p.Lat, p.Lng, nil
}

// bikeNoFromTopic 从 topic 提取车辆编号：bike/lock/{no}/status → {no}
func bikeNoFromTopic(topic string) string {
	parts := strings.Split(strings.TrimSpace(topic), "/")
	if len(parts) >= 3 {
		return parts[2]
	}
	return ""
}
