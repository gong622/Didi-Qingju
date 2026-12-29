-- 0002_add_query_indexes.down.sql
ALTER TABLE `orders` DROP INDEX `idx_orders_bike_no_status`;
