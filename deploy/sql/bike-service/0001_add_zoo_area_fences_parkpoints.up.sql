-- 0001_add_zoo_area_fences_parkpoints.up.sql
-- 在郑州动物园商圈周边补充运营区围栏与还车点（与 app/bike-service/internal/data/seed.go 保持一致）
-- 幂等：已存在同 ID 记录时跳过

INSERT INTO operation_fences (id, name, fence_type, center_lat, center_lng, radius_m, min_lat, min_lng, max_lat, max_lng, status)
SELECT 4, '关虎屯—动物园商圈运营区', 'circle', 34.787200, 113.678000, 900, 0, 0, 0, 0, 0
WHERE NOT EXISTS (SELECT 1 FROM operation_fences WHERE id = 4);

INSERT INTO operation_fences (id, name, fence_type, center_lat, center_lng, radius_m, min_lat, min_lng, max_lat, max_lng, status)
SELECT 5, '东风渠—经三路运营区', 'rect', 0, 0, 0, 34.788000, 113.688000, 34.796000, 113.700000, 0
WHERE NOT EXISTS (SELECT 1 FROM operation_fences WHERE id = 5);

INSERT INTO park_points (id, name, latitude, longitude, radius_m, status)
SELECT 9, '郑州动物园东门', 34.788100, 113.677500, 50, 0
WHERE NOT EXISTS (SELECT 1 FROM park_points WHERE id = 9);

INSERT INTO park_points (id, name, latitude, longitude, radius_m, status)
SELECT 10, '关虎屯地铁站', 34.786100, 113.680600, 50, 0
WHERE NOT EXISTS (SELECT 1 FROM park_points WHERE id = 10);

INSERT INTO park_points (id, name, latitude, longitude, radius_m, status)
SELECT 11, '正弘城（花园路东风路口）', 34.792800, 113.681000, 50, 0
WHERE NOT EXISTS (SELECT 1 FROM park_points WHERE id = 11);

INSERT INTO park_points (id, name, latitude, longitude, radius_m, status)
SELECT 12, '东风渠滨河公园东', 34.793900, 113.690800, 50, 0
WHERE NOT EXISTS (SELECT 1 FROM park_points WHERE id = 12);

INSERT INTO park_points (id, name, latitude, longitude, radius_m, status)
SELECT 13, '高林居茶艺餐厅（政七街店）', 34.786949, 113.687119, 50, 0
WHERE NOT EXISTS (SELECT 1 FROM park_points WHERE id = 13);
