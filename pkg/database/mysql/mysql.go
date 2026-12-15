// Package mysql 封装 GORM 连接与分页工具。
package mysql

import (
	"fmt"
	"time"

	"gorm.io/driver/mysql"
	"gorm.io/gorm"
	gormlogger "gorm.io/gorm/logger"
)

// Config 连接配置（由服务 conf.Data.Database 注入）
type Config struct {
	DSN             string        `json:"dsn"`
	MaxOpenConns    int           `json:"maxOpenConns"`
	MaxIdleConns    int           `json:"maxIdleConns"`
	ConnMaxLifetime time.Duration `json:"connMaxLifetime"`
	Debug           bool          `json:"debug"`
}

// New 打开 GORM 连接
func New(c Config) (*gorm.DB, error) {
	logLevel := gormlogger.Warn
	if c.Debug {
		logLevel = gormlogger.Info
	}
	if c.MaxOpenConns <= 0 {
		c.MaxOpenConns = 20
	}
	if c.MaxIdleConns <= 0 {
		c.MaxIdleConns = 5
	}
	if c.ConnMaxLifetime <= 0 {
		c.ConnMaxLifetime = time.Hour
	}
	db, err := gorm.Open(mysql.Open(c.DSN), &gorm.Config{
		Logger: gormlogger.Default.LogMode(logLevel),
	})
	if err != nil {
		return nil, fmt.Errorf("open mysql: %w", err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		return nil, fmt.Errorf("get sql db: %w", err)
	}
	sqlDB.SetMaxOpenConns(c.MaxOpenConns)
	sqlDB.SetMaxIdleConns(c.MaxIdleConns)
	sqlDB.SetConnMaxLifetime(c.ConnMaxLifetime)
	return db, nil
}

// Page 分页参数
type Page struct {
	Num  int // 页码，从 1 开始
	Size int // 每页条数
}

// Offset 计算 GORM Offset
func (p Page) Offset() int {
	if p.Num <= 0 {
		p.Num = 1
	}
	if p.Size <= 0 {
		p.Size = 20
	}
	return (p.Num - 1) * p.Size
}

// Limit 计算 GORM Limit
func (p Page) Limit() int {
	if p.Size <= 0 {
		return 20
	}
	return p.Size
}
