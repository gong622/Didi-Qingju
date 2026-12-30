-- 0002_add_query_indexes.up.sql
-- 高频查询复合索引：MQTT 车锁守卫每次上报按 bike_no+status 查活动订单

ALTER TABLE `orders` ADD INDEX `idx_orders_bike_no_status` (`bike_no`, `status`);
