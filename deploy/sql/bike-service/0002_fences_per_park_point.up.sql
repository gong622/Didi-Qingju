-- 0002_fences_per_park_point.up.sql
-- 运营区围栏改为「以每个还车点为中心的圆形围栏」（半径 500 米）：
-- 停用原有 5 个大围栏（保留记录，status=1），新增 13 个点围栏（id = 100 + 还车点序号）。
-- 幂等：UPDATE 天然幂等；INSERT 用 WHERE NOT EXISTS 防重。

UPDATE operation_fences SET status = 1 WHERE id IN (1, 2, 3, 4, 5);

INSERT INTO operation_fences (id, name, fence_type, center_lat, center_lng, radius_m, min_lat, min_lng, max_lat, max_lng, status)
SELECT 101, '省汇中心（农业路政七街口）运营区', 'circle', 34.786302, 113.687333, 500, 0, 0, 0, 0, 0
WHERE NOT EXISTS (SELECT 1 FROM (SELECT 1 FROM operation_fences WHERE id = 101) t);
INSERT INTO operation_fences (id, name, fence_type, center_lat, center_lng, radius_m, min_lat, min_lng, max_lat, max_lng, status)
SELECT 102, '富凯大厦运营区', 'circle', 34.786600, 113.687800, 500, 0, 0, 0, 0, 0
WHERE NOT EXISTS (SELECT 1 FROM (SELECT 1 FROM operation_fences WHERE id = 102) t);
INSERT INTO operation_fences (id, name, fence_type, center_lat, center_lng, radius_m, min_lat, min_lng, max_lat, max_lng, status)
SELECT 103, '农业路政七街口南运营区', 'circle', 34.783000, 113.687300, 500, 0, 0, 0, 0, 0
WHERE NOT EXISTS (SELECT 1 FROM (SELECT 1 FROM operation_fences WHERE id = 103) t);
INSERT INTO operation_fences (id, name, fence_type, center_lat, center_lng, radius_m, min_lat, min_lng, max_lat, max_lng, status)
SELECT 104, '关虎屯生活广场运营区', 'circle', 34.788000, 113.680000, 500, 0, 0, 0, 0, 0
WHERE NOT EXISTS (SELECT 1 FROM (SELECT 1 FROM operation_fences WHERE id = 104) t);
INSERT INTO operation_fences (id, name, fence_type, center_lat, center_lng, radius_m, min_lat, min_lng, max_lat, max_lng, status)
SELECT 105, '郑州动物园（花园路农业路）运营区', 'circle', 34.787300, 113.676500, 500, 0, 0, 0, 0, 0
WHERE NOT EXISTS (SELECT 1 FROM (SELECT 1 FROM operation_fences WHERE id = 105) t);
INSERT INTO operation_fences (id, name, fence_type, center_lat, center_lng, radius_m, min_lat, min_lng, max_lat, max_lng, status)
SELECT 106, '农业路经三路口运营区', 'circle', 34.786900, 113.697000, 500, 0, 0, 0, 0, 0
WHERE NOT EXISTS (SELECT 1 FROM (SELECT 1 FROM operation_fences WHERE id = 106) t);
INSERT INTO operation_fences (id, name, fence_type, center_lat, center_lng, radius_m, min_lat, min_lng, max_lat, max_lng, status)
SELECT 107, '政七街丰产路口运营区', 'circle', 34.791000, 113.687300, 500, 0, 0, 0, 0, 0
WHERE NOT EXISTS (SELECT 1 FROM (SELECT 1 FROM operation_fences WHERE id = 107) t);
INSERT INTO operation_fences (id, name, fence_type, center_lat, center_lng, radius_m, min_lat, min_lng, max_lat, max_lng, status)
SELECT 108, '东风渠滨河公园运营区', 'circle', 34.795000, 113.692000, 500, 0, 0, 0, 0, 0
WHERE NOT EXISTS (SELECT 1 FROM (SELECT 1 FROM operation_fences WHERE id = 108) t);
INSERT INTO operation_fences (id, name, fence_type, center_lat, center_lng, radius_m, min_lat, min_lng, max_lat, max_lng, status)
SELECT 109, '郑州动物园东门运营区', 'circle', 34.788100, 113.677500, 500, 0, 0, 0, 0, 0
WHERE NOT EXISTS (SELECT 1 FROM (SELECT 1 FROM operation_fences WHERE id = 109) t);
INSERT INTO operation_fences (id, name, fence_type, center_lat, center_lng, radius_m, min_lat, min_lng, max_lat, max_lng, status)
SELECT 110, '关虎屯地铁站运营区', 'circle', 34.786100, 113.680600, 500, 0, 0, 0, 0, 0
WHERE NOT EXISTS (SELECT 1 FROM (SELECT 1 FROM operation_fences WHERE id = 110) t);
INSERT INTO operation_fences (id, name, fence_type, center_lat, center_lng, radius_m, min_lat, min_lng, max_lat, max_lng, status)
SELECT 111, '正弘城（花园路东风路口）运营区', 'circle', 34.792800, 113.681000, 500, 0, 0, 0, 0, 0
WHERE NOT EXISTS (SELECT 1 FROM (SELECT 1 FROM operation_fences WHERE id = 111) t);
INSERT INTO operation_fences (id, name, fence_type, center_lat, center_lng, radius_m, min_lat, min_lng, max_lat, max_lng, status)
SELECT 112, '东风渠滨河公园东运营区', 'circle', 34.793900, 113.690800, 500, 0, 0, 0, 0, 0
WHERE NOT EXISTS (SELECT 1 FROM (SELECT 1 FROM operation_fences WHERE id = 112) t);
INSERT INTO operation_fences (id, name, fence_type, center_lat, center_lng, radius_m, min_lat, min_lng, max_lat, max_lng, status)
SELECT 113, '高林居茶艺餐厅（政七街店）运营区', 'circle', 34.786949, 113.687119, 500, 0, 0, 0, 0, 0
WHERE NOT EXISTS (SELECT 1 FROM (SELECT 1 FROM operation_fences WHERE id = 113) t);
