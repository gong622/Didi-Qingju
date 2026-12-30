-- 0002_add_query_indexes.up.sql
-- 押金在存查询（FindLatestDeposit，开锁强校验路径）复合索引

ALTER TABLE `payments` ADD INDEX `idx_payments_user_biz_status` (`user_id`, `biz_type`, `status`);
