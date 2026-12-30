-- 0001_init.up.sql
-- user-service 初始 Schema（与 GORM AutoMigrate 的 users 表一致，IF NOT EXISTS 允许与 AutoMigrate 双轨共存）

CREATE TABLE IF NOT EXISTS `users` (
  `id` bigint NOT NULL AUTO_INCREMENT,
  `phone` varchar(16) DEFAULT NULL,
  `password_hash` varchar(64) DEFAULT NULL,
  `salt` varchar(32) DEFAULT NULL,
  `nickname` varchar(64) DEFAULT NULL,
  `avatar` varchar(256) DEFAULT NULL,
  `created_at` datetime(3) DEFAULT NULL,
  `updated_at` datetime(3) DEFAULT NULL,
  `open_id` varchar(64) DEFAULT NULL,
  `role` varchar(16) DEFAULT 'user',
  PRIMARY KEY (`id`),
  UNIQUE KEY `idx_users_phone` (`phone`),
  UNIQUE KEY `idx_users_open_id` (`open_id`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;
