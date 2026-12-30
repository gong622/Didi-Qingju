-- 0002_fences_per_park_point.down.sql
-- 回滚：移除按还车点生成的围栏，重新启用原有 5 个大围栏

DELETE FROM operation_fences WHERE id BETWEEN 101 AND 113;
UPDATE operation_fences SET status = 0 WHERE id IN (1, 2, 3, 4, 5);
