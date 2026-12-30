-- 0001_init.up.sql
-- order-service 初始 Schema（与 GORM AutoMigrate 的 orders / operation_settings 表一致）

CREATE TABLE IF NOT EXISTS `orders` (
  `id` bigint NOT NULL AUTO_INCREMENT,
  `user_id` bigint DEFAULT NULL,
  `bike_no` varchar(32) DEFAULT NULL,
  `status` int DEFAULT NULL,
  `start_latitude` double DEFAULT NULL,
  `start_longitude` double DEFAULT NULL,
  `end_latitude` double DEFAULT NULL,
  `end_longitude` double DEFAULT NULL,
  `start_time` datetime(3) DEFAULT NULL,
  `end_time` datetime(3) DEFAULT NULL,
  `duration_minutes` bigint DEFAULT NULL,
  `fee_cent` bigint DEFAULT NULL,
  `created_at` datetime(3) DEFAULT NULL,
  `updated_at` datetime(3) DEFAULT NULL,
  `pay_status` int DEFAULT NULL,
  `payment_id` bigint DEFAULT NULL,
  `discount_cent` bigint DEFAULT NULL,
  `user_coupon_id` bigint DEFAULT NULL,
  `handling_fee_cent` bigint DEFAULT NULL,
  `ride_card_id` bigint DEFAULT NULL,
  PRIMARY KEY (`id`),
  KEY `idx_orders_user_id` (`user_id`),
  KEY `idx_orders_status` (`status`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

CREATE TABLE IF NOT EXISTS `operation_settings` (
  `key` varchar(64) NOT NULL,
  `value` text,
  `updated_at` datetime(3) DEFAULT NULL,
  PRIMARY KEY (`key`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;
