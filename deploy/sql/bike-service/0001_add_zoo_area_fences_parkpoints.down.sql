-- 0001_add_zoo_area_fences_parkpoints.down.sql
-- 回滚：移除动物园商圈周边补充的围栏与还车点

DELETE FROM operation_fences WHERE id IN (4, 5);
DELETE FROM park_points WHERE id IN (9, 10, 11, 12, 13);
