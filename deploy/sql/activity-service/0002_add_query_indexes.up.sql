-- 0002_add_query_indexes.up.sql
-- 用户券列表按 user_id+status 过滤

ALTER TABLE `user_coupons` ADD INDEX `idx_user_coupons_user_status` (`user_id`, `status`);
