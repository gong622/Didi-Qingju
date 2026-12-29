-- 0001_init.up.sql
-- activity-service 初始 Schema（与 GORM AutoMigrate 的 coupons / user_coupons / ride_card_products / card_orders / user_ride_cards 表一致）

CREATE TABLE IF NOT EXISTS `coupons` (
  `id` bigint NOT NULL AUTO_INCREMENT,
  `title` varchar(64) DEFAULT NULL,
  `amount_cent` bigint DEFAULT NULL,
  `threshold_cent` bigint DEFAULT NULL,
  `valid_days` bigint DEFAULT NULL,
  `stock` bigint DEFAULT NULL,
  `created_at` datetime(3) DEFAULT NULL,
  `updated_at` datetime(3) DEFAULT NULL,
  PRIMARY KEY (`id`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

CREATE TABLE IF NOT EXISTS `user_coupons` (
  `id` bigint NOT NULL AUTO_INCREMENT,
  `coupon_id` bigint DEFAULT NULL,
  `user_id` bigint DEFAULT NULL,
  `status` int DEFAULT NULL,
  `expire_at` datetime(3) DEFAULT NULL,
  PRIMARY KEY (`id`),
  KEY `idx_user_coupons_coupon_id` (`coupon_id`),
  KEY `idx_user_coupons_user_id` (`user_id`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

CREATE TABLE IF NOT EXISTS `ride_card_products` (
  `id` bigint NOT NULL AUTO_INCREMENT,
  `code` varchar(32) DEFAULT NULL,
  `title` varchar(64) DEFAULT NULL,
  `price_cent` bigint DEFAULT NULL,
  `original_price_cent` bigint DEFAULT NULL,
  `valid_days` bigint DEFAULT NULL,
  `ride_count` bigint DEFAULT NULL,
  `free_minutes` bigint DEFAULT NULL,
  `overtime_discount_pct` bigint DEFAULT NULL,
  `description` varchar(128) DEFAULT NULL,
  `tag` varchar(16) DEFAULT NULL,
  `status` int DEFAULT NULL,
  `created_at` datetime(3) DEFAULT NULL,
  `updated_at` datetime(3) DEFAULT NULL,
  PRIMARY KEY (`id`),
  UNIQUE KEY `idx_ride_card_products_code` (`code`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

CREATE TABLE IF NOT EXISTS `card_orders` (
  `id` bigint NOT NULL AUTO_INCREMENT,
  `user_id` bigint DEFAULT NULL,
  `product_id` bigint DEFAULT NULL,
  `amount_cent` bigint DEFAULT NULL,
  `status` int DEFAULT NULL,
  `payment_id` bigint DEFAULT NULL,
  `created_at` datetime(3) DEFAULT NULL,
  `updated_at` datetime(3) DEFAULT NULL,
  PRIMARY KEY (`id`),
  KEY `idx_card_orders_user_id` (`user_id`),
  KEY `idx_card_orders_status` (`status`),
  KEY `idx_card_orders_payment_id` (`payment_id`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

CREATE TABLE IF NOT EXISTS `user_ride_cards` (
  `id` bigint NOT NULL AUTO_INCREMENT,
  `user_id` bigint DEFAULT NULL,
  `product_id` bigint DEFAULT NULL,
  `card_order_id` bigint DEFAULT NULL,
  `ride_count` bigint DEFAULT NULL,
  `remain_count` bigint DEFAULT NULL,
  `status` int DEFAULT NULL,
  `start_at` datetime(3) DEFAULT NULL,
  `expire_at` datetime(3) DEFAULT NULL,
  PRIMARY KEY (`id`),
  KEY `idx_user_ride_cards_user_id` (`user_id`),
  KEY `idx_user_ride_cards_status` (`status`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;
