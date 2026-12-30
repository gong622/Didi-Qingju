// Package redis 封装 go-redis 连接、分布式锁与 GEO 工具。
package redis

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"time"

	"github.com/redis/go-redis/v9"
)

// Config 连接配置（由服务 conf.Data.Redis 注入）
type Config struct {
	Addr         string        `json:"addr"`
	Password     string        `json:"password"`
	DB           int           `json:"db"`
	PoolSize     int           `json:"poolSize"`
	DialTimeout  time.Duration `json:"dialTimeout"`
	ReadTimeout  time.Duration `json:"readTimeout"`
	WriteTimeout time.Duration `json:"writeTimeout"`
}

// New 创建客户端
func New(c Config) (*redis.Client, error) {
	if c.DialTimeout <= 0 {
		c.DialTimeout = 3 * time.Second
	}
	if c.ReadTimeout <= 0 {
		c.ReadTimeout = 1 * time.Second
	}
	if c.WriteTimeout <= 0 {
		c.WriteTimeout = 1 * time.Second
	}
	cli := redis.NewClient(&redis.Options{
		Addr:         c.Addr,
		Password:     c.Password,
		DB:           c.DB,
		PoolSize:     c.PoolSize,
		DialTimeout:  c.DialTimeout,
		ReadTimeout:  c.ReadTimeout,
		WriteTimeout: c.WriteTimeout,
	})
	if err := cli.Ping(context.Background()).Err(); err != nil {
		return nil, fmt.Errorf("ping redis: %w", err)
	}
	return cli, nil
}

// --- 分布式锁 ---

const unlockScript = `if redis.call("GET", KEYS[1]) == ARGV[1] then return redis.call("DEL", KEYS[1]) else return 0 end`

// ErrLockNotHeld 释放/续期锁时锁已不属于当前持有者
var ErrLockNotHeld = errors.New("lock not held")

// Lock 分布式锁（SetNX + 唯一值 + Lua 安全释放）
type Lock struct {
	cli    *redis.Client
	key    string
	value  string
	expire time.Duration
}

// AcquireLock 获取锁；获取失败返回 nil, nil。
func AcquireLock(ctx context.Context, cli *redis.Client, key string, expire time.Duration) (*Lock, error) {
	value, err := randomLockValue()
	if err != nil {
		return nil, err
	}
	ok, err := cli.SetNX(ctx, key, value, expire).Result()
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, nil
	}
	return &Lock{cli: cli, key: key, value: value, expire: expire}, nil
}

// randomLockValue 生成随机锁值（避免使用可预测的时间戳，防止跨持有者误释放）
func randomLockValue() (string, error) {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("gen lock value: %w", err)
	}
	return hex.EncodeToString(b), nil
}

// Release 安全释放锁；仅当锁仍属于当前持有者时删除。
// 成功后句柄置为已释放状态，重复 Release 直接返回 ErrLockNotHeld。
func (l *Lock) Release(ctx context.Context) error {
	if l == nil {
		return nil
	}
	if l.value == "" {
		return ErrLockNotHeld
	}
	n, err := l.cli.Eval(ctx, unlockScript, []string{l.key}, l.value).Result()
	if err != nil {
		return err
	}
	if n == int64(0) {
		return ErrLockNotHeld
	}
	// 释放后清空句柄字段：防止持锁者误用已释放的锁做二次操作
	l.key, l.value = "", ""
	return nil
}

// --- GEO 封装（附近车辆等场景） ---

// GeoAdd 写入成员坐标
func GeoAdd(ctx context.Context, cli *redis.Client, key string, members ...redis.GeoLocation) error {
	ptrs := make([]*redis.GeoLocation, 0, len(members))
	for i := range members {
		ptrs = append(ptrs, &members[i])
	}
	return cli.GeoAdd(ctx, key, ptrs...).Err()
}

// GeoRadius 按坐标半径查询（默认升序）
func GeoRadius(ctx context.Context, cli *redis.Client, key string, lng, lat, radiusKm float64, count int) ([]redis.GeoLocation, error) {
	if count <= 0 {
		count = 20
	}
	locs, err := cli.GeoSearchLocation(ctx, key, &redis.GeoSearchLocationQuery{
		GeoSearchQuery: redis.GeoSearchQuery{
			Longitude:  lng,
			Latitude:   lat,
			Radius:     radiusKm,
			RadiusUnit: "km",
			Count:      count,
			Sort:       "ASC",
		},
		WithCoord: true,
		WithDist:  true,
	}).Result()
	return locs, err
}

// GeoRemove 移除成员
func GeoRemove(ctx context.Context, cli *redis.Client, key, member string) error {
	return cli.ZRem(ctx, key, member).Err()
}
