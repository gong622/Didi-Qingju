// Package data 数据访问层：演示数据种子。
package data

import (
	"gorm.io/gorm"

	"github.com/go-kratos/kratos/v2/log"

	"qingju-bike/pkg/auth"
	"qingju-bike/pkg/idgen"
	"qingju-bike/pkg/utils"
)

// seedAdminUser 确保存在演示管理员账号（骨架期联调用，幂等）。
// 账号：13800000000 / admin123
func seedAdminUser(db *gorm.DB, logHelper *log.Helper) error {
	var count int64
	if err := db.Model(&UserPO{}).Where("role = ?", auth.RoleAdmin).Count(&count).Error; err != nil {
		return err
	}
	if count > 0 {
		return nil
	}
	salt, err := utils.RandomToken(16)
	if err != nil {
		return err
	}
	po := UserPO{
		ID:           idgen.Next(),
		Phone:        "13800000000",
		PasswordHash: utils.HashPassword("admin123", salt),
		Salt:         salt,
		Nickname:     "管理员",
		Role:         auth.RoleAdmin,
	}
	if err := db.Create(&po).Error; err != nil {
		return err
	}
	logHelper.Infof("seed admin user, id=%d phone=%s", po.ID, po.Phone)
	return nil
}
