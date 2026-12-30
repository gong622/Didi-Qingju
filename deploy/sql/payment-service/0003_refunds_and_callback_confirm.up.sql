-- 0003_refunds_and_callback_confirm.up.sql
-- ① 退款流水表（部分退款明细可追溯）；② payments 增加累计退款与回调确认标记
-- 存量已退款支付单（骨架期全额退款语义）回填 refunded_cent = amount_cent

CREATE TABLE IF NOT EXISTS `payment_refunds` (
  `id` bigint NOT NULL,
  `payment_id` bigint DEFAULT NULL,
  `amount_cent` bigint DEFAULT NULL,
  `status` int DEFAULT NULL,
  `reason` varchar(255) DEFAULT NULL,
  `created_at` datetime(3) DEFAULT NULL,
  PRIMARY KEY (`id`),
  KEY `idx_payment_refunds_payment_id` (`payment_id`),
  KEY `idx_payment_refunds_status` (`status`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

ALTER TABLE `payments` ADD COLUMN `refunded_cent` bigint DEFAULT 0;
ALTER TABLE `payments` ADD COLUMN `callback_confirmed` tinyint(1) DEFAULT 0;
UPDATE `payments` SET `refunded_cent` = `amount_cent` WHERE `status` = 3 AND `refunded_cent` = 0;
