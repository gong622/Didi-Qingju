-- 0001_init.up.sql
-- operation-service 初始 Schema（与 GORM AutoMigrate 的 work_orders 表一致）

CREATE TABLE IF NOT EXISTS `work_orders` (
  `id` bigint NOT NULL AUTO_INCREMENT,
  `bike_no` varchar(32) DEFAULT NULL,
  `type` int DEFAULT NULL,
  `status` int DEFAULT NULL,
  `reporter_id` bigint DEFAULT NULL,
  `handler_id` bigint DEFAULT NULL,
  `description` varchar(512) DEFAULT NULL,
  `created_at` datetime(3) DEFAULT NULL,
  `updated_at` datetime(3) DEFAULT NULL,
  PRIMARY KEY (`id`),
  KEY `idx_work_orders_bike_no` (`bike_no`),
  KEY `idx_work_orders_status` (`status`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;
