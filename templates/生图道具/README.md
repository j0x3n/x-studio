# 内置道具

props 模块启动时读这里的 `*.json`，按道具名（`shop_id IS NULL`）检查库里是否已存在，不存在才插入，已有的不覆盖（用户在道具库里改过的以库为准）。每个文件一个道具：`{"key","name","kind","description","size_cm"}`。

| 文件 | 名称 | 种类 | 尺寸 (cm) | 说明 |
|---|---|---|---|---|
| `01_velvet_tray_brown.json` | 深棕麂皮首饰托盘 | 盒子托盘 (`container`) | 18×14×2.5 | 深棕超细麂皮绒托盘 + 米白罗纹包边，专柜微距 |
| `02_obsidian_mirror_slab.json` | 黑曜石抛光镜面台 | 桌面台面 (`table`) | 22×16×1.2 | 纯黑高抛光镜面台，映出柔和倒影 |
| `03_navy_velvet_pad.json` | 午夜蓝丝绒首饰垫 | 盒子托盘 (`container`) | 16×16×1.8 | 深海午夜蓝哑光丝绒展示垫 |
| `04_warm_grey_suede_board.json` | 暖灰米色麂皮台板 | 桌面台面 (`table`) | 24×18×1.5 | 温润暖灰米色哑光麂皮绒平铺台板 |
| `05_travertine_plinth.json` | 米白洞石几何方台 | 桌面台面 (`table`) | 14×14×3 | 天然米白罗马洞石正方体展示底座 |
| `06_travertine_arch.json` | 罗马洞石微拱立牌 | 小摆件 (`ornament`) | 10×3.5×12 | 米白洞石极简半圆拱门阶梯后景摆件 |
| `07_champagne_silk_drape.json` | 香槟米白重磅真丝布 | 布料 (`fabric`) | 35×28×2 | 重磅香槟米白桑蚕丝缎面柔和褶皱布料 |
| `08_suede_round_pillow.json` | 浅米麂皮圆饼首饰枕 | 盒子托盘 (`container`) | 8.5×8.5×2.2 | 浅米哑光麂皮绒迷你圆形首饰软枕 |
| `09_walnut_velvet_tray.json` | 黑胡桃木嵌绒首饰盘 | 盒子托盘 (`container`) | 16×12×2 | 北美黑胡桃木窄边框 + 浅暖灰麂皮绒内衬首饰盘 |
| `10_water_ripple_glass.json` | 水波纹冰晶玻璃托台 | 桌面台面 (`table`) | 15×15×2.5 | 高透水波纹艺术玻璃方砖，折射灵动水光 |
| `11_mother_of_pearl_dish.json` | 天然珍珠母贝首饰碟 | 盒子托盘 (`container`) | 11×9.5×1.2 | 天然打磨珍珠母贝弧形浅碟 |
| `12_cool_grey_slate.json` | 冷灰哑光青石台板 | 桌面台面 (`table`) | 26×20×1.8 | 中灰哑光天然青石板台面 |
| `13_white_linen_cloth.json` | 本白粗纺亚麻布 | 布料 (`fabric`) | 32×25×1.5 | 洗水软化本白色天然粗纺亚麻布 |
| `14_ivory_catalog_sheet.json` | 米白特种纹理画册页 | 背景板 (`backdrop`) | 28×21×0.5 | 厚实哑光米白特种棉纸画册内页 |
