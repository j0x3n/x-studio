# 生图模板

2026-10-23 拍摄规则更新：耳饰、项链、腕饰、戒指、发饰分别使用自己的整体／局部景别；发饰支持 `head`，后脑款不强求正脸。新图的 `photography` 冻结拍摄要求和佩戴位置，`display_order` 冻结详情顺序，生成、复核、预览和导出保持一致，历史套装保留原要求与顺序。

新增 `detail_variants`（d6，`none`）：2–12 个规格各有名称和独立实拍时默认加入，直接本地排版，不调 AI、不占额度。明确选择却缺图时按原有预检处理；单款或不完整资料不成为默认开工门槛。每格来源与画面哈希保存在 `detail_layout.variants`，不混用其他颜色，不接受 AI 画面；完整图同画框展示，不暗示实物等大或统一售卖数量。新详情按首屏、规格对照、佩戴、细节、参数、鉴别、包装、保养售后、关于我们排序，缺依据仍可略过。品类矩阵和补充参考见 `reports/饰品品类拍法补充.md`。

creative 模块启动时从这里读模板种子（表里没有的 key 插入；source=file 且文件 version 更高时升级；custom 模板保留）。字段见下面「文件格式」；提示词前缀在 `prompts/生图-主图.md`、`prompts/生图-详情.md`。

## 默认用哪套

| 位置 | 默认模板 | 备选 |
|---|---|---|
| main1 首图 | `main_hero_stone`（A/B 两版） | `main_hero_model` |
| main2 上身 | `main_wear` | — |
| main3 细节 | `main_detail_macro`（实拍） | — |
| main4 尺寸 | 2 个以上尺寸 `main_size_compare`，否则 `main_size_ruler` | — |
| main5 规格 | `main_spec` | — |
| sku | `main_sku` | 礼盒装用实拍包装照 |
| d1 首屏 | 按 `params.hero_style`：`detail_hero_vertical` / `detail_hero_album` / `detail_hero_window` | — |
| d2 | 珍珠 `detail_real_pearl`，水晶 `detail_real_crystal` | — |
| d6 颜色／款式 | `detail_variants`（逐规格资料齐全时加入） | `detail_series` 仍是停用的同系列推荐 |
| d3–d5、d7–d9 | `detail_macro`、`detail_wear`、`detail_size`、`detail_pack`、`detail_care`、`detail_about` | — |

**商品模式默认怎么选（2026-10-21 用户定）**：首图、规格、SKU、详情页首屏和同系列用 `redraw`（GPT 照实拍直接出）；细节、真假对比、尺寸、包装这些证据屏用 `pixel_lock` + `rect`（实拍整张贴回）；上身和模特首图用 `model`。`pixel_lock` 抠图模式保留，模板里可以改回去。

## 文件格式

一个文件一个模板，风格参考图放 `参考图/`：

```json
{
  "key": "main_hero_stone",
  "name": "首图·中灰石材",
  "kind": "main",
  "slot": "main1",
  "categories": ["pearl", "crystal"],
  "purpose": "首图，商品居中，画面不加字",
  "prompt": "……{款名}……{商品}……",
  "style_refs": ["参考图/hero_stone.jpg"],
  "texts": [
    {"key": "title", "from": "content.name", "max": 6, "critical": false}
  ],
  "photo_codes": ["A1", "A2", "E4", "B2"],
  "product_mode": "pixel_lock",
  "product_box": [0.2, 0.3, 0.6, 0.45],
  "gen_size": "1024x1536",
  "export": [{"name": "3x4", "w": 1440, "h": 1920}],
  "count": 1,
  "wear": null,
  "version": 1,
  "enabled": true
}
```

| 字段 | 说明 |
|---|---|
| `kind` | `main` / `detail` |
| `slot` | 位置：主图 `main1`（首图）`main2`（上身）`main3`（细节）`main4`（尺寸）`main5`（规格包装）`white`（白底）`sku`；详情 `d1`…`d9` |
| `categories` | 适用品类 key；空数组 = 全部 |
| `prompt` | 占位符：`{款名}` `{英文名}` `{一句话}` `{商品}`（info 拼成一行）`{尺寸}` `{颜色}` `{品类}` `{文字}`（本模板要写在图上的字，逐条带引号）`{模特}`（模特描述）`{佩戴位置}`。没值的占位符换成空串 |
| `texts` | 图上的字：`from` 是取值路径（`content.*`、`listing.*`、`info.*`，或 `literal:原文`）；`max` 字数上限；`critical`=true 表示参数、mm、925、价格这类，比对不过就不能导出。**内容含数字、mm、cm、925、元、¥ 的一律按 critical 处理**，不管模板怎么写 |
| `photo_codes` | 选商品参考图的编号优先级（只取实拍和只做过高清化的，`media.AIMade` 为真的不要） |
| `product_mode` | `pixel_lock` 像素锁定 / `redraw` 参考图重画 / `model` 模特 / `none` 不放商品 / `photo` 实拍原图直接用（只高清化或缩放） |
| `product_box` | 像素锁定时商品放在哪：生成画布上的比例 `[x,y,w,h]`，商品按长边 contain 进去、居中 |
| `gen_size` | `1024x1024` / `1024x1536` / `1536x1024` 三种之一，生成后会核对返回尺寸 |
| `export` | 导出尺寸列表；主图 3:4 是 1440×1920，1:1 是 1440×1440，详情页是宽 750（`h` 写 0 = 按比例） |
| `count` | 这一屏出几张（1–3） |
| `wear` | 模特模式才有：`{"slot": "female_main", "body_part": "ear", "framing": "closeup"}`，`slot` 是店铺模特位 `female_main` / `male` / `hand` |

## 补充字段

| 字段 / 写法 | 含义 |
|---|---|
| `wear.body_part: "auto"` | 按商品 `wear_type` 定：necklace→neck，earring→ear，bracelet→wrist，ring→hand；判断不出就报错让人选 |
| `lock_shape: "rect"` | 像素锁定时**整张照片按矩形贴进 `product_box`**（cover 裁切），不抠图。详情页的托盘、微距、刻度尺、包装屏用。缺省 `cutout`（抠图） |
| `size_compare: true` | 这张模板出的是多尺寸对比图（每个 `params.sizes` 一张） |
| `hero_style` | d1 三选一的风格名，对应 `params.hero_style` |
| `texts[].from` 的 `{i}` | 本屏第几张（0 起），如 `content.details.{i}.title`；提示词里的 `{i}` 是 1 起 |
| `texts[].from: "size.label"` | 多尺寸对比图当前这张的尺寸标签 |
| `from` 指向数组 | 字符串数组按行拼接；`[名, 值]` 二维数组每行拼成「名 值」 |

## 参考图

`参考图/` 现在是空的，所有模板 `style_refs` 为空数组。真实跑第一款时挑出满意的成品放进来再引用（阶段 2）。

## 改模板

改内置文件必须提高 version；启动时升级 source=file 的旧版本，已在模板中心编辑过的 custom 模板保留。既有出图套装保留模板快照，不自动改图。改 wear、count、photo_codes、style_refs 或导出配置同样影响版本。

模特景别：half_body 包含完整脸和双眼，优先用 upper_body / full_body 身份参考；closeup 优先用对应部位参考。detail_wear 两张分别为正面半身和侧面局部，复核沿用同一拍摄要求。商品覆盖 > 引用方案 > 店铺设置决定模板与模特；一个模特位选多人时按张序轮换，尺寸对比保持同一人。

模板中心的「试跑一张」可选多张模板中的具体画面；`detail_wear` 分别为整体搭配和佩戴细节。`POST /api/creative/templates/{key}/trial` 接受 `listing_id` 和可选的 `seq`（默认 1，范围为 1–count），每次只创建所选一张，沿用对应景别并冻结拍摄要求，不自动重画，也不加入已有套装。AI 画面会调用一次生图和原有复核；颜色／款式对照、纯文字详情仍本地排版，不调用 AI。页面跟踪后台任务，完成后通过 `GET /api/creative/items/{id}` 取回成品和复核结果，不必刷新。

HTML 详情成品沿用 `/files/listings/{id}/AI出图/detail-<编号>-<内容哈希>.png`，支持原图和缩略图，受同一店铺版本的读取权限限制。此路径仅开放已命名的详情 PNG，画布、参考中间文件和整套压缩包仍走各自流程。

## 锁定定场图

场景有锁定定场图且其快照带有效商品框时，无字的 `redraw` 静物图优先在该商品框内局部放入商品。要求定场图和模板的 `gen_size` 一致；商品框使用定场图生成时的布局快照，不随场景后来修改而移动。第一张参考是定场图，其后最多两张为按商品 / SKU 规则选出的商品图；仅有一张原图也能使用。框外背景和道具在本地恢复并逐像素核对，复核和导出继续校验。

模特、实拍证据、微距细节、参数示意、白底图和由 AI 写字的主图位置沿用各自流程。新详情页的文字独立排版，无字静物源图也可复用定场图。没有商品框或尺寸不匹配时沿用原构图，复核区说明未复用原因；有效定场图文件丢失或损坏时报告失败，不悄悄更换场景。复核区的「场景背景」只表示框外保持，商品本身仍由 AI 重画并需核对。

新建套装默认开启「静物图复用场景里已锁定的定场图」；API 参数 `params.use_scene_plate=false` 可关闭。要修改背景、光线或机位时关闭此项或更换定场图。

## 详情页：无字图 + HTML 排字

新套装和详情模板单张试用会保存 `template_snapshot.detail_layout`（风格、版本、配色与文案冻结标记）。详情版式按「商品覆盖 > 引用方案 > 店铺默认」选择；支持现有 `navy / cream / editorial / blush / oriental` 五种风格的文字卡片版式，首屏区分竖排、册页和留白。旧套装没有该快照时继续沿用 AI 文字图流程。

AI 只出摄影画面，不写标题、参数、表格或品牌字。内置详情模板会转换成摄影要求；自定义提示词保留并补上最终无字约束。文案在开工时冻结，HTML 按完整文字增高，不按旧 `texts[].max` 截断。字号、颜色和层次由版式控制，图文分区排布，文字不盖住商品或证据；详情导出保留宽度并将高度设为 `0`，按完整成品比例缩放。

`output_asset_id` 保存无字源图。接口的 `output_url` 指向排版成品，`image_url` 指向无字图；审核卡片、商品页预览与导出使用同一份已保存成品。程序核对实际渲染的文字内容、可见边界、图片加载及文件哈希；无字图、成品或文字快照变化时阻止导出。画面仍按原来的两次 AI 复核、实拍像素保持和定场图背景保持规则检查。疑似混入文字的无字重画 / 模特图转人工核对，不额外自动重画。

纯文字屏完全本地排版，不调用 AI、不占生图额度；没有正文时可按 `skip_missing` 略过。新详情的「改字」只重新排版，不调 AI，完成后转人工确认；校验失败保留原成品。旧 AI 文字图仍使用原改字流程。HTML 使用独立 Chromium，每次只排一张，批次内复用进程，空闲 15 秒后自动关闭。

新排版不直接复用旧九屏 HTML 引擎的内容默认值与排图规则。

## 公共文案段

文案中心的「公共文案段」（`/copy?mode=blocks`）支持保养、发货与售后、关于我们、鉴别说明。每段可限定店铺和品类；出图方案的 `copy_blocks` 按用途保存文案 ID，商品覆盖按用途合并：未设置沿用方案，`0` 使用原商品文案。没有引用时仍取商品、店铺关于我们和模板明确字面量。

新详情开工时将保养 / 售后用于 d8、关于我们用于 d9、鉴别说明用于 d2，替换对应标题和正文。文案名称、ID、版本和完整原文保存到 `template_snapshot.detail_layout.copy_blocks`，实际文字随套装冻结。后续改库或归档不改已排队 / 已有套装；新套装遇到无效或不适用引用会提示修改方案。

鉴别说明不改变实拍证据要求、商品模式或选图。没有对应实拍时仍按原预检处理；不能把公共说明作为该商品已鉴定、已测量或包装齐全的证明。公共文案的保存和引用不调用 AI；纯文字屏继续本地排版。
