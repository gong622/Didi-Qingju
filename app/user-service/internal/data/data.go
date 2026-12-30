// Package data 数据访问层：数据库连接与仓储实现。
package data

import (
	"context"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/go-kratos/kratos/v2/log"
	goro "github.com/redis/go-redis/v9"
	"gorm.io/gorm"

	"qingju-bike/app/user-service/internal/biz"
	"qingju-bike/app/user-service/internal/conf"
	pkgmysql "qingju-bike/pkg/database/mysql"
	pkgredis "qingju-bike/pkg/database/redis"
)

// UserPO 用户表模型（表 users）
type UserPO struct {
	ID           int64   `gorm:"primaryKey"`
	Phone        string  `gorm:"uniqueIndex;size:16"`
	PasswordHash string  `gorm:"size:64"`
	Salt         string  `gorm:"size:32"`
	Nickname     string  `gorm:"size:64"`
	Avatar       string  `gorm:"size:256"`
	OpenID       *string `gorm:"uniqueIndex;size:64"`  // 微信 openid；非微信用户为 NULL（空串会撞唯一索引）
	Role         string  `gorm:"size:16;default:user"` // user 普通用户 / admin 管理员
	CreatedAt    time.Time
	UpdatedAt    time.Time
}

func (UserPO) TableName() string { return "users" }

// Data 数据层依赖集合
type Data struct {
	db    *gorm.DB
	redis *goro.Client
	log   *log.Helper
}

// NewData 打开 MySQL / Redis 连接并建表；Redis 未配置时保持 nil。
func NewData(c *conf.Data, logger log.Logger) (*Data, func(), error) {
	logHelper := log.NewHelper(log.With(logger, "module", "data"))
	if c == nil || c.Database == nil || c.Database.Source == "" {
		return nil, func() {}, fmt.Errorf("data.database.source is empty, check configs")
	}
	db, err := pkgmysql.New(pkgmysql.Config{
		DSN:             c.Database.Source,
		MaxOpenConns:    int(c.Database.MaxOpenConns),
		MaxIdleConns:    int(c.Database.MaxIdleConns),
		ConnMaxLifetime: time.Hour,
		Debug:           c.Database.Debug,
	})
	if err != nil {
		return nil, func() {}, err
	}
	if err := db.AutoMigrate(&UserPO{}); err != nil {
		return nil, func() {}, fmt.Errorf("auto migrate users: %w", err)
	}
	// 演示管理员仅允许非生产环境自动播种，防止生产库出现弱口令管理员
	if !strings.EqualFold(os.Getenv("APP_ENV"), "prod") {
		if err := seedAdminUser(db, logHelper); err != nil {
			return nil, func() {}, fmt.Errorf("seed admin user: %w", err)
		}
	}
	cleanup := func() {
		if sqlDB, err := db.DB(); err == nil {
			_ = sqlDB.Close()
		}
	}
	d := &Data{db: db, log: logHelper}
	if c.Redis != nil && c.Redis.Addr != "" {
		cli, err := pkgredis.New(pkgredis.Config{
			Addr:     c.Redis.Addr,
			Password: c.Redis.Password,
			DB:       int(c.Redis.Db),
			PoolSize: int(c.Redis.PoolSize),
		})
		if err != nil {
			// Redis 属弱依赖：记录日志不阻断启动
			logHelper.Warnf("redis disabled: %v", err)
		} else {
			d.redis = cli
			cleanup = func() {
				_ = cli.Close()
				if sqlDB, err := db.DB(); err == nil {
					_ = sqlDB.Close()
				}
			}
		}
	}
	return d, cleanup, nil
}

// --- UserRepo 实现 ---

// userRepository biz.UserRepo 的 GORM 实现
type userRepository struct {
	data *Data
}

// NewUserRepo 构造用户仓储
func NewUserRepo(data *Data) biz.UserRepo {
	return &userRepository{data: data}
}

func toPO(u *biz.User) *UserPO {
	var openID *string
	if u.OpenID != "" {
		openID = &u.OpenID
	}
	return &UserPO{
		ID:           u.ID,
		Phone:        u.Phone,
		PasswordHash: u.PasswordHash,
		Salt:         u.Salt,
		Nickname:     u.Nickname,
		Avatar:       u.Avatar,
		OpenID:       openID,
		Role:         u.Role,
	}
}

func toBiz(po *UserPO) *biz.User {
	u := &biz.User{
		ID:           po.ID,
		Phone:        po.Phone,
		PasswordHash: po.PasswordHash,
		Salt:         po.Salt,
		Nickname:     po.Nickname,
		Avatar:       po.Avatar,
		Role:         po.Role,
		CreatedAt:    po.CreatedAt,
		UpdatedAt:    po.UpdatedAt,
	}
	if po.OpenID != nil {
		u.OpenID = *po.OpenID
	}
	return u
}

func (r *userRepository) Save(ctx context.Context, u *biz.User) error {
	return r.data.db.WithContext(ctx).Create(toPO(u)).Error
}

func (r *userRepository) FindByID(ctx context.Context, id int64) (*biz.User, error) {
	var po UserPO
	if err := r.data.db.WithContext(ctx).First(&po, "id = ?", id).Error; err != nil {
		return nil, err
	}
	return toBiz(&po), nil
}

func (r *userRepository) FindByPhone(ctx context.Context, phone string) (*biz.User, error) {
	var po UserPO
	if err := r.data.db.WithContext(ctx).First(&po, "phone = ?", phone).Error; err != nil {
		return nil, err
	}
	return toBiz(&po), nil
}

func (r *userRepository) FindByOpenID(ctx context.Context, openID string) (*biz.User, error) {
	if openID == "" {
		return nil, gorm.ErrRecordNotFound
	}
	var po UserPO
	if err := r.data.db.WithContext(ctx).First(&po, "open_id = ?", openID).Error; err != nil {
		return nil, err
	}
	return toBiz(&po), nil
}

func (r *userRepository) Update(ctx context.Context, u *biz.User) error {
	return r.data.db.WithContext(ctx).Model(&UserPO{}).
		Where("id = ?", u.ID).
		Updates(map[string]interface{}{
			"nickname": u.Nickname,
			"avatar":   u.Avatar,
		}).Error
}
