-- 0002_add_query_indexes.up.sql
-- 工单列表按上报人过滤（普通用户强制只看本人工单）

ALTER TABLE `work_orders` ADD INDEX `idx_work_orders_reporter_id` (`reporter_id`);
