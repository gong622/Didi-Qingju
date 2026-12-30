// Package idgen 封装雪花算法分布式 ID 生成器（单例）。
package idgen

import (
	"fmt"
	"os"
	"strconv"
	"sync"

	"github.com/bwmarrin/snowflake"
)

// EnvWorkerID 多实例部署时区分节点的环境变量名（0~1023）
const EnvWorkerID = "QINGJU_WORKER_ID"

var (
	node    *snowflake.Node
	once    sync.Once
	initErr error
)

// Init 初始化节点（workerID 0~1023）；重复调用为幂等空操作。
func Init(workerID int64) error {
	once.Do(func() {
		node, initErr = snowflake.NewNode(workerID)
	})
	return initErr
}

// InitFromEnv 从环境变量 QINGJU_WORKER_ID 初始化节点（缺省 0）。
// 多实例部署必须为每个实例配置不同 workerID，否则同毫秒并发会生成重复 ID。
func InitFromEnv() error {
	workerID := int64(0)
	if s := os.Getenv(EnvWorkerID); s != "" {
		v, err := strconv.ParseInt(s, 10, 64)
		if err != nil || v < 0 || v > 1023 {
			return fmt.Errorf("invalid %s=%q (want int 0~1023)", EnvWorkerID, s)
		}
		workerID = v
	}
	return Init(workerID)
}

// Next 生成全局唯一 int64 ID；未初始化时按环境变量 QINGJU_WORKER_ID（缺省 0）初始化。
// 环境变量非法时快速失败（panic），避免带病生成撞 ID。
func Next() int64 {
	if node == nil {
		if err := InitFromEnv(); err != nil {
			panic(fmt.Sprintf("idgen init: %v", err))
		}
	}
	return node.Generate().Int64()
}
