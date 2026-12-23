-- 只迁移原始台账和自动登记的同名设备，保留人工调整过的绑定。
UPDATE iot_devices AS d
JOIN (
    SELECT 'environment' AS kind, 'ENV-01' AS device, '大厅温湿度' AS old_name, 1 AS old_building, 1 AS old_floor,
           '1号楼大厅温湿度' AS new_name, 1 AS new_building, 1 AS new_floor
    UNION ALL SELECT 'environment', 'ENV-02', '走廊温湿度', 2, 3, '2号楼走廊温湿度', 2, 3
    UNION ALL SELECT 'environment', 'ENV-03', '3号楼电梯厅温湿度', 3, 1, '4号楼电梯厅温湿度', 4, 2
    UNION ALL SELECT 'environment', 'ENV-04', '5号楼活动室温湿度', 5, 2, '5号楼活动室温湿度', 5, 3
    UNION ALL SELECT 'environment', 'ENV-05', '8号楼配电室温湿度', 8, 1, '6号楼配电室温湿度', 6, 1
    UNION ALL SELECT 'environment', 'ENV-06', '12号楼水泵房温湿度', 12, 1, '7号楼水泵房温湿度', 7, 1
    UNION ALL SELECT 'environment', 'ENV-07', '18号楼顶层走廊温湿度', 18, 5, '8号楼顶层走廊温湿度', 8, 5
    UNION ALL SELECT 'environment', 'ENV-08', '24号楼大堂温湿度', 24, 1, '9号楼大厅温湿度', 9, 2
    UNION ALL SELECT 'meter', 'METER-01', '公共水电表', 6, 1, '3号楼公共水电表', 3, 1
    UNION ALL SELECT 'meter', 'METER-02', '3号楼水电总表', 3, 1, '5号楼水电总表', 5, 1
    UNION ALL SELECT 'meter', 'METER-03', '12号楼商业水电表', 12, 1, '7号楼商业水电表', 7, 2
    UNION ALL SELECT 'meter', 'METER-04', '24号楼公共水电表', 24, 1, '9号楼公共水电表', 9, 1
) AS m ON d.kind = m.kind AND d.device = m.device
SET d.name = m.new_name, d.building = m.new_building, d.floor = m.new_floor
WHERE (d.name = m.old_name AND d.building = m.old_building AND d.floor = m.old_floor)
   OR (d.name = d.device AND d.building = 0 AND d.floor = 0);
