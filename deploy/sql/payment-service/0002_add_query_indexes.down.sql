-- 0002_add_query_indexes.down.sql
ALTER TABLE `payments` DROP INDEX `idx_payments_user_biz_status`;
