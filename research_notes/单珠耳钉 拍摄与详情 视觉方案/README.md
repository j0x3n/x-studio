# 单珠耳钉视觉调研笔记

2026-10-23。交付见 `reports/单珠耳钉 拍摄与详情 视觉方案.md`，逐案例事实、来源和截图文件名见本目录 `cases.json`。本轮并行研究任务未能启动，实际内容均由主代理在用户 Chrome 逐页核对；不将失败任务计为来源。

## 商品首图怎样让商品和数量更清楚

### Takeaway
主图先解释当前颜色的一对商品，三色和多规格另图说明。平整浅底可使针扣与珠体清楚，但品牌页的留白不应直接照搬到电商缩略图。

### Cited Findings
- 白底成对、露针扣：京润案例 02、MIKIMOTO 案例 09、阮仕案例 14；对应 [京润](https://detail.tmall.com/item.htm?id=604424214366)、[MIKIMOTO](https://www.mikimotoamerica.com/us_en/basic-stud-earrings-in-white-gold)、[阮仕](https://detail.tmall.com/item.htm?id=752491452653)。
- 三色各一对同盒展示：案例 01 [唯昕](https://detail.tmall.com/item.htm?id=754828166016)。两对同框且盒子较大的构图：案例 04 [自由诗](https://item.taobao.com/item.htm?id=922453807001)。
- 硬影暖台面与绿色促销图是不同反方向：案例 03 [karentiya](https://detail.tmall.com/item.htm?id=918012249918)、案例 05 [周六福](https://detail.tmall.com/item.htm?id=794941081606)。

### Inferences
这些是构图取舍的例子，不证明转化率。商品组宽 60–75% 是建议首轮试拍范围，没有做自动测量或用户实验。暖背景是否造成实物色偏需要中性参照核对，不能仅看网页图断言拍摄失真。

### Gaps
未确认用户售价和目标价格带，不能直接定位成高奢或低价促销。原图没有色卡、尺寸参照和背扣全貌；没有把第三方材质与售后承诺作为商品资料。

## 模特图怎样同时说明搭配和细节

### Takeaway
完整脸、肩部和衣领负责搭配；更近的耳侧负责佩戴细节。近景并不等于所有图片都裁去眼睛，两张要改变景别和姿势。

### Cited Findings
- 案例 08 [日常穿搭](https://www.xiaohongshu.com/explore/6a11c666000000003700ffef) 展示完整脸、上身和街景；案例 10 [Mejuri](https://mejuri.com/products/pearl-oversized-studs) 展示眼睛、耳侧与自然皮肤。
- 案例 12 [Ana Luisa](https://www.analuisa.com/products/pearl-stud-earrings-gold-pearl-studs/) 有耳侧与微笑半脸两个画面；案例 13 [Missoma](https://us.missoma.com/products/solid-gold-diamond-pearl-stud-earrings-9k-solid-gold) 在产品图旁安排耳侧和更远侧脸。
- 案例 06 [TASAKI销售人员笔记](https://www.xiaohongshu.com/explore/6ad9e2c80000000033008422)、案例 07 [青木](https://www.xiaohongshu.com/explore/6aafde8300000000120022d6) 用分格尺寸标注；07 实际为耳钩，不能当素钉实测依据。

### Inferences
方案建议采用视线高度机位、自然下巴和肩部，并把完整脸和细节分开；这些是为避免用户已指出的人体比例问题而作的设计，不是从网页图测出的真实镜头焦距。参考人像只研究构图，不将第三方身份加入模特库或生成参考。

### Gaps
不知道本商品珠径，因此佩戴图仍是示意；不能复制第三方笔记的数字或使用生成大小对照来冒充实测。案例 15 视频仅看当前帧与作者领型主题，未看完视频，且当前帧是负面搭配示范。

## 如何接到现有模板和复核

### Takeaway
先选摄影方向，再让生成、复核与导出共同使用同一套构图和光线要求。颜色对照与展示顺序尚需实现，不能把旧同系列模板视为已经支持。

### Cited Findings
- 本地 `main_hero_stone.json` 仍要求大量上部留白，源图为 1024×1536，同时导出方图；`main_hero_model.json` 仍是 closeup。
- 本地 `detail_wear.json` 配合 `creative/shots.go` 已按序区分完整脸半身与侧面近景；`detail_series.json` 是当前停用的同系列推荐。
- 详情图文分区参考案例 09、11、13、14；14 只抽样看了长详情中的参数与居中文字片段，未遍历全部长图。11、13 有额外钻石，只借版式和景别，不借商品结构。

### Inferences
建议 A 的浅底商品图配 B 的自然佩戴，C 限于一张氛围图。可比较 cream / editorial 本地排字，不全局改风格。需要新增显式颜色对照模板与合理展示顺序后才能落地整套；不能用生成的匹配商品填空。

### Gaps
没有修改代码、模板、场景或正式数据，没有真实 AI 调用或转化实验。待用户选择方向后再实现和试图；水晶专属模板另需代表商品与视觉方向，不能由耳钉样本直接推定。
