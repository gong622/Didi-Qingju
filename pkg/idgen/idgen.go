// Package idgen 封装雪花算法分布式 ID 生成器（单例）。
package idgen

import (
	"sync"

	"github.com/bwmarrin/snowflake"
)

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

// Next 生成全局唯一 int64 ID；未初始化时默认以 workerID=0 初始化。
func Next() int64 {
	if node == nil {
		_ = Init(0)
	}
	return node.Generate().Int64()
}
