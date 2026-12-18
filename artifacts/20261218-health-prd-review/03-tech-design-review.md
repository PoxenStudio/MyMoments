# 评审记录：技术方案（健康信息模块）

- task-id：20261218-health-prd-review
- 评审角色：架构师
- 被审产物：`docs/design/11-health-info.md` v1.1（第 1 轮）/ v1.2（第 2 轮），副本 `artifacts/20261218-health-prd-review/02-tech-design.md`
- 参照：`docs/prd/PRD-健康信息.md` v0.5、`migrations/0001_init.sql`、`migrations/0003_birthday_dates.sql`、`internal/httpapi/auth.go`、`internal/health/standards/*.json`
- 日期：2026-12-18
- 轮次：第 1–2 轮 / 最多 3 轮

## 结论

第 1 轮：需修改（6 项 P1）。第 2 轮复核：**通过**，R-1～R-6 已修订，S-1～S-12 已处理，可进入 S0。

方案主体成立：范围与 PRD 对齐，判定集中在 `internal/health`、无队列提醒、字段级 patch + CAS、只读标准表、Token 拒绝等关键取舍合理，三张儿童标准表已交付。但存在 6 项会直接影响迁移/启动/权限/契约正确性的问题，需修订后再进入 S0。

## 阻塞项

| 编号 | 严重度 | 问题 | 依据（编号/文件:行） | 修改要求 |
| --- | --- | --- | --- | --- |
| R-1 | P1 | 标准表加载校验写成“数值字段为合法 1 位小数字符串”，与已交付数据精度不符：`height_for_age.json` 7–18 岁界值为 2 位小数（如 7 岁男 -2SD `113.51`），`bp_age_height.json` 的 SBP/DBP 为整数；按此实现 `standards.go` 会在启动校验阶段失败。同时 7–18 岁身高行的 `p3/p50/p97/minus3sd` 为 `null`，也未声明可空 | `docs/design/11-health-info.md:590`；`internal/health/standards/height_for_age.json`（7 岁男 `113.51`）；`internal/health/standards/bp_age_height.json`（`sbp.p50` 为 `"87"` 等整数） | 按表分别定义校验：身高允许 1–2 位小数；BMI 固定 1 位小数；血压为整数；明确 7–18 岁身高行 percentile/-3SD 字段可为 `null`。在 §4.4 增加逐表 schema 与 fixture 测试（含 `113.51`、`"87"`、`null` 行） |
| R-2 | P1 | 旧生日回填口径指向错误的表/字段：正文写“该 user 关联的 `birthdays` 中恰好存在一条 `calendar='solar' AND year_unknown=0 AND birth_year IS NOT NULL`”，但 0003 迁移后 `birthdays` 已无 `calendar/year_unknown/birth_year`，这些字段在 `birthday_dates`，通过 `birthday_id` 关联；§4.3 虽提到 `birthday_dates`，但未写清 `birthdays.user_id` 的 join 路径 | `docs/design/11-health-info.md:533`、`docs/design/11-health-info.md:573`；`migrations/0003_birthday_dates.sql:10-20`、`migrations/0003_birthday_dates.sql:25-38` | 把回填 SQL 写成可执行口径：`FROM birthday_dates bd JOIN birthdays b ON b.id = bd.birthday_id WHERE b.user_id = users.id AND bd.calendar='solar' AND bd.year_unknown=0 AND bd.birth_year IS NOT NULL`，按 user 聚合满足条件的行数=1 才回填；补多生日档案、农历、年份未知、非法日期（2-30）四类迁移测试 |
| R-3 | P1 | 内置指标规则种子没有完整矩阵。§4.2 只给表结构，§3.5 只给身高规则 11/12 示例，未列出体重(BMI)、血压、血糖、视力、体脂的 `rule_type/age_min/age_max/sex/subtype/editable/params` 具体种子；而 BMI 在 18 岁、血压在 18 岁、身高在 19 岁分别切换，开发者必须自行推断，极易把儿童 BMI 规则写成 0–18 或漏掉成人规则 | `docs/design/11-health-info.md:555`、`docs/design/11-health-info.md:487-488`、`docs/design/11-health-info.md:776`（S1 仅写“种子”） | 新增“内置规则种子矩阵”表，一行一条规则，至少覆盖：身高 child 0–18 + adult 19–null；体重 child 0–17 + adult 18–null；血压 child 3–17 + adult 18–null；视力年龄分段；血糖 fasting/postprandial；体脂 child/adult；标注 `editable` 与默认参数来源。补种子唯一性与年龄覆盖启动测试 |
| R-4 | P1 | 打卡上下文只返回 `canDelete`，未返回 `canEdit`。权限规则是“本人/创建者/管理员”可编辑；场景：妈妈打开孩子由爸爸创建的记录，妈妈既非目标成员也非创建者且非管理员，对话框仍可编辑，保存时 PATCH 返回 403，前端没有只读态依据 | `docs/design/11-health-info.md:280-306`（响应仅 `canDelete`）、`docs/design/11-health-info.md:716`（编辑权限） | `checkin-context` 增加 `canEdit`（建议同时给 `canCheckin`），前端据此禁用字段与保存按钮并提示“仅本人/记录创建者/管理员可修改”；补该场景集成测试 |
| R-5 | P1 | summary 示例把 12 岁儿童的血压画成成人固定参考带：成员 `ageYears:12`，但 `blood_pressure` 的 `referenceBands` 返回 `90–120 / 60–80`，与 §2.4、§3.3、§4.4 明确的“儿童血压不输出固定参考带”矛盾。开发若照抄示例会为儿童画出错误参考带 | `docs/design/11-health-info.md:312`、`docs/design/11-health-info.md:330-337`；对照 `docs/design/11-health-info.md:150`、`:359`、`:596` | 把该示例改为 `referenceBands: null` 并给 `bandNote`（如“儿童血压参考随年龄/身高变化，不画固定参考带”）；补契约测试：儿童血压 `referenceBands=null`，成人血压返回两条带 |
| R-6 | P1 | 家庭 API Token 可间接读取健康判定输入。§3.6 将 `gender/birthDate` 加入成员 DTO/`Public()`；而 D10/§8.1 只拒绝 Bearer Token 访问 `/api/v1/health/*`。现有 `tokenAccessRule` 把 `family` 映射为只读模块，`tokenReadOnlyModules` 包含 `family`，因此 family scope Token 可通过 `GET /api/v1/family/members` 读取性别与出生日期，与“健康数据不进入 API Token”边界不一致 | `docs/design/11-health-info.md:532`、`docs/design/11-health-info.md:706`；`internal/httpapi/auth.go:68-70`、`internal/httpapi/auth.go:92-93`、`internal/httpapi/auth.go:108-109` | 明确二选一：(a) Token 鉴权的 family DTO 不输出 `gender/birthDate`，或新增仅 Session 的资料接口；(b) 产品明确接受并更新 PRD 隐私边界。无论哪种，补管理员/普通 Token 访问 family 成员接口的集成测试与结论 |

## 非阻塞建议

| 编号 | 建议 | 依据 |
| --- | --- | --- |
| S-1 | `configVersion` 示例统一写成 `3:2026.1:prompt.1`，但 `manifest.json` 的 `version` 是 `2026.12.18`；按 `{revision}:{standardsVersion}:{promptVersion}` 实际会得到 `3:2026.12.18:prompt.1`。统一示例或调整 manifest 版本，避免前端/测试按错误字符串断言 | `docs/design/11-health-info.md:232` 等 8 处；`internal/health/standards/manifest.json` |
| S-2 | §4.4 目录注释把 `bmi_for_age.json` 写成“0–<19 岁”，实际覆盖 `[0,216)` 即 0–<18，≥18 走成人阈值；改为 0–<18 | `docs/design/11-health-info.md:584` |
| S-3 | PATCH 写“入参同结构”，但未定义 `recordDate` 是否可改。建议明确记录日期不可修改（改日期=删除后新建），避免唯一约束冲突与语义歧义 | `docs/design/11-health-info.md:451`、`:473` |
| S-4 | 儿童血压的“身高”来源未定义优先级：应明确“草稿中本次有效身高 ＞ 该记录日期之前最近一条有效身高”，再查表；同时 §4.4 只写身高表 24–<84 月每 3 月一行，未写 `floor(月龄/3)*3` 向下取行。另体重 BMI 遇到草稿身高非法时应回退到既往有效身高而不是用非法值 | `docs/design/11-health-info.md:149`、`:150`、`:592-596` |
| S-5 | summary 只限制“每人每指标 5000 点”，26 个指标合计可达 13 万点，与 §9“响应 <1MB”不符；建议增加总点数/总字节上限，并把 `truncated` 下沉到 chart 级别；同时定义 `range=all` 的 `from/to` 与跨年龄段时 `charts` 排序取“范围内最新记录日期”的年龄组 | `docs/design/11-health-info.md:358-359`、`:740` |
| S-6 | 启动补偿按 `recipient_ids - delivered_ids` 补投，但未再次过滤已停用接收人；停用成员可能在补偿时收到通知。补投前 join `users` 校验 active，停用者跳过并记日志 | `docs/design/11-health-info.md:570` |
| S-7 | `checkin-context` 把 `date` 定为必填、由前端传今天，但“今天”应按家庭时区；客户端时区不同会跨日。建议 `meta` 或 `self/today` 返回服务端 `today`，或允许 `date` 缺省由服务端按家庭时区取今天 | `docs/design/11-health-info.md:304`、`:631` |
| S-8 | 新建/PATCH 时血糖 `subtype` 未写默认规则（assess 已写“上次条件或 fasting”）。建议统一：已有记录沿用原 subtype，否则用上次条件，再否则 fasting，并写入契约 | `docs/design/11-health-info.md:417`、`:432`、`:437`、`:451` |
| S-9 | 残留过期引用：§12 映射仍写“A1–A6 产品前提确认”（应为 A1–A8）；§14.5 写“PRD 同步至 v0.4”（当前 v0.5）；§10 写 `health.standards.unavailable`“每表一次”而 §2.4 写“仅记录一次”。统一表述 | `docs/design/11-health-info.md:825`、`:898`、`:759`、`:160` |
| S-10 | `health_reminder_logs.notification_summary` 会保存成员名与指标值，而 §8.3 写“日志不记录原始健康数值”。建议明确“slog 不记录数值；通知摘要快照按业务需要保存并限长”，避免实现与安全口径冲突 | `docs/design/11-health-info.md:569`、`:638`、`:727` |
| S-11 | 前端组件命名不一致：§11.1 写 `CheckinDialog.vue`，§2.2/§2.5 写 `HealthCheckinDialog`；统一文件名，避免脚手架建错目录 | `docs/design/11-health-info.md:126`、`:166`、`:779` |
| S-12 | `GET /health/meta` 的 `metrics` 注释里保留“含停用自定义？不返回停用项”的自问句；改为确定表述“仅返回启用项，设置接口返回全量” | `docs/design/11-health-info.md:254` |

## 复核记录

- 第 1 轮：技术方案 v1.1，结论“需修改”；阻塞 6 项（R-1 标准表校验、R-2 回填 SQL、R-3 规则种子矩阵、R-4 `canEdit`、R-5 儿童血压参考带示例、R-6 family Token 暴露资料），非阻塞 12 项。修订后进入第 2 轮复核，重点验证 R-1/R-2 的可执行性、R-3 的种子完整性与 R-6 的权限边界。

### 第 2 轮复核（2026-12-18，技术方案 v1.2）

| 编号 | 状态 | 修订与复核位置 | 复核结论 |
| --- | --- | --- | --- |
| R-1 | 已关闭 | §4.4 标准表加载校验改为逐表定义：身高 1–2 位小数（含 `113.51`）、BMI 1 位、血压整数，7–18 岁身高 `p3/p10/p25/p50/p75/p90/p97`、`minus3sd/plus3sd` 允许 `null`；S0 验证增加对应 fixture | 与已交付 JSON 一致，按此实现不会启动失败 |
| R-2 | 已关闭 | §3.6 改为 `birthday_dates bd JOIN birthdays b ON b.id=bd.birthday_id`，§4.3 给出完整 `UPDATE ... WHERE` SQL 与六类迁移测试 | SQL 可直接执行；唯一计数与非法日期条件明确 |
| R-3 | 已关闭 | 新增 §4.2.1“内置指标默认规则种子矩阵”18 行，覆盖身高/体重/视力/血压/血糖/体脂的 `rule_type/age_min/age_max/sex/subtype/editable/params`，并明确体脂左闭右开区间；S0/S1 增加种子加载与切换点测试 | 年龄切换点（身高 18/19、体重 17/18、血压 17/18）已可逐条实现 |
| R-4 | 已关闭 | §3.3 `checkin-context` 响应增加 `canEdit`，§3.3 说明与前端只读态要求；S2 增加非本人/非创建者/非管理员场景 | 权限与 UI 有明确依据，不再出现可编辑后 403 |
| R-5 | 已关闭 | §3.3 summary 儿童血压示例改为 `referenceBands:null` + `bandNote`“儿童血压参考随年龄/身高变化，不画固定参考带” | 与 §2.4/§4.4 一致；契约测试要求儿童血压不带固定带 |
| R-6 | 已关闭 | §3.6 成员 DTO 在 `currentToken(r) != nil` 时省略 `gender/birthDate`；§8.1 增加 Token/Session 对比测试要求 | family scope Token 不能读取健康判定输入，边界与 D10 一致 |
| S-1 | 已处理 | 全部 `configVersion` 示例统一为 `3:2026.12.18:prompt.1`，与 `manifest.json` 版本一致 | 前端/测试可稳定断言 |
| S-2 | 已处理 | §4.4 目录注释改为 `bmi_for_age.json` 0–<18 岁 | 与表覆盖 `[0,216)` 月一致 |
| S-3 | 已处理 | §3.4 PATCH 明确记录日期不可修改，改日期走删除后新建 | 避免同日唯一约束与历史判定歧义 |
| S-4 | 已处理 | §2.4/§4.4 明确血压身高来源优先级、身高 24–<84 月 `floor(月龄/3)*3` 取行、BMI 草稿身高非法时回退既往有效身高 | 查表输入唯一且可测试 |
| S-5 | 已处理 | §3.3/§9/§7.4 增加单指标 5000 点与全 chart 20000 点/2MB 双上限、chart 级 `truncated`、`range=all` 的 `from/to`、跨年龄段按范围内最新记录日期排序 | 容量上限与前端提示可落地 |
| S-6 | 已处理 | §4.3 启动补偿补投前 join `users` 校验 active，跳过停用接收人并写 warn；S6 验证增加该场景 | 停用成员不会收到补偿通知 |
| S-7 | 已处理 | §3.3 `meta` 增加 `today`；`checkin-context.date` 可省略，服务端按家庭时区取今天；前端不使用浏览器日期 | 客户端时区跨日问题消除 |
| S-8 | 已处理 | §3.4 新建/PATCH 明确血糖 `subtype` 默认顺序：该日已有记录条件 → 成员上次条件 → fasting | 血糖条件写入确定 |
| S-9 | 已处理 | §12 改为 A1–A8；§14.5 注明 PRD v0.5 已补齐；标准表 warn 统一为“每表一次”/“按表仅一次” | 文档引用一致 |
| S-10 | 已处理 | §8.3 区分“结构化 slog 不记录原始数值”与“通知摘要快照按业务需要保存并限长” | 安全口径与通知需求不再冲突 |
| S-11 | 已处理 | S4 文件列表统一为 `HealthCheckinDialog.vue`、`HealthConflictDialog.vue` | 组件命名一致 |
| S-12 | 已处理 | §3.3 `metrics` 注释改为确定表述：仅返回启用项，设置接口返回全量 | 消除自问句 |

第 2 轮结论：**通过**。R-1～R-6 全部关闭，S-1～S-12 全部处理；技术方案 v1.2 可作为 S0 开发输入。
