-- 0003_refunds_and_callback_confirm.down.sql
DROP TABLE IF EXISTS `payment_refunds`;
ALTER TABLE `payments` DROP COLUMN `callback_confirmed`;
ALTER TABLE `payments` DROP COLUMN `refunded_cent`;
