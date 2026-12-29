-- 0001_init.up.sql
-- payment-service 初始 Schema（与 GORM AutoMigrate 的 payments 表一致）

CREATE TABLE IF NOT EXISTS `payments` (
  `id` bigint NOT NULL AUTO_INCREMENT,
  `order_id` bigint DEFAULT NULL,
  `user_id` bigint DEFAULT NULL,
  `channel` varchar(16) DEFAULT NULL,
  `amount_cent` bigint DEFAULT NULL,
  `status` int DEFAULT NULL,
  `transaction_id` varchar(64) DEFAULT NULL,
  `created_at` datetime(3) DEFAULT NULL,
  `paid_at` datetime(3) DEFAULT NULL,
  `updated_at` datetime(3) DEFAULT NULL,
  `biz_type` varchar(16) DEFAULT 'order',
  PRIMARY KEY (`id`),
  KEY `idx_payments_order_id` (`order_id`),
  KEY `idx_payments_user_id` (`user_id`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;
