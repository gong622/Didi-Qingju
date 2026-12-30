-- 0002_add_query_indexes.down.sql
ALTER TABLE `work_orders` DROP INDEX `idx_work_orders_reporter_id`;
