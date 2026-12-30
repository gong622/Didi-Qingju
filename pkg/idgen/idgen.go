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
	nodeOnce sync.Once
	node     *snowflake.Node
	initErr  error
)

// workerIDFromEnv 读取 QINGJU_WORKER_ID（缺省 0），非法值返回错误。
// 多实例部署必须为每个实例配置不同 workerID，否则同毫秒并发会生成重复 ID。
func workerIDFromEnv() (int64, error) {
	workerID := int64(0)
	if s := os.Getenv(EnvWorkerID); s != "" {
		v, err := strconv.ParseInt(s, 10, 64)
		if err != nil || v < 0 || v > 1023 {
			return 0, fmt.Errorf("invalid %s=%q (want int 0~1023)", EnvWorkerID, s)
		}
		workerID = v
	}
	return workerID, nil
}

// Init 初始化节点（workerID 0~1023）；重复调用为幂等空操作。
func Init(workerID int64) error {
	nodeOnce.Do(func() {
		node, initErr = snowflake.NewNode(workerID)
	})
	return initErr
}

// InitFromEnv 从环境变量 QINGJU_WORKER_ID 初始化节点（缺省 0）。
func InitFromEnv() error {
	workerID, err := workerIDFromEnv()
	if err != nil {
		return err
	}
	return Init(workerID)
}

// Next 生成全局唯一 int64 ID；未初始化时按环境变量 QINGJU_WORKER_ID（缺省 0）初始化。
// node/initErr 的读写全部收敛在 once.Do 内（sync.Once 保证完成后可见），
// 环境变量非法时快速失败（panic），避免带病生成撞 ID。
func Next() int64 {
	nodeOnce.Do(func() {
		workerID, err := workerIDFromEnv()
		if err != nil {
			initErr = err
			return
		}
		node, initErr = snowflake.NewNode(workerID)
	})
	if initErr != nil {
		panic(fmt.Sprintf("idgen init: %v", initErr))
	}
	return node.Generate().Int64()
}
