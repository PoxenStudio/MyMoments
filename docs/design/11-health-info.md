# 技术方案：家庭健康信息模块

- task-id：20261218-health-prd-review
- 版本：v1.2（对应 PRD v0.5，含 G1 确认回写、三张儿童标准表交付与第 1 轮架构评审修订）
- 作者：架构师
- 日期：2026-12-18
- 说明：本文为家庭健康信息模块的技术方案，对应 `docs/prd/PRD-健康信息.md`（v0.5）。后文用 DS 编号标记设计条目，供开发实现与评审引用。阶段产物副本见 `artifacts/20261218-health-prd-review/02-tech-design.md`。

## 1. 方案概述与取舍

### 1.1 范围

覆盖 `docs/prd/PRD-健康信息.md`（v0.5）的全部首期内容：

- 成员资料扩展：性别与公历出生日期、资料补全、旧生日档案一次性回填。
- 信息架构：侧边栏「家庭」分组（桌面可展开分组、手机沿用抽屉）、新增 `/health` 页面与管理员设置入口。
- 健康信息页：成员卡片（基础信息与当前身高/体重/视力）、选中成员的历史趋势曲线、统一时间范围、记录明细、空状态与异常态。
- 健康打卡：成员卡片/详情/首页/全站悬浮创建入口；日期选择、已有记录载入、上一次记录带出、单位与视力换算、字段级增量保存、并发冲突、删除与空记录处理。
- 年龄段排序与标准提示：0–18 / 19–39 / 40+ / 通用四组优先级、默认展开数量、分型判定器、只读标准查表（含 BMI 界值表）、版本化话术模板、服务端判定预览协议。
- 自定义指标：浮点数值、单位、小数位、可选正常范围、提示补充句、排序、停用、单位锁定、删除保护。
- 超范围提醒：家庭级开关与接收成员多选、触发合并、唯一占位去重、站内通知幂等投递、启动补偿重试、通知点击深链。
- 稳定性与工程：首期自建 SVG 趋势图组件、结构化日志、权限与 Token 拒绝、OpenAPI 与主 PRD 同步、Go 单测与集成测试。

不在本次范围：医疗诊断与治疗建议、设备同步、体检报告 OCR、健康数据导出与搜索、API Token scope、独立审计表与审计查看页、外部推送、队列/worker、第三方图表库、移动端底部导航与「更多」面板。

### 1.2 核心决策与取舍

| 编号 | 决策 | 取舍与理由 |
|---|---|---|
| D1 | 提醒投递不引入队列、outbox 或常驻任务：保存提交后同步评估并原子占位，逐收件人使用站内通知幂等键；启动阶段执行一次未完成记录补偿，重试后仍失败只保留状态与日志 | 沿用单进程 Go + SQLite 部署，PRD 已否决队列；现有 `internal/jobs` 为每 60 秒循环调度器，健康提醒不需要周期任务，因此不注册进 jobs，而在 `cmd/server/main.go` 启动完成后调用一次 `ReconcileHealthReminders`。`health_reminder_logs.attempts` 限制最多 2 次尝试，重复调用也安全。代价是服务异常退出期间的提醒只能在下次启动补偿，不保证秒级送达。 |
| D2 | 记录主表 `health_records` 按“成员 + 日期”唯一并带 `version`；值表 `health_record_values` 按“记录 + 指标”唯一，统一用 `INTEGER` 定点数（放大 1,000,000 倍）存储；保存用字段级 patch + 版本 CAS，清空全部值走删除 | 避免二进制浮点边界误差与小数位配置变化导致的历史值歧义；同一天血糖只保留一条记录一个测量条件（PRD 已确认）。CAS 与 patch 解决并发覆盖丢字段问题；代价是冲突时需客户端带回打开的基线值用于差异展示（`baseValues`），服务端写入不信任该字段。 |
| D3 | 判定逻辑集中在 `internal/health` 纯领域包，按指标标准类型分五类实现；儿童青少年百分位表与内置话术模板以仓库内嵌只读版本化 JSON/Go 数据发布，不建库表、不在后台逐格编辑；数据库只存可调整阈值覆盖、排序覆盖、自定义指标与提醒配置 | 血压双值复合规则、BMI 派生、儿童百分位查表无法用单一区间字段表达；大表放 SQLite 迁移既笨重又容易被误改。只读数据随发版版本化，加载时校验；可调阈值进数据库支持家庭覆盖与恢复默认，满足 PRD「配置数据化但不过度做规则编辑器」。 |
| D4 | 服务端是唯一判定源：前端只做输入格式与合理范围即时校验，判定、BMI、范围文案与话术统一调用 `POST /health/assess` 预览；保存时服务端按最新配置重新判定并返回最终结果；预览失败/超时显示“保存后显示判定”且不阻止保存 | 客户端不复制 Go 规则，避免 Go/TS 双实现漂移；趋势判断（首次/连续偏离/恢复/比上次高多少）依赖历史记录与所选日期之前最近身高，本来只有服务端能算。代价是即时提示依赖一次本地/局域网请求，用 300ms 防抖、请求序号与失败降级控制体验。 |
| D5 | 首期自建零第三方依赖通用 SVG 趋势图组件 `HealthTrendChart.vue`，支持单系列、双系列、带条件系列、按判定结果附带的参考带、点击/键盘聚焦、空数据隐藏与主题 token；不引入 ECharts/Chart.js 等图表库 | 仓库当前没有任何图表依赖，移动端/PWA/Tauri 对包体积敏感；健康图表类型有限且交互明确，SVG 实现可控、可访问、可测试。代价是多系列图例、坐标与提示交互需要自己实现并由测试覆盖。 |
| D6 | 判定规则与优先级在数据库保留内置默认与家庭覆盖，配置修改后递增 `health_config_state.revision`；接口响应携带 `configVersion = {revision}:{standardsVersion}:{promptVersion}`；提醒配置变更不改变判定类 `configVersion` | 前端缓存 `meta` 与预览结果需要失效标识；修改阈值/顺序/自定义指标后，前端刷新配置并重算历史状态与参考带；提醒配置不参与判定，避免无意义缓存失效。 |
| D7 | 成员年龄与标准判定只读 `users.gender` 与 `users.birth_date`（公历）；生日提醒档案保持独立；迁移脚本仅在成员存在**唯一一条**“公历且年份已知”的生日日期时回填 `birth_date`，多条候选或农历/年份未知不回填 | 现有生日档案支持农历、年份未知、一人多日期，无法唯一推导公历生日；只在无歧义时迁移，避免算错年龄导致错误标准判定。补全入口复用成员资料修改接口，本人可改自己的两项，管理员可改任意成员。 |
| D8 | 复用现有 `inbox_notifications`，新增 `source_type='health_reminder'`、`source_id=health_reminder_logs.id`、`occurrence_date=记录日期`、幂等键 `health:reminder:{memberId}:{recordDate}:u{uid}`；新增 `GET /health/reminder-logs/{id}/target` 给前端通知点击解析成员与日期；不新增通知分组，不写入个人 `notification_prefs` | 现有通知表没有成员/日期元数据列，直接加列会波及通知列表与迁移；新增一个只读目标解析接口最轻量且受全家庭成员可见规则约束。家庭提醒配置独立存表，管理员入口放 设置 → 家庭设置 → 健康信息。 |
| D9 | 首期不写既有 `audit_logs`、不提供审计查看页；配置与记录以 `created_by/updated_by` + 时间留痕，关键操作与提醒状态写结构化 `slog`；`health_reminder_logs` 永久保留用于去重与排障 | 与 PRD v0.5 的审计降级口径一致；避免复用财务审计视图造成权限与范围混淆（健康信息全员可见，财务查看者与管理员权限模型不同）。代价是排障依赖日志与数据库查询。 |
| D10 | 健康接口只接受登录会话（Cookie），不加入 API Token scope 目录；现有 `tokenAccessRule` 对未知片段默认拒绝，Bearer Token 访问 `/api/v1/health/*` 返回 403。权限：所有有效成员可读全部有效成员健康信息、可为任意有效成员创建记录、可修改/删除本人或自己创建的记录，管理员可修改/删除任意记录与配置健康设置 | 与 PRD 已确认口径一致。服务端集中谓词判定，前端隐藏仅是体验；不返回停用成员的健康详情；通知内容不包含账号信息与诊断结论。 |
| D11 | 前端新增 `HealthView` 与健康组件目录；全局打卡对话框挂载在 `AppShell`，由 `useHealthCheckinStore.open(memberId?, date?)` 驱动，首页按钮与全站悬浮创建入口都打开本人模式；设置页与健康页共享同一 `HealthSettingsPanel`；`NotificationPanel` 增加 `health_reminder` 点击解析与跳转 | 悬浮创建入口当前只能在 `AppShell` 内跳路由，需要扩展菜单项动作类型为 `route` 或 `dialog`；全局挂载保证从任意页面打卡无需跳转健康页。复用设置面板避免两套 UI 漂移。 |

### 1.3 产品前提（G1 确认结果）

以下条目已在 2026-12-18 G1 确认，作为开发输入；A1 已关闭，其余按确认口径执行：

| 编号 | 确认口径 | G1 结论与影响 |
|---|---|---|
| A1 | 儿童青少年标准表作为**开工前置条件**：由领域专家在 S0 前提供并确认数据来源、标准版本与完整数据文件；`manifest.json` 必须声明并加载全部三张表，文件缺失/非法启动失败；不使用近似公式替代。**三张表已全部确认并交付（2026-12-18）**：`height_for_age.json` v1.0.0（WS/T 423—2022 表 A.3/A.4 + WS/T 612—2018 表 A.1/A.2；112 行，覆盖 [0,228) 月；SHA-256 `71316b6e...`）、`bmi_for_age.json` v1.0.0（WS/T 423/456/586/428；132 行，覆盖 [0,216) 月；SHA-256 `bf265e37...`）、`bp_age_height.json` v1.0.0（中国 3～17 岁血压参照标准 2017；210 行，覆盖 3–17 岁×7 个身高区间；SHA-256 `abe6c51b...`）；儿童体脂按 PRD 宽松参考区间；运行时 `standard_unavailable` 仅作防御性降级 | **B-1 关闭**：三张表已提供并通过结构、覆盖、阈值顺序与校验和检查；G1 复核通过，可按 §11.1 进入 S0。儿童视力仍按 PRD 已有年龄阈值简单区间判定 |
| A2 | 自定义指标填写正常范围后，偏低/偏高统一判为「需关注」，不产生「建议复查」分级；正常范围两端包含；超出正常范围参与超范围提醒 | 确认接受；按方案实现，不扩展多级分级 |
| A3 | 周岁按成员资料公历出生日期与家庭时区自然日计算；出生日期为 2 月 29 日的成员，在**非闰年按 2 月 28 日**满周岁；儿童标准表按年龄/完成月龄（满几个月）查表 | 确认接受并调整默认口径（原方案写 3 月 1 日，按本表改为 2 月 28 日）；实现与边界测试按 2 月 28 日 |
| A4 | 通知点击新增只读接口 `GET /health/reminder-logs/{id}/target` 返回 `{memberId, recordDate, memberName, memberActive}`；前端先解析再跳 `/health?member=&date=` | 确认接受；不改通知表结构，不新增通知分组 |
| A5 | 旧生日档案回填仅在唯一一条“公历 + 年份已知”日期时执行；多条候选/农历/无年份保持 `users.birth_date=NULL`，提示成员或管理员补全 | 确认接受；迁移按唯一无歧义回填，不猜测多候选 |
| A6 | 健康模块不写 `audit_logs`、不新增审计页，只写 `updated_by/at` 与结构化日志；提醒配置修改记录最后修改人与时间，`health_reminder_logs` 永久保留用于去重与排障 | 确认接受；不扩大管理员审计视图，不写财务审计表 |
| A7 | 身高判定界值采用各标准原文：0–<7 岁用 WS/T 423 表 A.3/A.4 的 P3/P97；7–18 岁用 WS/T 612 表 A.1/A.2 的 -2SD/+2SD（该标准“下等/上等”界值），18 岁行覆盖到满 19 周岁；两段在 7 岁处衔接（6岁9月 P3 与 7岁 -2SD 相差约 1 cm），不强行统一为同一百分位 | 确认接受；避免把 7–18 岁标准误写成 P3/P97（WS/T 612 未发布百分位），也避免把 0–6 岁改成 -2SD 造成与原文不一致 |
| A8 | 儿童血压判定年龄改为 **3 ≤ 年龄 < 18 岁**（满 18 周岁起用成人阈值），<3 岁不判定；参照标准只发布 P50/P90/P95/P99，儿童低血压按绝对阈值 <90/60 判定，删除原“低于同龄 P5”表述；查表直接用性别+周岁+取整身高定位身高区间行，不再先估算身高百分位 | 确认接受；PRD 同步改为 3–<18 岁与 ≥18 岁成人；与 BMI 的 18 岁切换点一致，身高仍按 WS/T 612 覆盖到 18 岁、满 19 岁不判定 |

## 2. 架构与模块

### 2.1 组件关系

```mermaid
flowchart LR
    subgraph FE[Vue 3 前端]
        V1[HealthView 页面]
        V2[HealthTrendChart 自建 SVG]
        V3[HealthCheckinDialog 全局对话框]
        V4[HealthSettingsPanel 管理员设置]
        S1[stores/health.ts + healthCheckin]
        N1[AppShell 导航/FAB]
        N2[HomeView 入口 / SettingsView / FamilyView]
        N3[NotificationPanel]
    end
    subgraph API[Go HTTP API]
        H1[handlers_health_read]
        H2[handlers_health_write]
        H3[handlers_health_config]
        H4[health_permissions / idempotency]
        H5[handlers_family 扩展字段]
    end
    subgraph DOMAIN[internal/health 领域包]
        D1[decimal / age]
        D2[evaluator 分型判定]
        D3[prompts 话术]
        D4[reminder 编排]
        D5[standards + prompts 只读内嵌数据]
    end
    subgraph STORE[internal/store]
        ST1[health_records]
        ST2[health_config]
        ST3[health_reminders]
        ST4[notifications / users]
    end
    DB[(SQLite)]
    NOTIF[(inbox_notifications)]

    FE --> H1
    FE --> H2
    FE --> H3
    API --> DOMAIN
    API --> STORE
    DOMAIN --> STORE
    STORE --> DB
    STORE --> NOTIF
    N1 --> V3
    V2 --> V1
    V3 --> H2
```

### 2.2 新增与改造模块

| 位置 | 职责 |
|---|---|
| `migrations/0006_health_info.sql` | `users` 增加 `gender`、`birth_date`；创建健康指标/规则/优先级/记录/值/提醒配置/接收人/提醒日志表与索引；初始化 6 个内置指标、默认规则、4 组优先级；按 A5 回填旧生日档案。 |
| `internal/health/` | 纯领域能力：定点小数转换与校验（`decimal.go`）、周岁/月龄/日期范围（`age.go`）、分型判定器与规则匹配（`evaluator.go`）、话术渲染与数据情况判断（`prompts.go`）、超范围提醒编排与文案格式化（`reminder.go`）、只读标准表加载与校验（`standards.go`、`standards/*.json`）、内置默认配置与版本（`defaults.go`）。 |
| `internal/httpapi/handlers_health_read.go` | `meta`、`overview`、`self/today`、`members/{id}/summary`、`records` 列表、`checkin-context`、提醒目标解析。 |
| `internal/httpapi/handlers_health_write.go` | 判定预览 `assess`、记录创建/编辑/删除、冲突 payload、调用提醒编排。 |
| `internal/httpapi/handlers_health_config.go` | 管理员配置读取、阈值覆盖、恢复默认、优先级、自定义指标 CRUD/排序、提醒开关与接收人。 |
| `internal/httpapi/health_permissions.go` | `canViewHealth`、`canCheckinForMember`、`canEditHealthRecord`、`canDeleteHealthRecord`、`canManageHealthConfig`、`canEditMemberHealthProfile` 集中谓词。 |
| `internal/httpapi/idempotency.go`、`respond.go` | 从 `handlers_finance_common.go` 抽出通用幂等读写封装（保留 finance 错误码包装）；`ErrorDetail` 增加可选 `details` 字段承载冲突差异。 |
| `internal/httpapi/handlers_family.go`、`internal/model/model.go`、`internal/store/users.go` | 成员创建/修改支持 `gender`、`birthDate`；本人可改自己的两项；停用成员时清理提醒接收人；成员 DTO 输出新字段。 |
| `internal/store/health_records.go` | 记录与值的查询、创建、patch、CAS 版本冲突、删除、分页、汇总曲线查询、判定上下文/历史查询。 |
| `internal/store/health_config.go` | 指标定义、规则默认与覆盖、优先级、自定义指标与单位锁定、配置 revision、配置快照加载。 |
| `internal/store/health_reminders.go` | 提醒开关、接收人、日志原子占位、状态与收件人投递更新、启动补偿扫描、通知目标解析。 |
| `internal/httpapi/server.go`、`openapi.yaml` | 注册 `/api/v1/health/*` 路由（不加入 Token scope），补充 OpenAPI 路径、DTO、错误码与成员字段。 |
| `web/src/api/health.ts`、`web/src/stores/health.ts`、`web/src/utils/health.ts` | 健康 API 封装；页面共享状态（选中成员、时间范围、configVersion/meta、本人当天打卡状态）与全局打卡对话框 Store；斤/kg 与视力换算等前端输入工具。 |
| `web/src/views/HealthView.vue`、`web/src/components/health/*` | 成员卡片、详情区、时间范围选择器、`HealthTrendChart` 自建 SVG、记录明细、打卡对话框、指标输入字段、状态标签、冲突面板、健康设置面板。 |
| `web/src/router/index.ts`、`components/AppShell.vue`、`views/HomeView.vue`、`views/SettingsView.vue`、`views/FamilyView.vue`、`components/NotificationPanel.vue` | `/health` 路由；桌面侧边栏分组与手机抽屉；悬浮创建入口弹窗动作；首页问候栏打卡按钮与「今日已打卡」；设置页家庭设置内健康面板；成员表单与本人补全；通知点击路由。 |
| `cmd/server/main.go` | 服务启动完成后调用一次健康提醒补偿，记录补偿结果日志；不注册周期任务。 |
| 测试文件 | `internal/health/*_test.go`（小数/年龄/判定/话术/规则表校验）、`internal/httpapi/health_test.go`（权限、读写、冲突、幂等、提醒投递与启动补偿、Token 拒绝）、迁移回填测试。 |

### 2.3 运行时与请求链路

- 读链路：`resolveUser → requireAuth`（Bearer Token 因无 scope 规则直接拒绝）→ `requireActiveMember`/权限谓词 → 参数解析与日期合法性校验（家庭时区）→ store 查询与批量判定 → DTO 输出。读接口响应携带当前 `configVersion`，供前端检测配置变化。
- 预览链路：`POST /health/assess` 无写操作；加载当前配置快照（按 revision 缓存）+ 成员历史上下文 → 对草稿逐指标做合理输入校验与判定/话术 → 返回当前 `configVersion`、`stale` 与逐指标结果。预览不创建记录、不触发提醒。
- 写链路：`Idempotency-Key` 检查 → 权限与参数校验 → `BEGIN IMMEDIATE` 事务内加载记录与最新配置快照、应用 patch、递增版本并提交 → 使用同一配置快照对提交后的日期记录做最终判定 → 返回记录与判定结果 → 异步语义（同步 best-effort，不阻塞响应错误）执行提醒评估与投递：占位 `health_reminder_logs`，逐收件人写 `inbox_notifications`；提醒失败只记日志与状态，不影响保存结果。
- 启动补偿：`cmd/server/main.go` 在 HTTP 监听前调用一次 `ReconcileHealthReminders(ctx)`（带 5 秒超时，失败仅记录 `health.reminder.reconcile_failed` 日志），扫描 `status IN ('pending','partial','failed') AND attempts < 2` 的记录补投一次；不做定时循环。
- 客户端状态：`useHealthStore` 缓存 `meta`、`configVersion` 与当前选中成员；`useHealthCheckinStore` 管理全局打卡对话框开关与目标成员/日期，由 `AppShell` 挂载唯一的 `HealthCheckinDialog`。健康页卡片与详情、首页「今日已打卡」状态分别读取 overview / self-today，保存成功后局部失效并刷新。
- 日期与时间：所有“今天/时间范围边界/年龄”基于 `household_settings.timezone`，复用现有家庭时区工具（`s.today()` 同类实现）；数据库时间戳仍为 Unix 秒，记录日期为 `YYYY-MM-DD` date-only。

### 2.4 判定引擎与配置模型

**指标定义**：内置 6 个指标键固定为 `height`、`weight`、`vision`、`blood_pressure`、`blood_glucose`、`body_fat`；`height/weight/vision` 为 `is_core=1` 固定启用不可关闭，`blood_pressure/blood_glucose/body_fat` 可启停；自定义指标键由服务端生成 `custom_<8位十六进制>`，始终排在内置指标后，不进入打卡默认展开前 N 项。

**规则类型与匹配**：`health_standard_rules` 每行代表一类判定档，`rule_type` 五选一：

| rule_type | 参数（`params_json` 或默认参数） | 匹配与判定要点 | 参考带输出 |
|---|---|---|---|
| `simple_range` | `bands:[{level,direction,min,max,minInclusive,maxInclusive}]`、`rangeText`、可选 `unjudgedReason` | 按年龄/性别匹配规则档，值落入首个命中的 band；用于视力、成人固定阈值、儿童体脂参考、自定义正常范围；`bands=[]` 表示该年龄段不做判定，按 `unjudgedReason`（`no_rule`/`age_not_applicable`，缺省 `no_rule`）返回 | 若有正常 band 且指标为固定带模式，输出正常区间带 |
| `derived_bmi` | `bands`（≥18 岁成人固定阈值，WS/T 428）或 `lookup:{tableKey:'bmi_for_age', fields:['underweightBelow','overweightMin','obesityMin'], decimals:1}` | 体重指标判定：优先用草稿中的本次身高，且该身高必须通过输入格式与合理范围校验；非法或未填则回退到所选日期之前最近一条有效身高。用定点数精确计算 BMI 后按 half-up 四舍五入保留 1 位小数，再按记录日期对应月龄匹配；0–<216 月查 `bmi_for_age`，≥216 月走成人固定阈值；输出 `bmi`、`usedHeightDate`；无任何有效身高或性别/年龄不足返回 `unjudged` | 不输出（PRD 规定体重不画固定参考带） |
| `blood_pressure` | 成人固定组合阈值或儿童 `lookup:{tableKey:'bp_age_height', match:['ageYears','heightCmRounded']}` + 极端值兜底阈值 | 分别判定收缩压/舒张压（正常需两者同时满足，偏高任一命中），复合后取最严重等级；儿童身高来源优先级为“草稿中本次有效身高 ＞ 该记录日期之前最近一条有效身高”，取整后查区间行；3 岁以下无规则直接返回 `unjudged(age_not_applicable)`；缺性别或身高仅保留极端值提示并返回资料不足原因 | 成人固定阈值输出收缩压/舒张压两条带；儿童不输出 |
| `typed_condition` | `bands`，按 `subtype`（`fasting`/`postprandial`）分行存储 | 血糖按测量条件匹配对应规则；未选条件默认空腹；值落入对应 band；0–18 岁沿用同一筛查阈值并在话术注明参考性质 | 输出对应条件的正常区间带 |
| `percentile_lookup` | `tableKey`（`height_for_age`）、阈值或查表匹配字段 | 需要性别、记录日期对应年龄；身高表按完成月龄查：0–23 月逐月取不大于当前月龄的行，24–<84 月按 `floor(月龄/3)*3` 向下取档，84–<228 月按周岁整岁分组；资料不足或表不可用返回 `unjudged` 原因 | 不输出（随年龄变化，按 PRD 不画固定带） |

- **匹配优先级**：同一指标多条候选规则按 `sex`（具体性别优先于 any）、`subtype`（具体条件优先于空）、年龄段更窄优先、`age_min` 更大优先、`age_max` 更小优先排序；种子数据须保证同一维度不重叠。规则加载后校验阈值合法（有限数值、上下界关系、方向与 level 合法、简单区间 band 覆盖合理范围），启动时失败即 panic/启动失败，避免带错数据运行。
- **记录日期对应年龄**：`AgeAt(birthDate, recordDate, loc)` 计算满周岁（2 月 29 日生日在非闰年按 2 月 28 日满岁，G1 已确认）；`MonthsAt` 计算完成月龄。年龄分组：`child`（0–18 岁）、`young`（19–39 岁）、`middle_aged`（40 岁及以上）；`birth_date` 为空用 `general` 组分顺序，`gender` 为空时跳过依赖性别/百分位的规则并返回 `unjudged(missing_sex)`；生日为空不做儿童标准判定，按 PRD 通用/成人范围提示。
- **BMI 与单位**：存储值与计算使用 1e6 放大整数；`weight(kg)` 与 `height(cm)` 参与 BMI 计算时使用整数/大数运算，先按精确值计算 BMI 并 half-up 四舍五入保留 1 位小数，再用于展示和标准界值比较（WS/T 423/456/586 均要求 BMI 保留 1 位小数后比较）。**未满 18 周岁（月龄 <216）** 查 `bmi_for_age` 界值表；**满 18 周岁生日当日起（≥216 月）** 按 WS/T 428 成人固定阈值（`<18.5/24.0/28.0`）；PRD 的“18 岁及以内”年龄组仅用于打卡排序与默认顺序，不改变 BMI 判定切换点。体重支持前端切斤：按 `1 斤 = 0.5kg` 换算后按 kg 字符串提交；服务端只接收规范 kg 值并校验合理范围。
- **视力换算**：前端输入 0.1–2.0 小数时按 `5 + lg(v)` 换算并显示提示，提交规范 5 分制字符串（保留 1 位小数）；服务端校验 3.0–5.3 范围与小数位，不接收未换算小数（直接收到 1.0 会因低于 3.0 被拒绝），不开放 API Token 所以无外部写入路径。换算工具 `utils/health.ts` 提供单测。
- **趋势与话术**：`prompts.go` 选择数据情况——`first`（无更早同指标记录）、`consecutive`（当前非正常且上一条同方向非正常）、`improved`（当前正常且上一条非正常）、`normal`（正常且无上述情况）；血糖趋势仅与同测量条件的历史点比较；儿童身高 `diff` 取与上一次身高差（1 位小数）。话术模板按 `level × direction × ageGroup × condition` 查找，叠加指标特有补充句（血压偏高复测提醒、血糖参考医院抽血、视力验光、儿童身高睡眠饮食、体脂结合 BMI）；自定义指标在 `health_metrics.low_prompt/high_prompt` 配置补充句。占位符支持 `{name}`、`{metric}`、`{value}`、`{unit}`、`{range}`、`{prev}`、`{diff}`、`{age}`，仅做字符串安全替换，不执行表达式。
- **参考带**：判定结果携带 `referenceBands`（可空）；单值指标输出一条正常带，血压成人输出收缩/舒张两条带，体重、儿童身高/血压/体脂及无正常范围的自定义指标为 `null`；图表标题区 `bandNote` 由指标配置/判定类型生成（如“参考标准随年龄/身高变化，不画固定参考带”）。参考带锚定所选范围内最新一次记录日期的判定结果，数据点各自带按记录日期判定的等级与方向；跨年龄标准变化时返回 `bandNote` 让图表下方说明。
- **配置快照与版本**：`health_config_state(id=1, revision)` 每次阈值/顺序/自定义指标变更在同一事务 `revision+1`；`configVersion = "{revision}:{standards.Version}:{prompt.Version}"`。服务端内存按 revision 缓存规则/指标/优先级快照，配置事务提交后失效；只读标准表在启动时加载一次。`percentile_lookup` 引用未加载的表返回 `unjudged(standard_unavailable)` 并按表仅记录一次 warn 日志。

### 2.5 前端组件与状态边界

- `HealthTrendChart.vue` 只接收纯数据：指标元信息、points（日期、值、可选第二值、subtype、level、direction）、参考带、时间范围边界与状态文本；不直接请求、不读 Pinia；负责 SVG 折线、图例切换、坐标自适应、参考带按系列绘制、点击/键盘焦点、tooltip 与 aria 描述。空 points 由父组件决定不渲染该卡片，图表内不需要实现空态。
- `HealthView.vue` 维持页面级状态：选中成员（默认本人）、时间范围（默认 `12m`）、detail 数据、records 分页、错误态；成员卡片区与详情区独立请求、独立错误重试。所有写操作由子组件发出事件或调用 `useHealthCheckinStore`，保存成功后刷新 overview、summary 与 records。
- `HealthCheckinDialog` 通过 `useHealthCheckinStore.open(memberId?, date?)` 打开，本人模式不显示成员切换；打开流程：拉取 `checkin-context` → 展示带出提示/已有记录 → 用户修改触发防抖 `assess` → 保存调用 POST/PATCH/DELETE；冲突展示 `HealthConflictDialog` 并支持查看最新/保留我的修改；删除或清空全部走确认。
- `HealthSettingsPanel` 是唯一管理员配置组件，健康页右上角和 设置 → 家庭设置 → 健康信息 都渲染它；内部四区：指标与标准范围、年龄段顺序、提示话术只读预览、超范围提醒。修改保存后刷新 `meta` 并递增本地 `configVersion`，非管理员不渲染入口且接口返回 403。
- `NotificationPanel` 对 `health_reminder` 点击时先调用目标解析接口，成功则 `router.push({path:'/health', query:{member, date}})`；成员停用或目标不存在时展示轻提示并回到健康页；不改变现有通知列表分组或偏好设置。

## 3. 接口定义

### 3.1 通用约定

- 基础路径 `/api/v1`，健康模块路径前缀 `/api/v1/health`；全部使用现有 Session Cookie 认证并经过 `requireAuth`；不提供 API Token 访问（不加 `health` scope，Bearer Token 在 `tokenAccessRule` 默认拒绝下返回 403 `permission.denied`）。
- 数值字段：健康指标值在请求/响应中统一使用**十进制字符串**（如 `"62.7"`、`"120"`、`"4.8"`），避免 JS 浮点与 JSON number 精度歧义；前端画图可 `Number()` 仅用于坐标展示，服务端比较与计算使用 1e6 定点整数。日期为 `YYYY-MM-DD`，时间戳为 Unix 秒，布尔为 `true/false`。
- 请求体严格校验：沿用 `decodeJSON` 的 `DisallowUnknownFields`（4 MiB 限制）；只允许声明字段，多余字段返回 400。失败返回统一 `ErrorBody`；健康模块为冲突差异在 `ErrorDetail` 增加可选 `details`（`omitempty`），不破坏既有响应。
- 游标分页：`cursor` 为不透明 base64url 字符串，内部编码 `record_date|id`；`limit` 默认 20、最大 50。
- 幂等：所有记录写接口支持 `Idempotency-Key` 头；复用 `idempotency_keys`（`user_id + key`，241 小时内重放首次响应，请求 hash 不同返回冲突）。从 `handlers_finance_common.go` 抽出 `idempotency.go` 通用封装，财务保留原 `finance_idempotency_conflict` 包装，健康使用 `idempotency.conflict`。
- 主要错误码：

| HTTP | code | 场景 |
|---|---|---|
| 400 | `validation.invalid_field`（带 `fields`） | 参数格式、日期非法/未来/早于出生日期、小数位超限、合理输入范围错误、血压舒张压不小于收缩压、血糖条件非法、消息/名称长度不符等 |
| 401 | `auth.unauthenticated` | 未登录或会话过期（沿用现有） |
| 403 | `permission.denied` | 普通成员访问健康设置、编辑/删除无权记录、Bearer Token 访问健康接口 |
| 404 | `not_found` | 成员不存在或已停用（健康路径不返回停用成员数据）、记录/规则/自定义指标不存在、成员与记录不匹配 |
| 409 | `health.version_conflict`（`details` 含 `latestRecord/latestVersion/myChangedKeys/otherChangedKeys/overlapKeys`） | 并发编辑/删除版本过期；新建时同日记录已存在（`reason=record_exists`） |
| 409 | `health.record_deleted` | 正在编辑或删除的记录已被他人删除（`details.memberId/recordDate`） |
| 409 | `health.unit_locked` | 自定义指标有历史值时修改单位 |
| 409 | `health.metric_name_taken` | 自定义指标名称重复或与内置指标/BMI 重名 |
| 409 | `health.metric_in_use` | 删除有历史值的自定义指标 |
| 409 | `idempotency.conflict` | 同一幂等键不同请求体 |
| 422 | `health.metric_not_toggleable` | 尝试停用身高/体重/视力核心指标 |
| 422 | `health.empty_record_use_delete` | PATCH 清空最后一个值但未走删除接口 |
| 422 | `health.rule_not_editable` | 修改只读规则 |
| 422 | `health.reminder_recipients_required` | 开启提醒但未选择接收人 |
| 422 | `health.metric_limit_reached` | 自定义指标达到 20 个上限 |
| 500 | `server.unavailable` | 服务端错误（沿用现有） |

### 3.2 接口清单

| 方法 | 路径 | 权限 | 说明 |
|---|---|---|---|
| GET | `/health/meta` | 有效成员 | 当前配置版本、指标定义（内置+自定义启用项）、优先级配置、年龄分组、当前登录人；供页面与打卡对话框初始化 |
| GET | `/health/overview` | 有效成员 | 有效成员卡片数据：基础资料、最近打卡日期、当前身高/体重/视力最新值及状态 |
| GET | `/health/self/today` | 有效成员 | 本人今天是否有记录（首页「今日已打卡」文案）；返回 `{date, hasRecord}` |
| GET | `/health/members/{id}/summary` | 有效成员，目标有效 | 指定范围图表数据：各指标有数据才返回系列，含最新判定、点级别、参考带与说明 |
| GET | `/health/members/{id}/records` | 有效成员，目标有效 | 指定范围记录明细分页，倒序，含指标摘要判定与 `canEdit/canDelete` |
| GET | `/health/members/{id}/checkin-context` | 有效成员，目标有效 | 打开打卡对话框上下文：日期/成员/顺序/带出源（已有、上次、无）/版本/权限 |
| POST | `/health/assess` | 有效成员 | 判定预览（无写操作）：草稿逐指标合理校验、判定、BMI、范围文案、话术；不触发提醒 |
| POST | `/health/members/{id}/records` | 有效成员，目标有效 | 新建某日记录（`baseVersion=0`），返回记录、最终判定；同日并发冲突返回 409 差异 |
| PATCH | `/health/members/{id}/records/{recordId}` | 本人/创建者/管理员 | 字段级 patch + CAS，返回记录、最终判定；版本过期返回 409 差异 |
| DELETE | `/health/members/{id}/records/{recordId}?baseVersion=` | 本人/创建者/管理员 | CAS 删除整日记录；也用于清空全部值的确认删除 |
| GET | `/health/reminder-logs/{id}/target` | 有效成员 | 通知点击解析提醒目标的成员与日期；返回 `memberId/recordDate/memberName/memberActive` |
| GET | `/health/config` | 管理员 | 配置全量读取：指标、规则默认/覆盖、只读标准表元信息（含 BMI 表来源与版本）、优先级、自定义指标、只读话术预览、提醒设置、`configVersion` |
| PATCH | `/health/config/metrics/{key}` | 管理员 | 仅对非核心内置指标启停 `{enabled}` |
| PUT | `/health/config/standard-rules/{ruleId}` | 管理员 | 修改可编辑规则的阈值覆盖参数 `{params}`；只读规则 422 |
| POST | `/health/config/restore-defaults` | 管理员 | `{scope:'rules' / 'priority' / 'all'}` 恢复默认可调配置；不影响自定义指标与记录 |
| PUT | `/health/config/priority` | 管理员 | 四组顺序与默认展开数量（1–6）保存 |
| POST | `/health/config/custom-metrics` | 管理员 | 新增自定义指标（名称、单位、小数位、可选正常范围、补充句） |
| PATCH | `/health/config/custom-metrics/{id}` | 管理员 | 编辑自定义指标（除单位锁定外）、启停、正常范围、补充句、名称 |
| DELETE | `/health/config/custom-metrics/{id}` | 管理员 | 仅无历史值的自定义指标可删 |
| PUT | `/health/config/custom-metrics/order` | 管理员 | 自定义指标顺序（全部自定义指标 ID 的排序） |
| PUT | `/health/config/reminder` | 管理员 | 超范围提醒开关与接收成员多选 |

### 3.3 读接口契约

**`GET /health/meta`**

```json
{
  "configVersion": "3:2026.12.18:prompt.1",
  "today": "2026-12-18",
  "self": {"id": 1, "displayName": "小明", "role": "admin"},
  "metrics": [
    {"id": 1, "key": "height", "scope": "builtin", "name": "身高", "unit": "cm", "decimals": 1, "inputShape": "single", "subtypes": [], "isCore": true, "enabled": true},
    {"id": 4, "key": "blood_pressure", "scope": "builtin", "name": "血压", "unit": "mmHg", "decimals": 0, "inputShape": "dual", "subtypes": [], "isCore": false, "enabled": true},
    {"id": 5, "key": "blood_glucose", "scope": "builtin", "name": "血糖", "unit": "mmol/L", "decimals": 1, "inputShape": "typed_single", "subtypes": [{"key": "fasting", "label": "空腹"}, {"key": "postprandial", "label": "餐后 2 小时"}], "isCore": false, "enabled": true},
    {"id": 7, "key": "custom_a1b2c3d4", "scope": "custom", "name": "腰围", "unit": "cm", "decimals": 1, "inputShape": "single", "subtypes": [], "isCore": false, "enabled": true}
  ],
  "priority": [
    {"group": "child", "orderedKeys": ["height", "weight", "vision", "blood_pressure", "blood_glucose", "body_fat"], "primaryCount": 3},
    {"group": "young", "orderedKeys": ["weight", "body_fat", "height", "vision", "blood_pressure", "blood_glucose"], "primaryCount": 3},
    {"group": "middle_aged", "orderedKeys": ["blood_pressure", "blood_glucose", "weight", "body_fat", "vision", "height"], "primaryCount": 3},
    {"group": "general", "orderedKeys": ["height", "weight", "vision", "blood_pressure", "blood_glucose", "body_fat"], "primaryCount": 3}
  ],
  "ageBands": [
    {"key": "child", "minAge": 0, "maxAge": 18},
    {"key": "young", "minAge": 19, "maxAge": 39},
    {"key": "middle_aged", "minAge": 40, "maxAge": null}
  ]
}
```

- `metrics` 仅返回启用的内置指标与启用中的自定义指标；设置接口返回含停用项的全量。`inputShape` 取值 `single` / `dual` / `typed_single`；`dual` 固定为主值收缩压、`secondary` 舒张压；`typed_single` 的 `subtypes` 按血糖条件输出。`today` 为服务端按家庭时区计算的今天，前端打卡对话框与首页打卡状态均以它为准，不使用浏览器本地日期。
- `priority.orderedKeys` 始终包含全部 6 个内置键（含停用键，展示时由前端/服务端跳过停用项）；`primaryCount` 默认 3。

**`GET /health/overview`**

```json
{
  "configVersion": "3:2026.12.18:prompt.1",
  "members": [
    {
      "id": 2, "displayName": "小明", "avatarKey": null, "relation": "儿子",
      "gender": "male", "birthDate": "2014-05-20", "ageYears": 12, "profileComplete": true,
      "latestRecordDate": "2026-12-18",
      "current": {
        "height": {"value": "150.2", "unit": "cm", "level": "normal", "direction": "none", "recordDate": "2026-12-18"},
        "weight": {"value": "42.1", "unit": "kg", "level": "normal", "direction": "none", "recordDate": "2026-12-18", "bmi": "18.7"},
        "vision": {"value": "4.8", "unit": "", "level": "attention", "direction": "low", "recordDate": "2026-12-10"}
      }
    }
  ]
}
```

- 仅返回状态为 `active` 的成员，按现有 `users.sort_order, id` 排序；`current` 仅包含身高、体重、视力三个核心指标，各自取该成员历史上最近一条有值记录，可能来自不同日期；无值时为 `null`。状态由服务端按该值记录日期判定；`level` 取值 `normal | attention | recheck | unjudged`，`direction` 取值 `low | high | none`。
- 资料缺失时 `gender`/`birthDate` 为 `null`，`ageYears` 为 `null`，`profileComplete=false`；前端卡片显示“未填生日/资料未填全”，不自行计算判定。

**`GET /health/members/{id}/checkin-context?date=YYYY-MM-DD`**

```json
{
  "member": {"id": 2, "displayName": "小明", "gender": "male", "birthDate": "2014-05-20", "ageYears": 12, "status": "active"},
  "date": "2026-12-18",
  "configVersion": "3:2026.12.18:prompt.1",
  "group": "child",
  "order": ["height", "weight", "vision", "blood_pressure", "blood_glucose", "body_fat", "custom_a1b2c3d4"],
  "primaryCount": 3,
  "source": "existing",
  "sourceDate": "2026-12-18",
  "recordId": 123,
  "version": 4,
  "values": [
    {"metricKey": "height", "value": "150.2"},
    {"metricKey": "weight", "value": "42.1"},
    {"metricKey": "blood_glucose", "value": "4.8", "subtype": "fasting"}
  ],
  "lastGlucoseSubtype": "fasting",
  "canEdit": true,
  "canDelete": true
}
```

- `date` 可省略；省略时由服务端按家庭时区取今天，前端优先传 `meta.today`，不得使用浏览器本地日期。未来日期或早于成员出生日期返回 400（`fields` 指向 `recordDate`）。
- 带出优先级：该日期已有记录（`source=existing`，返回 `recordId/version` 与启用指标的值）＞ 所选日期之前最近一条有值记录（`source=previous`，`sourceDate` 为那条记录日期，返回全部启用指标的值与上次血糖条件）＞ 无（`source=none`，`values=[]`）。所有返回值为标准规范单位（kg、cm、5 分制、mmHg、mmol/L、%）；停用指标不返回；前端换算（斤、视力小数）仅在输入层发生。
- `canEdit/canDelete` 按当前登录人计算：本人、记录创建者、管理员为 true；`canDelete` 仅当 `source=existing`。前端据此切换只读态并隐藏保存/删除；`order` 为该成员记录日期年龄分组顺序（启用指标，内置在前、自定义按排序在后；停用不出现；通用组按 `general`）。

**`GET /health/members/{id}/summary?range=12m&year=2026`**

```json
{
  "member": {"id": 2, "displayName": "小明", "gender": "male", "birthDate": "2014-05-20", "ageYears": 12, "profileComplete": true},
  "range": {"key": "12m", "from": "2025-12-18", "to": "2026-12-18", "label": "近 1 年"},
  "configVersion": "3:2026.12.18:prompt.1",
  "hasAnyRecords": true,
  "rangeHasData": true,
  "truncated": false,
  "charts": [
    {
      "metricKey": "height", "metricId": 1, "name": "身高", "unit": "cm", "decimals": 1, "inputShape": "single",
      "bandNote": "参考标准随年龄变化，不画固定参考带",
      "referenceBands": null,
      "truncated": false,
      "latest": {"recordDate": "2026-12-18", "value": "150.2", "level": "normal", "direction": "none", "prompt": "小明长得不错，身高比上次多了 1.2 cm。"},
      "points": [
        {"recordDate": "2026-06-01", "value": "148.0", "level": "normal", "direction": "none"},
        {"recordDate": "2026-12-18", "value": "150.2", "level": "normal", "direction": "none"}
      ]
    },
    {
      "metricKey": "blood_pressure", "metricId": 4, "name": "血压", "unit": "mmHg", "decimals": 0, "inputShape": "dual",
      "bandNote": "儿童血压参考随年龄/身高变化，不画固定参考带",
      "referenceBands": null,
      "latest": {"recordDate": "2026-12-18", "value": "118", "secondary": "76", "level": "normal", "direction": "none", "prompt": "血压 118/76，正常，记下来了。"},
      "points": [{"recordDate": "2026-12-18", "value": "118", "secondary": "76", "level": "normal", "direction": "none"}]
    },
    {
      "metricKey": "blood_glucose", "metricId": 5, "name": "血糖", "unit": "mmol/L", "decimals": 1, "inputShape": "typed_single",
      "bandNote": null,
      "referenceBands": [{"series": "fasting", "min": "3.9", "max": "6.1", "label": "正常"}],
      "latest": {"recordDate": "2026-12-18", "value": "4.8", "subtype": "fasting", "level": "normal", "direction": "none", "prompt": "空腹血糖 4.8，正常，先存个底。"},
      "points": [{"recordDate": "2026-12-18", "value": "4.8", "subtype": "fasting", "level": "normal", "direction": "none"}]
    },
    {
      "metricKey": "weight", "metricId": 2, "name": "体重", "unit": "kg", "decimals": 1, "inputShape": "single",
      "bandNote": "参考标准随年龄/身高变化，不画固定参考带",
      "referenceBands": null,
      "latest": {"recordDate": "2026-12-18", "value": "42.1", "bmi": "18.7", "bmiLevel": "normal", "usedHeightDate": "2026-12-18", "level": "normal", "direction": "none", "prompt": "体重 42.1 kg，在正常范围里。"},
      "points": [{"recordDate": "2026-12-18", "value": "42.1", "bmi": "18.7", "level": "normal", "direction": "none"}]
    }
  ]
}
```

- `range` 取值：`month`（本月 1 日至今天）、`3m`/`6m`/`12m`（今天往前推 N 个自然月至今天，默认 `12m`）、`year`（需 `year=YYYY`，该年 1 月 1 日至 12 月 31 日，默认当前年）、`all`（全部，`from` 为该成员最早记录日期、`to` 为今天，无记录时为 `null`）；非法范围返回 400；`from/to` 为闭区间 date-only，按家庭时区计算；近 N 月对月末做截断（如 5-31 往前 3 月为 2-28/2-29）。
- `charts` 顺序为**范围内最新一条记录日期**对应年龄分组的优先级顺序（同 `checkin-context.order`），仅返回**该范围内至少有一条数据且启用的指标**；无数据指标不出现（包括自定义指标），不在结果中占位；`hasAnyRecords=false` 表示成员从未有记录；`hasAnyRecords=true && rangeHasData=false` 表示范围无数据，`charts=[]`。`points` 按日期升序；单点也返回；每人每指标最多 5000 点，且全部 chart 合计最多 20000 点/2MB；任一限制命中时该 chart 的 `truncated=true`（顶层 `truncated` 为各 chart 的 OR，兼容旧客户端），只返回最近的点并由前端提示缩小范围。
- 参考带：`referenceBands` 基于范围内**最新记录日期**的判定与标准；单值系列 `series=primary`，血压为 `primary`（收缩压）与 `secondary`（舒张压），血糖按记录条件生成对应 series；可变参考（体重、儿童身高、儿童血压、儿童体脂）与无范围自定义返回 `null` 并给 `bandNote`。所有点只带自身记录日期的 `level/direction`（及体重 `bmi`、血糖 `subtype`），不把最新参考带套到点上。
- `latest` 为该范围内最新一条该指标值，附带服务端生成的话术 `prompt`；`bmi` 仅体重返回；`usedHeightDate` 标明本次 BMI 用了哪一天身高（仅体重 latest/points 返回，点类型可省略）。

**`GET /health/members/{id}/records?range=12m&year=&cursor=&limit=20`**

```json
{
  "range": {"key": "12m", "from": "2025-12-18", "to": "2026-12-18", "label": "近 1 年"},
  "records": [
    {
      "id": 123, "recordDate": "2026-12-18", "version": 4, "updatedAt": 1766000000,
      "createdBy": {"id": 3, "displayName": "妈妈"},
      "updatedBy": {"id": 3, "displayName": "妈妈"},
      "canEdit": true, "canDelete": true,
      "values": [
        {"metricKey": "height", "name": "身高", "value": "150.2", "unit": "cm", "level": "normal", "direction": "none"},
        {"metricKey": "blood_glucose", "name": "血糖", "value": "4.8", "unit": "mmol/L", "subtype": "fasting", "level": "normal", "direction": "none"}
      ]
    }
  ],
  "nextCursor": "MjAyNi0xMi0xOHwxMjM"
}
```

- 仅返回启用指标的摘要值（停用指标不展示）；按 `record_date DESC, id DESC` 排序；`nextCursor` 为空表示没有更多。`canEdit/canDelete` 按当前登录人计算并随行返回，前端不自行推断权限。`createdBy.id != 成员 id` 时前端展示“由 {displayName} 代记”。
- `GET /health/reminder-logs/{id}/target`：有效成员可读，返回 `{"memberId":2,"recordDate":"2026-12-18","memberName":"小明","memberActive":true}`；日志不存在返回 404；成员已停用仍返回 `memberActive=false` 供前端提示；不返回提醒接收人与异常指标详情。

### 3.4 写接口契约

**`POST /health/assess`**

```json
{
  "memberId": 2,
  "recordDate": "2026-12-18",
  "configVersion": "3:2026.12.18:prompt.1",
  "draft": [
    {"metricKey": "height", "value": "150.2"},
    {"metricKey": "weight", "value": "42.1"},
    {"metricKey": "blood_pressure", "value": "118", "secondary": "76"},
    {"metricKey": "blood_glucose", "value": "4.8", "subtype": "fasting"},
    {"metricKey": "custom_a1b2c3d4", "value": "70"}
  ]
}
```

```json
{
  "configVersion": "3:2026.12.18:prompt.1",
  "stale": false,
  "items": [
    {"metricKey": "height", "valueValid": true, "fieldErrors": [], "level": "normal", "direction": "none", "rangeText": "按年龄性别身高标准", "prompt": "...", "bmi": null, "bmiLevel": null, "usedHeightDate": null},
    {"metricKey": "weight", "valueValid": true, "fieldErrors": [], "level": "normal", "direction": "none", "rangeText": "按年龄性别 BMI 标准", "prompt": "...", "bmi": "18.7", "bmiLevel": "normal", "usedHeightDate": "2026-12-18"},
    {"metricKey": "custom_a1b2c3d4", "valueValid": false, "fieldErrors": [{"field": "value", "reason": "最多填 1 位小数"}], "level": "unjudged", "direction": "none", "unjudgedReason": "invalid", "rangeText": "60–100", "prompt": ""}
  ]
}
```

- 入参 `draft` 可只包含部分已填指标；未出现在 `draft` 中的指标不返回判定。每项条件：`value` 必填；血压同时要求 `secondary`；血糖 `subtype` 缺省为成员上次条件或 `fasting`；自定义指标小数位按定义。指标级输入错误放在 `fieldErrors`（`field` 取值 `value`/`secondary`/`subtype`），不使整个请求失败；成员/日期严重非法（成员停用、日期未来/早于出生日期、非启用指标）返回标准 400/404。
- 判定使用当前最新配置；若请求 `configVersion` 与当前不一致，返回 `stale=true` 与当前 `configVersion`（`items` 仍按当前配置计算），前端刷新 `meta` 后重新预览一次。预览结果不写库、不触发提醒。
- 每项 `level`：`normal | attention | recheck | unjudged`；`direction`：`low | high | none`；`unjudgedReason`：`missing_profile | missing_sex | missing_height | age_not_applicable | standard_unavailable | no_rule | invalid | no_data`。`rangeText` 用于提示参考范围，不参与判定。

**`POST /health/members/{id}/records`**（新建）

```json
{
  "recordDate": "2026-12-18",
  "baseVersion": 0,
  "baseValues": [],
  "changes": [
    {"metricKey": "height", "action": "set", "value": "150.2"},
    {"metricKey": "weight", "action": "set", "value": "42.1"},
    {"metricKey": "blood_pressure", "action": "set", "value": "118", "secondary": "76"},
    {"metricKey": "blood_glucose", "action": "set", "value": "4.8", "subtype": "fasting"}
  ]
}
```

- `baseVersion` 新建必须为 0；`changes` 每个 `metricKey` 最多出现一次；新建只允许 `action=set`（`clear` 仅用于 PATCH），`action=set` 带规范值（血压带 `secondary`；血糖可带 `subtype`，未带时优先沿用该日已有记录条件，其次沿用成员上次条件，最后默认 `fasting`）。至少一个 `set` 才能新建；值校验与合理输入范围、日期、成员状态、启用指标全部由服务端校验。成功后返回 201：

```json
{
  "record": {"id": 123, "recordDate": "2026-12-18", "version": 1, "createdBy": {"id": 3, "displayName": "妈妈"}, "updatedBy": {"id": 3, "displayName": "妈妈"}, "canEdit": true, "canDelete": true, "values": [{"metricKey": "height", "name": "身高", "value": "150.2", "unit": "cm", "level": "normal", "direction": "none"}]},
  "evaluations": [
    {"metricKey": "height", "level": "normal", "direction": "none", "prompt": "...", "bmi": null, "usedHeightDate": null},
    {"metricKey": "weight", "level": "normal", "direction": "none", "prompt": "...", "bmi": "18.7", "bmiLevel": "normal", "usedHeightDate": "2026-12-18"}
  ],
  "configVersion": "3:2026.12.18:prompt.1"
}
```

- 并发新建撞上“成员 + 日期”唯一约束时返回 409 `health.version_conflict`（`details.reason="record_exists"`，`latestRecord/latestVersion` 为已存在记录），前端进入冲突面板（视为基线为空，可查看最新或把自己的改动应用到最新记录）。
- **`PATCH /health/members/{id}/records/{recordId}`**：入参结构同新建，但**记录日期不可修改**（需改日期时删除后按新日期新建，避免同日唯一约束与历史判定歧义）；携带 `baseVersion` 与打开对话框时的基线值 `baseValues`（如 `[{"metricKey":"height","value":"148.0"}]`）；`changes` 只含本次实际改动的字段（set 新值或 clear），血糖 set 未带 `subtype` 时沿用该记录原条件或成员上次条件。服务端在 `BEGIN IMMEDIATE` 内校验记录归属、版本与权限，CAS 更新 `version = version + 1`；`changes` 为空返回 400；若清空后记录没有任何值则返回 422 `health.empty_record_use_delete`（前端应先弹确认并改走 DELETE）；隐藏的停用指标不在 `changes` 中，服务端天然保留其原值。成功返回 200，结构同新建响应。
- 版本冲突响应 409：

```json
{
  "error": {
    "code": "health.version_conflict",
    "message": "这条记录刚被家人更新过",
    "details": {
      "reason": "version_mismatch",
      "latestVersion": 5,
      "myChangedKeys": ["height"],
      "otherChangedKeys": ["height", "blood_pressure"],
      "overlapKeys": ["height"],
      "latestRecord": {"id": 123, "recordDate": "2026-12-18", "version": 5, "updatedBy": {"id": 4, "displayName": "爸爸"}, "values": [{"metricKey": "height", "value": "151.0", "unit": "cm"}, {"metricKey": "blood_pressure", "value": "120", "secondary": "80", "unit": "mmHg"}]}
    }
  }
}
```

  - `myChangedKeys` 来自本次 `changes`；`otherChangedKeys` 由服务端比较 `baseValues` 与最新记录值集合得到（含被他人清空的键）；`overlapKeys` 为两者交集。用户选择“保留我的修改”时前端只重放 `myChangedKeys` 对应当前 changes，并带最新 `latestVersion` 重新 PATCH；同字段冲突需前端二次确认。`latestRecord` 内值已按启用指标过滤，停用值不回显，但覆盖写入服务端仍保留。
- **`DELETE /health/members/{id}/records/{recordId}?baseVersion=N`**：必需 `baseVersion` 查询参数；CAS 删除整条记录并级联删除值，返回 204；版本不符返回 409 `health.version_conflict`；记录已不存在/已被删除返回 409 `health.record_deleted`（前端提示“这条记录已被家人删除”，可选择按当前表单内容重新新建）。权限为本人/记录创建者/管理员；成功后不撤回已发送提醒。
- **版本与日期校验**：所有写接口记录日期不得晚于家庭时区今天；成员已填出生日期时日期不得早于出生日期；记录路径 `{recordId}` 必须属于路径 `{id}` 成员，否则 404；停用成员不可写，返回 404/409（统一 404 “成员不存在或已停用”）。

### 3.5 配置接口契约（仅管理员）

**`GET /health/config`** 返回管理员完整配置：

```json
{
  "configVersion": "3:2026.12.18:prompt.1",
  "metrics": [
    {
      "id": 1, "key": "height", "scope": "builtin", "name": "身高", "unit": "cm", "decimals": 1,
      "inputShape": "single", "subtypes": [], "isCore": true, "enabled": true, "sortOrder": 1,
      "rules": [
        {"ruleId": 11, "ruleType": "percentile_lookup", "ageMin": 0, "ageMax": 18, "sex": "any", "subtype": null, "editable": false, "isOverride": false, "rangeText": "P3–P97 / -2SD～+2SD", "sourceNote": "WS/T 423-2022 + WS/T 612-2018", "currentParams": {"tableKey": "height_for_age"}},
        {"ruleId": 12, "ruleType": "simple_range", "ageMin": 19, "ageMax": null, "sex": "any", "subtype": null, "editable": false, "isOverride": false, "rangeText": "仅记录趋势", "currentParams": {"bands": []}}
      ]
    }
  ],
  "priorities": [
    {"group": "child", "orderedKeys": ["height", "weight", "vision", "blood_pressure", "blood_glucose", "body_fat"], "primaryCount": 3, "defaultOrder": ["height", "weight", "vision", "blood_pressure", "blood_glucose", "body_fat"], "defaultPrimaryCount": 3, "updatedAt": 1766000000}
  ],
  "standards": {"version": "<manifest.version>", "source": "<manifest.source>", "availableTables": ["height_for_age", "bmi_for_age", "bp_age_height"], "readonly": true},
  "prompts": {"version": "prompt.1", "readonly": true, "preview": [{"ageGroup": "child", "level": "attention", "direction": "high", "condition": "first", "template": "..."}]},
  "customMetrics": [
    {"id": 7, "key": "custom_a1b2c3d4", "name": "腰围", "unit": "cm", "decimals": 1, "enabled": true, "sortOrder": 1, "normalMin": "60", "normalMax": "100", "lowPrompt": "", "highPrompt": "", "hasHistoryValues": true, "unitLocked": true, "createdAt": 1766000000, "updatedAt": 1766000000}
  ],
  "reminder": {"enabled": false, "recipientUserIds": [2, 3], "recipients": [{"id": 2, "displayName": "小明", "relation": "儿子", "active": true}], "pausedNoRecipients": false, "updatedBy": {"id": 1, "displayName": "妈妈"}, "updatedAt": 1766000000}
}
```

- 规则字段：`editable` 标识是否允许通过 `PUT standard-rules/{ruleId}` 修改；`currentParams` 为合并覆盖后的生效参数，`defaultParams` 可选返回用于设置页展示“默认值”；只读标准表（含 BMI 界值表）与只读话术在设置页仅展示来源、版本与预览。`customMetrics` 包含停用项；`unitLocked/hasHistoryValues` 由 `health_record_values` 计数计算。

**配置写接口：**

| 接口 | 请求体 | 行为与校验 |
|---|---|---|
| `PATCH /health/config/metrics/{key}` | `{"enabled": false}` | 仅内置指标键；核心三指标返回 422 `health.metric_not_toggleable`；非法键 404；成功后递增 revision |
| `PUT /health/config/standard-rules/{ruleId}` | `{"params": {"bands": [...]}}` | 仅 `editable=true` 且指标为内置；否则 422 `health.rule_not_editable`；按规则类型校验参数（数值合法、上界大于下界、band 不重叠、边界含否合法、阈值与展示文本不越界），写 `override_params`；递增 revision；返回更新后规则与 `configVersion` |
| `POST /health/config/restore-defaults` | `{"scope": "rules" / "priority" / "all"}` | `rules`：清空内置可编辑规则 `override_params`；`priority`：重置四组顺序与 `primaryCount=3`；`all` 两者都做；不影响自定义指标、提醒配置与记录；递增 revision；返回完整配置 |
| `PUT /health/config/priority` | `{"groups": [{"group":"child","orderedKeys":[...6个内置键],"primaryCount":3}, ...共4组]}` | 必须恰好包含 4 组、每组 `orderedKeys` 含全部 6 个内置键且不重复、`primaryCount` 在 1–6；否则 400；事务更新并递增 revision；返回完整配置 |
| `PUT /health/config/reminder` | `{"enabled": true, "recipientUserIds": [2,3]}` | 仅管理员；`recipientUserIds` 去重并只能为有效家庭成员（停用/联系人/不存在返回 400 字段错误）；`enabled=true` 时至少 1 位有效接收人，否则 422 `health.reminder_recipients_required`；事务写 setting + 替换接收人；返回最新 reminder 对象；不递增判定用 revision |

**自定义指标接口：**

- `POST /health/config/custom-metrics` 请求：

```json
{"name": "腰围", "unit": "cm", "decimals": 1, "normalMin": "60", "normalMax": "100", "lowPrompt": "最近是不是吃多了？", "highPrompt": "注意一下腰围变化。"}
```

  - 校验：名称 1–12 字符、去除首尾空格、不区分大小写唯一（对全部内置名与所有自定义指标，含停用）、不得为 `BMI`；单位 0–6 字符可空；`decimals` 0–2；自定义指标总数（含停用）≤20，超出 422 `health.metric_limit_reached`；`normalMin/normalMax` 可只填一端/都空，填写时按 `decimals` 精度解析且不得为负，两者都填时 `min≤max`；补充句各 ≤60 字符。
  - 行为：生成 `metric_key="custom_"+8位十六进制`，`sort_order` 取当前自定义最大+1，默认 `enabled=1`；若填了正常范围，同一事务写一条 `health_standard_rules`（`simple_range`、`ageMin=NULL/ageMax=NULL`、`sex='any'`，band 结构为 `<min -> attention/low`、`[min,max] -> normal/none`、`>max -> attention/high`，只填下限时以上下限生成偏低/正常；只填上限生成正常/偏高；只填一端时另一侧无界）；递增 revision；返回 201 指标 DTO 与 `configVersion`。
- `PATCH /health/config/custom-metrics/{id}` 请求可含 `name/unit/decimals/normalMin/normalMax/lowPrompt/highPrompt/enabled/sortOrder` 中任意字段；校验同上；**若存在任意历史值且请求 `unit` 与现值不同，返回 409 `health.unit_locked`**；`name` 唯一校验排除自身；`normalMin/Max` 需同时提交当前/新值形成完整范围再生成规则（或提供 `clearNormalRange:true` 清除范围删除规则）；更新自定义指标与其规则同事务，递增 revision；返回指标与 `configVersion`。
- `PUT /health/config/custom-metrics/order` 请求 `{"metricIds":[7,8,9]}`，必须恰好包含当前全部自定义指标 ID（含停用、按任意顺序），否则 400；写入 `sort_order` 1..n；递增 revision；返回 `customMetrics` 与 `configVersion`。
- `DELETE /health/config/custom-metrics/{id}`：若 `health_record_values` 存在引用返回 409 `health.metric_in_use`（提示只能停用）；否则删除指标、其规则行并递增 revision，返回 204。

### 3.6 现有接口与接口层扩展

- `POST /api/v1/family/members` 请求增加可选 `gender`（`male|female`，空/不传不填）、`birthDate`（`YYYY-MM-DD`，不得晚于今天）；`PATCH /api/v1/family/members/{id}` 的 `memberPatchRequest` 增加 `gender`、`birthDate` 指针字段（`""` 表示清空）；本人可改自己的 `displayName/relation/avatarKey/gender/birthDate`，管理员可改任意成员及角色/状态/财务权限；普通成员改他人仍 403。家庭成员接口使用**扩展成员 DTO**（不修改全局 `model.User.Public()`，避免任务/通讯录等其他接口被动暴露健康资料）；Session 请求输出 `gender`、`birthDate`，**Bearer Token 请求省略这两个字段**（handler 用 `currentToken(r)` 判定），保证 family scope Token 不能读取健康判定输入。`handleMemberPatch` 停用成员时调用 `store.RemoveHealthReminderRecipient` 清理接收人（失败只记 warn 日志，不阻塞停用），其余逻辑保持。
- 迁移回填：`0006_health_info.sql` 中仅对“该 user 关联的 `birthday_dates`（经 `birthdays b ON b.id = birthday_dates.birthday_id` 关联）中恰好存在一条 `calendar='solar' AND year_unknown=0 AND birth_year IS NOT NULL` 的合法日期”的成员写入 `birth_date`；多条候选、农历、年份未知、无档案保持 NULL。SQL 用 `date(printf('%04d-%02d-%02d', birth_year, month, day))` 校验合法（如排除 2-30），并按 user 聚合满足条件的 `birthday_dates` 行数=1 判定唯一。
- `respond.go` 扩展：`ErrorDetail` 与 `APIError` 增加 `Details any`（JSON tag `details,omitempty`），`writeError` 透传；原有字段不变，不破坏既有客户端解析。
- `idempotency.go`：从 `handlers_finance_common.go:304-400` 抽出 `idempotencyLookup/idempotencySave/requestBodyHash/stashRequestBody/stashedBodyHash/writeIdempotent`；提供 `writeIdempotentWithErrorCode(w,r,u,conflictCode,fn)`，财务包装传 `finance_idempotency_conflict`，健康传 `idempotency.conflict`。`server.go` 路由注册前对写路由调用 `stashRequestBody`（现有财务路由同样方式）。
- `openapi.yaml`：增加 `/health/*` 所有路径、请求/响应 schema、`ErrorDetail.details`、成员性别/出生日期字段、通知 sourceType 枚举 `health_reminder`；`handlers_tokens.go` 的 scope 目录不变（不加 health）。


## 4. 数据模型与存储

### 4.1 约定

- 单迁移 `migrations/0006_health_info.sql`，按既有迁移执行器顺序执行；时间戳 `INTEGER` Unix 秒；日期 `TEXT` 仅 `YYYY-MM-DD`；布尔 `INTEGER 0/1`；外键 `PRAGMA foreign_keys=ON`。
- 所有健康指标值统一以 `INTEGER` 定点数存储，放大倍率 `SCALE = 1_000_000`（支持最多 2 位小数还有余量）；接口层使用十进制字符串，服务端用整数解析/格式化；BMI 先用定点整数/大数运算精确计算，half-up 四舍五入保留 1 位小数后，再与 1 位小数界值比较，展示同一 1 位小数值。
- 可配置对象保存 `created_by/updated_by/updated_at`；内置指标定义种子只读关键属性（键、名称、单位、小数位、输入形态、是否核心），家庭通过 `override_params` 与优先级别覆盖，不直接改内置定义行。
- 旧生日档案保持原表结构不变；迁移仅更新 `users.birth_date`，不写回生日提醒档案。
- 只读标准表与话术模板不进数据库，以仓库内嵌版本化数据发布（§4.4），避免迁移 SQL 过大与后台误编辑。

### 4.2 表清单与关键字段

| 表 | 关键字段与约束 |
|---|---|
| `users`（ALTER） | 增加 `gender TEXT CHECK (gender IS NULL OR gender IN ('male','female'))`、`birth_date TEXT CHECK (birth_date IS NULL OR (length(birth_date)=10 AND date(birth_date)=birth_date))`；两列均可空；对应 `model.User` 增加 `Gender *string`、`BirthDate *string`，成员/登录 DTO 输出。 |
| `health_metrics` | `id INTEGER PRIMARY KEY AUTOINCREMENT, metric_key TEXT NOT NULL UNIQUE, scope TEXT NOT NULL CHECK(scope IN ('builtin','custom')), name TEXT NOT NULL, unit TEXT, decimals INTEGER NOT NULL CHECK(decimals BETWEEN 0 AND 2), input_shape TEXT NOT NULL CHECK(input_shape IN ('single','dual','typed_single')), subtype_options TEXT(JSON NULL), is_core INTEGER NOT NULL DEFAULT 0, enabled INTEGER NOT NULL DEFAULT 1, sort_order INTEGER NOT NULL DEFAULT 0, low_prompt TEXT, high_prompt TEXT, created_by INTEGER REFERENCES users(id), created_at INTEGER NOT NULL, updated_at INTEGER NOT NULL`；内置 6 行种子（`height=1, weight=2, vision=3, blood_pressure=4, blood_glucose=5, body_fat=6`），`subtype_options` 仅血糖为 `[fasting, postprandial]`；自定义 `scope='custom'`、`is_core=0`、`input_shape='single'`。 |
| `health_standard_rules` | `id INTEGER PRIMARY KEY AUTOINCREMENT, metric_id INTEGER NOT NULL REFERENCES health_metrics(id) ON DELETE CASCADE, rule_type TEXT NOT NULL CHECK(rule_type IN ('simple_range','derived_bmi','blood_pressure','typed_condition','percentile_lookup')), age_min INTEGER, age_max INTEGER, sex TEXT NOT NULL DEFAULT 'any' CHECK(sex IN ('any','male','female')), subtype TEXT, params_json TEXT NOT NULL, range_text TEXT, source_note TEXT, editable INTEGER NOT NULL DEFAULT 0, override_params TEXT, updated_by INTEGER REFERENCES users(id), updated_at INTEGER NOT NULL`；`age_min/age_max` 为满周岁闭区间，NULL 表示无界；UNIQUE 索引 `(metric_id, rule_type, COALESCE(age_min,-1), COALESCE(age_max,999), sex, COALESCE(subtype,''))`；`editable=1` 用于允许后台调整的成人固定阈值、视力年龄阈值、血糖与体脂等规则；儿童标准表查表规则与核心只读规则 `editable=0`；家庭修改写 `override_params`，默认永远保留在 `params_json`。 |
| `health_priority_configs` | `group_key TEXT PRIMARY KEY CHECK(group_key IN ('child','young','middle_aged','general')), ordered_keys TEXT NOT NULL(JSON 数组，含全部 6 个内置键且不重复), default_order TEXT NOT NULL, primary_count INTEGER NOT NULL DEFAULT 3 CHECK(primary_count BETWEEN 1 AND 6), default_primary_count INTEGER NOT NULL DEFAULT 3, updated_by INTEGER REFERENCES users(id), updated_at INTEGER NOT NULL`；种子四组按 PRD §6.4 默认顺序。 |
| `health_records` | `id INTEGER PRIMARY KEY AUTOINCREMENT, member_user_id INTEGER NOT NULL REFERENCES users(id), record_date TEXT NOT NULL, created_by INTEGER NOT NULL REFERENCES users(id), updated_by INTEGER NOT NULL REFERENCES users(id), version INTEGER NOT NULL DEFAULT 1, created_at INTEGER NOT NULL, updated_at INTEGER NOT NULL`；`UNIQUE(member_user_id, record_date)`；按日期范围查询使用唯一索引反向扫描。 |
| `health_record_values` | `id INTEGER PRIMARY KEY AUTOINCREMENT, record_id INTEGER NOT NULL REFERENCES health_records(id) ON DELETE CASCADE, metric_id INTEGER NOT NULL REFERENCES health_metrics(id), primary_value INTEGER NOT NULL, secondary_value INTEGER, subtype TEXT, created_at INTEGER NOT NULL, updated_at INTEGER NOT NULL`；`UNIQUE(record_id, metric_id)`；`INDEX(metric_id, record_id)`；校验由应用层保证：`dual` 只有血压且 `secondary_value` 必填、`primary_value > secondary_value`；`subtype` 仅血糖且取值 `fasting` / `postprandial`；数值范围与小数位按指标定义校验。 |
| `health_reminder_settings` | 单家庭单行：`id INTEGER PRIMARY KEY CHECK(id=1), enabled INTEGER NOT NULL DEFAULT 0, updated_by INTEGER REFERENCES users(id), updated_at INTEGER NOT NULL`；迁移种子 `(1,0,NULL,now)`；独立于 `user_preferences.notification_prefs`。 |
| `health_reminder_recipients` | `user_id INTEGER PRIMARY KEY REFERENCES users(id) ON DELETE CASCADE, created_at INTEGER NOT NULL`；接收人集合；停用成员由 `handleMemberPatch` 清理并在查询时再次过滤 active。 |
| `health_reminder_logs` | `id INTEGER PRIMARY KEY AUTOINCREMENT, member_user_id INTEGER NOT NULL REFERENCES users(id), record_id INTEGER REFERENCES health_records(id) ON DELETE SET NULL, record_date TEXT NOT NULL, triggered_at INTEGER NOT NULL, operator_user_id INTEGER NOT NULL REFERENCES users(id), config_version TEXT NOT NULL, abnormal_metrics TEXT NOT NULL(JSON 快照), notification_summary TEXT NOT NULL, recipient_ids TEXT NOT NULL(JSON，排除操作者后的接收人), delivered_ids TEXT NOT NULL DEFAULT '[]'(JSON), status TEXT NOT NULL CHECK(status IN ('pending','delivered','partial','skipped','failed')), skip_reason TEXT, attempts INTEGER NOT NULL DEFAULT 0, last_error TEXT, created_at INTEGER NOT NULL, updated_at INTEGER NOT NULL`；`UNIQUE(member_user_id, record_date)` 用作去重占位；`INDEX(status, updated_at)` 支持启动补偿扫描。 |
| `health_config_state` | 单家庭单行：`id INTEGER PRIMARY KEY CHECK(id=1), revision INTEGER NOT NULL DEFAULT 0, updated_at INTEGER NOT NULL`；任何阈值覆盖、顺序、自定义指标变更在同一事务 `revision = revision + 1`；提醒开关/接收人不递增该值。 |

#### 4.2.1 内置指标默认规则种子矩阵

迁移 `0006_health_info.sql` 必须按下列 18 行种子写入 `health_standard_rules`（`metric_id` 对应 §4.2 固定 ID；`age_min/age_max` 为满周岁闭区间，`null` 表示无界；`bands` 缺省按 PRD §7.1 数值生成，`rangeText` 用于界面提示）：

| 编号 | metric_key | rule_type | age_min | age_max | sex | subtype | editable | 参数摘要 | rangeText / 来源 |
|---|---|---|---|---|---|---|---|---|---|
| H1 | height | percentile_lookup | 0 | 18 | any | null | 0 | `{tableKey:height_for_age}` | P3–P97（0–<7 岁）/ -2SD～+2SD（7–18 岁） |
| H2 | height | simple_range | 19 | null | any | null | 0 | `{bands:[],unjudgedReason:no_rule}` | 仅记录趋势 |
| W1 | weight | derived_bmi | 0 | 17 | any | null | 0 | `{lookup:{tableKey:bmi_for_age}}` | 年龄性别 BMI 界值 |
| W2 | weight | derived_bmi | 18 | null | any | null | 1 | `{bands:WS/T 428 四档}` | 成人 BMI 分级 |
| V0 | vision | simple_range | 0 | 2 | any | null | 0 | `{bands:[],unjudgedReason:age_not_applicable}` | 不适用 |
| V3 | vision | simple_range | 3 | 3 | any | null | 1 | `{正常≥4.7；4.4–<4.7 attention；<4.4 recheck}` | 3 岁视力 |
| V4 | vision | simple_range | 4 | 4 | any | null | 1 | `{正常≥4.8；4.5–<4.8 attention；<4.5 recheck}` | 4 岁视力 |
| V5 | vision | simple_range | 5 | 5 | any | null | 1 | `{正常≥4.9；4.6–<4.9 attention；<4.6 recheck}` | 5 岁视力 |
| V6 | vision | simple_range | 6 | null | any | null | 1 | `{正常≥5.0；4.7–<5.0 attention；<4.7 recheck}` | 6 岁及以上视力 |
| B0 | blood_pressure | blood_pressure | 0 | 2 | any | null | 0 | `{bands:[],unjudgedReason:age_not_applicable}` | 婴幼儿不判定 |
| B1 | blood_pressure | blood_pressure | 3 | 17 | any | null | 0 | `{lookup:{tableKey:bp_age_height}}` | 儿童血压参照标准（2017） |
| B2 | blood_pressure | blood_pressure | 18 | null | any | null | 1 | `{bands:成人组合阈值}` | 成人血压分级 |
| G1 | blood_glucose | typed_condition | 0 | null | any | fasting | 1 | `{bands:空腹五档}` | 空腹血糖 |
| G2 | blood_glucose | typed_condition | 0 | null | any | postprandial | 1 | `{bands:餐后五档}` | 餐后 2 小时血糖 |
| F1 | body_fat | simple_range | 0 | 18 | male | null | 1 | `{正常 10–25；超出 attention}` | 儿童宽松参考 |
| F2 | body_fat | simple_range | 0 | 18 | female | null | 1 | `{正常 15–30；超出 attention}` | 儿童宽松参考 |
| F3 | body_fat | simple_range | 19 | null | male | null | 1 | `{<10 attention；10–20 normal；20–25 attention；≥25 recheck}` | 成人男性体脂 |
| F4 | body_fat | simple_range | 19 | null | female | null | 1 | `{<18 attention；18–28 normal；28–32 attention；≥32 recheck}` | 成人女性体脂 |

- 自定义指标不预置规则；创建时若填写正常范围，由 §3.5 动态插入一条 `simple_range`（`age_min/age_max=NULL`、`sex='any'`、`editable=0`）。
- 体脂率区间统一按左闭右开生成 band：成人男 `<10 attention`、`[10,20) normal`、`[20,25) attention`、`≥25 recheck`；成人女 `<18 attention`、`[18,28) normal`、`[28,32) attention`、`≥32 recheck`；儿童男 `[10,25] normal` 其余 attention、儿童女 `[15,30] normal` 其余 attention（儿童不做 recheck）。
- 所有评价器在 `bands=[]` 时按 `params_json.unjudgedReason` 返回 `unjudged`（`no_rule` 或 `age_not_applicable`，缺省 `no_rule`）；`blood_pressure` 的 B0 与 `simple_range` 的 V0 均按此处理。
- 种子加载后校验：同一 metric 的规则年龄区间按 sex/subtype 维度无重叠、儿童/成人切换点齐全（height 18/19、weight 17/18、BP 17/18）、每条规则 `params_json` 可解析；否则启动失败。

### 4.3 存储与事务要点

- **记录新建**：`BEGIN IMMEDIATE` → 校验成员 active、日期、`baseVersion=0` → 校验 `changes` 全部指标启用且合法 → 插入 `health_records(version=1,created_by=updated_by=操作者)`，批量插入/更新值（`action=set`；`action=clear` 无实际值可忽略）→ 校验至少一个值 → 提交。唯一约束冲突映射为 409 `health.version_conflict(reason=record_exists)` 并带已存在记录摘要。幂等键检查在事务外层按现有模式先查 `idempotency_keys`。
- **记录编辑**：`BEGIN IMMEDIATE` → 按 `recordId/member_user_id` 读取记录（不存在映射 `health.record_deleted`）→ 比较 `version != baseVersion` 返回冲突；在事务内基于 `baseValues` 与最新值计算 `otherChangedKeys`（最新值集合包含启用指标；停用指标不参与展示差异）、`overlapKeys` → 应用 `changes`（set 用 `INSERT ... ON CONFLICT(record_id, metric_id) DO UPDATE`；clear 删除该指标值）→ 若应用后记录值数为 0 回滚并返回 422 `health.empty_record_use_delete` → `UPDATE health_records SET version=version+1, updated_by=?, updated_at=? WHERE id=? AND version=?` 校验影响行数 → 提交。停用指标值不因 patch 被触碰。
- **记录删除**：`BEGIN IMMEDIATE` → 校验记录存在与版本 → `DELETE FROM health_records WHERE id=? AND version=?`，级联删除值 → 提交；版本不符走冲突，记录不存在返回 `health.record_deleted`。
- **保存后判定与提醒**：保存事务前加载当前配置快照（含 `configVersion`）；保存事务提交后用同一快照与提交后的记录/历史数据计算最终判定话术。提醒编排另起短事务：仅当提醒开启且记录中存在非正常判定时继续（首次保存全部正常不落日志；若之后编辑首次出现异常，该次保存按首次触发占位并提醒一次；一旦占位同日不再发送）；用 `INSERT INTO health_reminder_logs(...) VALUES(...) ON CONFLICT(member_user_id, record_date) DO NOTHING` 原子占位，`RowsAffected=0` 说明已触发过直接返回；若排除操作者后无接收人，插入时直接 `status='skipped', skip_reason='no_recipient', attempts=0`；否则先插入 `status='pending', attempts=0` 再投递。投递事务/步骤逐收件人执行 `INSERT INTO inbox_notifications(user_id, source_type, source_id, summary, actor_id, occurrence_date, idempotency_key, created_at) VALUES(?, 'health_reminder', ?, ?, NULL, ?, ?, ?) ON CONFLICT(idempotency_key) DO NOTHING`，幂等键 `health:reminder:{memberId}:{recordDate}:u{uid}`；随后更新 `delivered_ids`、`attempts=attempts+1` 与状态（全部成功 `delivered`；部分成功 `partial`；全部失败且 attempts<2 置 `pending` 以便启动补偿，attempts≥2 置 `failed`；代码层约定 `pending/partial/failed` 均可被启动扫描）。投递失败仅更新日志 `last_error` 并记结构化日志，不影响已提交的打卡响应。
- **启动补偿**：`ReconcileHealthReminders(ctx)` 查询 `SELECT ... FROM health_reminder_logs WHERE status IN ('pending','partial','failed') AND attempts < 2 ORDER BY id LIMIT 100`，逐条按 `notification_summary` 与 `recipient_ids - delivered_ids` 补投；补投前 join `users` 校验接收人仍为 `active`，跳过已停用/不存在接收人并写 warn，剩余为空则状态置 `skipped`；继续使用幂等键 `ON CONFLICT DO NOTHING`，`attempts+1`，更新最终状态；失败记录 `last_error` 与日志，不删除日志。
- **配置写入**：`health_config_state.revision` 更新与配置变更同事务；保存前校验（核心指标不可停用、规则参数合法、优先级四组六键、自定义指标上限/重名/范围、单位锁定）在事务内再次读取校验，避免并发绕过。
- **自定义指标单位锁定**：`PATCH custom-metrics/{id}` 在同一事务 `SELECT COUNT(1) FROM health_record_values WHERE metric_id=?`；>0 且 `unit` 变化返回 `health.unit_locked`；删除同理 >0 返回 `health.metric_in_use`。正常范围修改同步更新其规则行 `params_json`（自定义指标规则行 `editable=0`，不进入通用规则覆盖接口）。
- **旧生日回填**：迁移中按用户聚合 `birthday_dates`，仅当满足 `calendar='solar' AND year_unknown=0 AND birth_year IS NOT NULL AND date(printf('%04d-%02d-%02d', birth_year, month, day)) = printf('%04d-%02d-%02d', birth_year, month, day)` 的行数恰好为 1（且经 `birthdays b ON b.id = birthday_dates.birthday_id` 满足 `b.user_id = users.id`）时 `UPDATE users SET birth_date = ... WHERE id = ... AND birth_date IS NULL`；不满足条件的保持 NULL；不修改 birthdays/birthday_dates。可执行口径：

```sql
UPDATE users
SET birth_date = (
  SELECT printf('%04d-%02d-%02d', bd.birth_year, bd.month, bd.day)
  FROM birthday_dates bd
  JOIN birthdays b ON b.id = bd.birthday_id
  WHERE b.user_id = users.id
    AND bd.calendar = 'solar'
    AND bd.year_unknown = 0
    AND bd.birth_year IS NOT NULL
    AND date(printf('%04d-%02d-%02d', bd.birth_year, bd.month, bd.day))
        = printf('%04d-%02d-%02d', bd.birth_year, bd.month, bd.day)
)
WHERE users.birth_date IS NULL
  AND (
    SELECT COUNT(*)
    FROM birthday_dates bd
    JOIN birthdays b ON b.id = bd.birthday_id
    WHERE b.user_id = users.id
      AND bd.calendar = 'solar'
      AND bd.year_unknown = 0
      AND bd.birth_year IS NOT NULL
      AND date(printf('%04d-%02d-%02d', bd.birth_year, bd.month, bd.day))
          = printf('%04d-%02d-%02d', bd.birth_year, bd.month, bd.day)
  ) = 1;
```

- 回填后 `users.birth_date` 仍受 `CHECK (birth_date IS NULL OR (length(birth_date)=10 AND date(birth_date)=birth_date))` 约束；迁移测试覆盖：唯一公历已知年份（回填）、两条公历档案（不回填）、农历（不回填）、year_unknown=1（不回填）、非法 2-30（不回填）、已有 `birth_date`（不覆盖）。

### 4.4 内嵌只读标准表与话术

- 目录：

```text
internal/health/
├─ standards/
│  ├─ manifest.json          # version / source / table 元信息与校验和
│  ├─ height_for_age.json    # 0–<19 岁年龄性别身长/身高标准（已交付 v1.0.0）
│  ├─ bmi_for_age.json       # 0–<18 岁年龄性别 BMI 标准界值（已交付 v1.0.0）
│  └─ bp_age_height.json     # 3–<18 岁年龄+身高区间血压参照（已交付 v1.0.0）
└─ prompts/
   └─ templates.json         # prompt.1 版本话术矩阵
```

- `manifest.json` 声明 `{"version","effectiveDate","source","tables":{"height_for_age":{file,version,sha256,sources},"bmi_for_age":{...},"bp_age_height":{...}}}`；三张表已在 2026-12-18 全部提供（A1/B-1 关闭），`standards.go` 使用 `go:embed` 加载并校验：声明表齐全、SHA-256 与清单一致、性别齐全、年龄区间连续覆盖且无缺口/重叠、行内阈值顺序合法（身高 `lowThreshold <= median <= highThreshold`；BMI `underweightBelow <= overweightMin < obesityMin`；血压 `p50 <= p90 <= p95 <= p99` 且身高区间首尾开放、相邻连续）、来源与版本必填。数值字段按表校验：`height_for_age` 允许 1–2 位小数（WS/T 612 界值为 2 位小数，如 `113.51`）；`bmi_for_age` 固定 1 位小数；`bp_age_height` 的 `sbp/dbp` 为整数；7–18 岁身高行的 `p3/p10/p25/p50/p75/p90/p97` 与 `minus3sd/plus3sd` 允许为 `null`。任一校验失败启动失败，不提供“缺失表也可上线”的开关。运行时若配置引用了未加载表，返回 `standard_unavailable` 并记录一次 warn（仅防御性降级）。
- `height_for_age.json`（v1.0.0，SHA-256 `71316b6e...`，男女各 56 行共 112 行，覆盖 `[0,228)` 月）：
  - `0 ≤ 月龄 < 84`：WS/T 423—2022 表 A.3/A.4 的 P3/P10/P25/P50/P75/P90/P97 与表 B.3/B.4 的 -3SD～+3SD；`lowThreshold=P3`、`highThreshold=P97`；0–23 月逐月、24–<84 月每 3 月一行（81 月行覆盖 `[81,84)`）。
  - 查表规则：取不大于当前完成月龄的最近一行；24–<84 月等价于 `floor(月龄/3)*3`（25、26 月取 24 月行，27 月取 27 月行，…，81 月行覆盖 81–<84 月）。
  - `84 ≤ 月龄 < 228`：WS/T 612—2018 表 A.1/A.2 的 -2SD/-1SD/中位数/+1SD/+2SD；`lowThreshold=-2SD`、`highThreshold=+2SD`，按周岁整岁分组（18 岁行覆盖 `[216,228)`）。
  - 判定：`< lowThreshold` 偏低·需关注；`[lowThreshold, highThreshold]` 正常；`> highThreshold` 偏高（上等）仅记录、不提醒。两段在 7 岁衔接（6岁9月 P3 与 7岁 -2SD 相差约 1 cm），按各标准原文执行。
- `bmi_for_age.json`（v1.0.0，SHA-256 `bf265e37...`，男女各 66 行共 132 行，覆盖 `[0,216)` 月）：0–<7 岁 WS/T 423—2022 表 B.9/B.10 的 -2SD/+1SD/+2SD；7–<18 岁 WS/T 456—2014 表 B.1 + WS/T 586—2018 表 1；`月龄 ≥216` 起改用 WS/T 428—2013 成人阈值，不查本表。判定前 BMI 先 half-up 保留 1 位小数。
- `bp_age_height.json`（v1.0.0，SHA-256 `abe6c51b...`，男女各 105 行共 210 行，覆盖 3–17 岁 × 7 个身高区间）：《中国 3～17 岁儿童性别、年龄别和身高别血压参照标准》（2017）表 3/表 4。查表直接用 `sex + 完成年龄(周岁) + 取整身高(cm)` 定位行，不再先估算身高百分位；行内 `sbp/dbp` 各含 P50/P90/P95/P99。判定：任一项 ≥P99 或 SBP≥140 或 DBP≥90 → 建议复查；P95–<P99 → 偏高·需关注；P90–<P95 → 正常高值·需关注；SBP<90 或 DBP<60 → 偏低·需关注；其余正常。收缩压与舒张压分别判定后取最严重等级。`年龄 <3 岁` 不判定（`age_not_applicable`），`≥18 岁` 转成人固定阈值；身高缺失时仅保留绝对极端值提示，其余返回 `unjudged(missing_height)`。
- 儿童 BMI 标准表（`internal/health/standards/bmi_for_age.json` v1.0.0，SHA-256 `bf265e37a4c0e5f2a464a645a644be79ccdee999fbd4b5ed43cf52dad729349a`，男女各 66 行共 132 行，连续覆盖 `[0,216)` 月）：
  - `0 ≤ 月龄 < 84` 使用 WS/T 423—2022 表 3、表 B.9（男）/B.10（女）：`underweightBelow` 取 `-2SD`、`overweightMin` 取 `+1SD`、`obesityMin` 取 `+2SD`；消瘦/重度消瘦合并为偏瘦，肥胖/重度肥胖合并为肥胖；行覆盖 0–23 月逐月、24–<84 月每 3 月（81 月行覆盖 `[81,84)`）。
  - `84 ≤ 月龄 < 216` 使用 WS/T 456—2014 表 B.1 与 WS/T 586—2018 表 1：偏瘦覆盖轻度与中重度消瘦，`underweightBelow = 轻度消瘦上限 + 0.1`（BMI 按 1 位小数比较时等价于 `≤ 轻度消瘦上限`）；`overweightMin`/`obesityMin` 取表 1 超重/肥胖界值；按半岁分组向下取组 `floor(月龄/6)*6`。
  - `月龄 ≥ 216`（满 18 周岁起）不在本表范围，按 WS/T 428—2013 成人固定阈值（`<18.5/24.0/28.0`）；BMI 判定先 half-up 保留 1 位小数再比较；`偏瘦/超重→attention`、`正常→normal`、`肥胖→recheck`。
  - 来源核验：WS/T 423—2022、WS/T 456—2014、WS/T 586—2018、WS/T 428—2013 官方 PDF；百度健康等科普页面不作为表数据来源。
- 血压儿童查表：身高来源优先级为“草稿中本次有效身高 ＞ 该记录日期之前最近一条有效身高”，取整后直接用 `sex + 完成年龄(周岁) + 取整身高(cm)` 在 `bp_age_height` 中定位身高区间行（首行 `<x`、末行 `≥y`、中间连续），取该行收缩压/舒张压的 P50/P90/P95/P99；不再先由 `height_for_age` 估算身高百分位。年龄 <3 岁不判定；≥18 岁转成人阈值；缺身高或性别时仅保留绝对极端值（≥140/≥90）复查提示，其余返回 `unjudged`。
- 话术模板 JSON 结构：`{"version":"prompt.1","templates":[{"ageGroup":"child","level":"attention","direction":"high","condition":"first","metricKey":"vision","template":"..."}]}`；查找顺序 `metricKey 精确 + ageGroup + level + direction + condition` → `metricKey 精确 + ageGroup + level + direction + condition='any'` → `通配 ageGroup + level + direction + condition`；内置指标特殊补充句按 `metricKey` 映射在 `prompts.go` 固定（血压复测、血糖医院抽血、视力验光、儿童身高睡眠饮食、体脂结合 BMI），自定义指标补充句读数据库；启动时校验占位符仅允许白名单 `{name}{metric}{value}{unit}{range}{prev}{diff}{age}`。

## 5. 对象生命周期

| 对象 | 创建 | 编辑 | 删除 | 状态流转 | 关联约束 |
|---|---|---|---|---|---|
| 成员健康资料（`users.gender/birth_date`） | 管理员在新增成员表单/成员编辑中可选填写；成员本人通过资料补全弹窗填写；创建时校验性别枚举、出生日期合法且不晚于今天 | 本人可改自己的两项；管理员可改任意成员；成员接口 `PATCH /family/members/{id}` 扩展字段；他人普通成员 403；清空传空字符串；无审计表，记录 `updated_at` | 不删除字段值（成员停用保留资料）；成员无物理删除；停用后健康卡片隐藏，恢复后重新展示 | 未填（NULL）↔ 已填；出生日期可从有值改为空或改写；修改后历史记录判定按记录日期重新计算 | 生日提醒档案独立不联动；旧档案迁移只做一次且仅唯一公历已知年份；成员停用触发清理提醒接收人 |
| 健康记录 `health_records` | 任意有效成员可为任意有效成员新建；必填 `recordDate`、至少一个 `set` 指标；初始 `version=1`；日期不可未来、不可早于已填出生日期；写 `created_by/updated_by` | 本人/创建者/管理员；字段级 patch + `baseVersion` CAS；每次成功编辑 `version+1`；停用指标保留原值；冲突返回最新记录与字段差异；空记录不允许 patch 清空 | 本人/创建者/管理员，CAS 删除并级联值；清空全部值走删除确认；删除不撤回已发通知；已删除记录的通知点击仍可定位成员并提示 | 无业务状态；并发版本推进；成员停用后不可读写（数据保留）；成员恢复后恢复可读；同日唯一 | 唯一 `(member_user_id, record_date)`；值级联删除；`health_reminder_logs.record_id` 删除时置 NULL；通知 `source_id` 指向提醒日志而非记录，不受记录删除影响 |
| 指标值 `health_record_values` | 随记录新建/编辑 set 写入；按指标类型校验主/辅值、测量条件、小数位与合理范围 | 编辑记录时覆盖或清除单指标值；主值/辅值/条件同事务替换；指针值以 1e6 定点存储 | 随记录删除级联；单指标清空即删除该值行；自定义指标有值时禁止删除定义 | 无独立状态；随记录版本变化；判定结果实时计算不落库 | 外键 `record_id ON DELETE CASCADE`；`metric_id` 引用指标定义；自定义指标删除前必须无值；唯一 `(record_id, metric_id)` |
| 内置指标与标准规则覆盖 | 迁移种子 6 个内置指标和默认规则；标准规则 `params_json` 为默认值，可编辑规则 `editable=1` | 管理员可启停非核心内置指标（血压/血糖/体脂率）；可编辑规则改阈值写 `override_params`；核心三项停用返回 422；只读规则不可改；恢复默认清空覆盖 | 内置指标不可删除；规则随指标级联（内置无删除入口）；恢复默认只是清空覆盖不是删除行 | 启用↔停用（非核心）；覆盖存在↔无覆盖（恢复默认）；修改递增 `health_config_state.revision` | 被值表引用；被优先级配置引用键名（停用仍在有序列表但展示跳过）；百分位表只读外部引用 |
| 自定义指标 | 管理员创建；名称唯一（含内置与停用）、1–12 字符、不得为 BMI；总数上限 20（含停用）；设置单位/小数位/可选正常范围/补充句；初始 `enabled=1`，排序在自定义末尾 | 管理员可改名称、小数位、正常范围、补充句、启停、排序；**存在任意历史值时单位锁定**（409）；正常范围变更同步更新其规则行；名称唯一校验；递增 revision | 仅管理员；`health_record_values` 无引用时可硬删除并删规则行；有历史值返回 409 只能停用；删除递增 revision | 启用↔停用；停用后打卡、图表、记录摘要不显示但值保留；重新启用恢复；单位锁定（有值）↔ 解锁（所有值被删除后） | 规则行与指标同生命周期；停用/删除不级联删历史值；排序接口需覆盖全部自定义指标 ID |
| 年龄分组优先级配置 | 迁移种子 4 组默认顺序与 `primary_count=3` | 管理员上移/下移调整顺序（须含全部 6 个内置键）、修改默认展开数量 1–6；更新 `updated_by/updated_at` 与 revision；自定义指标固定置尾不参与 | 不可删除，只能恢复默认（覆盖写回默认值）；不影响自定义指标 | 自定义顺序↔默认顺序；停用指标保留在顺序列表中展示跳过；重新启用回到原顺序位置 | 仅引用内置指标键；不存自定义指标 ID |
| 超范围提醒配置与接收人 | 迁移种子单行 setting `enabled=0` 与空接收人；管理员开启并保存接收人 | 管理员修改开关与接收人集合；事务替换接收人；`enabled=true` 至少 1 位有效成员；停用成员从接收人表删除，名单为空且开关仍开时查询返回 `pausedNoRecipients=true`（等效暂停） | 不支持删除配置行；关闭开关保留接收人；成员停用级联清理接收人；恢复开启不补发历史 | 关闭↔开启；有效暂停（无接收人）→ 重新选人恢复；`updated_by/updated_at` 更新 | 接收人必须是 active 家庭成员（非联系人）；独立于 `notification_prefs`；读取设置仅管理员 |
| 超范围提醒日志 `health_reminder_logs` | 打卡保存后存在异常且提醒开启时，按成员+记录日期原子占位创建；记录异常快照、摘要、接收人快照、配置版本；初始 `pending` 或 `skipped`(无接收人) | 投递归逐步更新 `delivered_ids/attempts/status/last_error`；启动补偿再尝试一次；不编辑快照与接收人范围 | 不删除；永久保留用于去重与排障；记录删除时 `record_id` 置空但日志保留 | `pending → delivered/partial/failed`；`partial/failed` 在 `attempts<2` 时可被启动补偿再投；`skipped` 为终态；`delivered` 为终态；无接收人不再补发；开关关闭后不再产生新日志 | `UNIQUE(member_user_id, record_date)`；`record_id` 可空；`source_id` 被站内通知引用；同成员同日期只触发一次；操作者排除在接收人外 |
| 站内通知（health_reminder） | 提醒投递时逐收件人写入 `inbox_notifications`，`source_type='health_reminder'`、`source_id=提醒日志 id`、`occurrence_date=记录日期`、幂等键唯一 | 只允许用户点击/全部已读更新 `read_at`；不编辑正文；通知内容为触发时摘要快照 | 不物理删除；`invalidated_at` 首期不由健康模块设置（删除记录/改正常不撤回通知）；成员停用后仍保留但点击提示停用 | 未读→已读；重试投递同幂等键不重复插入 | 唯一 `idempotency_key`；`source_id` 关联提醒日志；收件人必须为有效成员；通知点击通过目标解析接口跳 `/health?member=&date=` |

## 6. 依赖与集成

### 6.1 成员与家庭

- `model.User` 增加 `Gender *string`、`BirthDate *string`；`store.CreateUserTx`/`UpdateUser`/`scanUser` 读写新列；成员创建/修改接口扩展字段并校验（`gender` 枚举、`birthDate` 合法日期且不晚于今天）。`FamilyView` 新增/编辑成员表单增加可选“性别”“出生日期”（与现有生日提醒档案表单分开说明），成员卡片详情展示性别与出生日期；`SettingsView` 个人资料不做健康字段编辑，统一走 `HealthMemberCard` 的“补全资料”弹窗调用成员 PATCH（仅本人两项字段）。
- `handleMemberPatch` 停用分支在现有 `PauseTemplatesByUser` 旁调用 `store.RemoveHealthReminderRecipient(ctx, target.ID)`，失败 `slog.Warn("health.reminder_recipient_cleanup_failed", ...)` 不阻塞停用。成员恢复后不会自动恢复接收人，需要管理员重新选择。
- 成员停用后 `overview` 不返回、健康读写路径返回 404；健康记录与值保留；成员恢复后重新出现。成员无物理删除。

### 6.2 导航、入口与前端集成

- `AppShell.vue`：将现有扁平 `navItems` 改为支持分组的数据结构；桌面侧边栏「家庭」可展开，下含「成员」`/family` 与「健康信息」`/health`；进入这两个路由时自动展开与高亮；侧边栏收起为图标态时悬停/点击浮出子项；`router/index.ts` 增加 `/health` 懒加载路由，`/family` meta 标题改为「成员」。手机端沿用现有抽屉（`showMobileNav`），抽屉内渲染可展开“家庭”分组与两个子项，不新增底部导航。
- 悬浮创建入口（`createActions`）扩展菜单项支持 `action: 'route' | 'dialog'`；新增「健康打卡」项打开全局对话框（本人模式），全站非设置页可见；原有事项保持路由跳转。`AppShell` 挂载唯一 `HealthCheckinDialog`，由 `useHealthCheckinStore` 控制；关闭后焦点返回触发按钮。
- `HomeView.vue` 问候栏右侧新增「健康打卡」按钮，动态读取 `GET /health/self/today`：有记录显示「今日已打卡」，点击打开当天本人对话框；无记录显示「健康打卡」；不新增首页卡片、不改首页卡片注册表与 dashboard 后端。
- `HealthView.vue` 结构：顶部标题 + 管理员「健康设置」按钮；成员卡片网格/手机横向滑动条；选中成员详情（时间范围选择器、图表网格、记录明细）。支持深链接 query：`?member=<id>&date=YYYY-MM-DD` 选中成员并定位日期；`?checkin=<成员id>&date=<日期>` 打开对应成员/日期的打卡对话框（PRD §4.2，用于外链/通知扩展）；`member` 不存在/停用回退第一位有效成员；定位日期不在当前范围时自动切到包含该日期的范围或提示；加载完成后保留或清理 query 以支持刷新。
- 时间范围状态：`range` 取值 `month|3m|6m|12m|year|all` + `year`；默认 `12m`；切换成员保留范围；刷新恢复选中成员（localStorage 或会话缓存）且范围回默认（遵循 PRD §4.3/5.4）。前端不自行计算日期边界，发送 `range/year` 由服务端计算并回传 `range.from/to/label`。

### 6.3 通知集成

- 新写通知统一走 `store/health_reminders.go` 的 `insertHealthNotification`（直接操作 `inbox_notifications`，字段 `source_type='health_reminder'`、`actor_id=NULL`、`occurrence_date=record_date`、`summary=notification_summary`、`idempotency_key=health:reminder:{memberId}:{recordDate}:u{userId}`）；不改通知表结构，不写 `user_preferences.notification_prefs`，不受个人通知偏好过滤（PRD 家庭级配置即授权）。
- 现有通知读取/未读接口无需改后端；`web/src/components/NotificationPanel.vue` 的 `sourceType` 映射新增 `health_reminder`：点击先 `GET /health/reminder-logs/{sourceId}/target`，成功 `router.push({path:'/health', query:{member, date}})`；`memberActive=false` 时 toast“该成员已停用”并跳 `/health`；接口 404 时 toast“这条提醒指向的记录已失效”；不新增通知分组/筛选。通知标题与正文由服务端生成快照，包含成员名、指标值/条件、方向与记录日期，不含诊断结论与账号信息。
- `GET /health/reminder-logs/{id}/target` 实现注意权限：仅要求登录有效成员（健康信息全员可见），不返回异常指标与接收人；`invalidated_at` 不参与判断（健康通知首期不失效）。

### 6.4 管理员配置与恢复默认

- 配置写接口全部集中在 `handlers_health_config.go`，在 handler 入口与 store 事务内双重校验管理员角色；每次成功写入（除提醒配置）更新 `health_config_state.revision` 与对应 `updated_by/updated_at`，并 `slog.Info("health.config.updated", "scope", ..., "actor_id", ..., "revision", ...)`。
- `HealthSettingsPanel` 四区复用：健康页右上角和管理员设置页 家庭设置 → 健康信息 使用同一组件；设置页挂载在现有 `SettingsView` 管理员家庭设置面板内（新增“健康信息”子区，不在个人偏好区）；普通成员看不到入口。
- 恢复默认：`scope=rules` 清空内置规则 `override_params`；`scope=priority` 将 `ordered_keys/default_order` 与 `primary_count/default_primary_count` 写回默认；`scope=all` 两者都执行；不删除自定义指标、不改提醒配置、不清记录；返回最新完整配置与 `configVersion`，前端替换本地 meta。

### 6.5 启动、审计与未接入模块

- **启动补偿**：`cmd/server/main.go` 在 `store.Open` 与路由准备完成后、`ListenAndServe` 前创建 `health.ReminderService` 并调用 `ReconcileHealthReminders(context.WithTimeout(ctx, 5*time.Second))`；结果仅写日志（扫描数/成功数/失败数），失败不阻止启动。不向现有 `internal/jobs.Scheduler` 注册健康任务，避免每 tick 重复重试。
- **幂等重构**：从财务 handler 抽出 `idempotency.go` 属于共享设施整理，必须保留原财务 `finance_idempotency_conflict` 行为与既有测试；健康写接口使用通用 `idempotency.conflict`。`stashRequestBody` 需在 `server.go` 对健康写路由同样生效。
- **审计**：不写现有 `audit_logs`（财务审计权限与页面属 finance 范围），不新增审计表/审计接口；靠 `updated_by/at` 与结构化日志（§10）；`health_reminder_logs` 承担提醒去重与排障。
- **未接入**：不新增首页卡片、dashboard 接口、全局搜索分支、时光轴投影、CSV 导出、API Token scope、通讯录/联系人入口；不修改现有通知偏好设置与财务模块表结构（仅共享抽取幂等 helper 与 `respond.go` 增加可选 details）。

## 7. 异常、降级、幂等与并发

### 7.1 幂等与冲突矩阵

| 操作 | 幂等/并发控制 | 冲突与重放行为 |
|---|---|---|
| 打卡新建 `POST .../records` | `Idempotency-Key` + `idempotency_keys` 请求 hash 存储响应；DB `UNIQUE(member_user_id, record_date)` + `baseVersion=0` | 同键同请求重放首次 201 响应；同键不同请求 409 `idempotency.conflict`；不同键并发新建同日撞唯一约束返回 409 `health.version_conflict(reason=record_exists)` 带已存在记录，由前端冲突面板处理 |
| 打卡编辑 `PATCH .../records/{id}` | `Idempotency-Key`；`baseVersion` CAS + 事务内更新 `version=version+1`；`baseValues` 仅用于差异展示不参与写入 | 版本过期返回 409 差异面板；同字段重叠需前端二次确认后带最新版本重试；同键重放首次响应不重复加版本；不存在的记录返回 `health.record_deleted` |
| 打卡删除 `DELETE .../{id}?baseVersion=` | `Idempotency-Key`；`DELETE ... WHERE id=? AND version=?` | 版本过期 409 冲突；已被删除返回 `health.record_deleted`；同键重放 204；删除不触发提醒撤回 |
| 判定预览 `POST /health/assess` | 无写入天然幂等；按请求 `configVersion` 返回 `stale` | 不产生记录或提醒；并发大量预览只读，前端防抖与取消旧请求 |
| 提醒占位与投递 | `UNIQUE(member_user_id, record_date)` + `INSERT ... ON CONFLICT DO NOTHING` 占位；`inbox_notifications.idempotency_key` 唯一；`attempts` 限 2 | 多请求/补偿并发占位只有一个成功；已在投递中的 `pending` 记录不会重复创建；重复投递同幂等键不产生第二条通知；`skipped/delivered` 终态不再处理 |
| 自定义指标创建/编辑/删除/排序 | 管理员操作事务内校验名称唯一、上限 20、单位锁定、值引用计数；名称唯一可由查询+事务串行保证（单写者 SQLite） | 重名 409 `health.metric_name_taken`；有值改单位 409 `health.unit_locked`；有值删除 409 `health.metric_in_use`；并发配置保存后写覆盖前写并返回最新 revision（管理员低并发，不做乐观锁） |
| 规则/优先级/恢复默认 | 事务内校验并 `revision+1` | 不合法参数 400/422 不落库；并发管理员保存后写覆盖前写，前端保存后用响应配置整体替换本地状态 |
| 提醒配置/接收人 | 事务内替换接收人并校验有效 active 成员；开启需 ≥1 人 | 传无效/停用/联系人 ID 返回 400 字段错误；开启无接收人 422；并发保存后写覆盖前写 |
| 成员停用清理接收人 | `handleMemberPatch` 停用事务提交后/内调用删除接收人行 | 删除失败不影响停用只记 warn；接收人查询始终 join users active 兜底；名单空且开关开返回 `pausedNoRecipients=true` |
| 通知点击目标解析 | GET 无副作用 | 日志/成员不存在 404；成员停用返回 `memberActive=false`；通知已读仍由现有接口幂等更新 |

### 7.2 并发与一致性边界

- **SQLite 写串行**：所有健康写操作使用 `BEGIN IMMEDIATE`，配合现有 busy timeout；禁止在事务内发起 HTTP/日志阻塞操作。记录写事务与提醒投递分属两个短事务，打卡事务先提交，提醒失败不回滚。
- **成员状态并发**：保存事务内重新查询目标成员是否 active 与出生日期；停用请求与打卡并发时，先拿到写锁的一方生效；停用后提交的打卡返回 404；停用清理接收人可能晚于并发的提醒评估，提醒评估时再次查询 active 接收人。
- **配置变更与判定**：保存请求在事务开始时加载一份配置快照（指标/规则/优先级/标准表版本），最终判定与提醒均使用同一快照并在响应与提醒日志记录 `configVersion`；管理员在并发中提交新配置时，已开始的打卡仍按旧快照判定并返回旧版本号，下一次请求使用新快照，前端发现版本变化刷新配置。预览请求按当前快照返回并携带 `stale`。
- **保存与提醒顺序**：保存事务提交 → 最终判定（快照）→ 提醒占位/投递；若进程在提交后、提醒前崩溃，则本请求不会留下提醒日志，属于“保存成功但未评估提醒”的极端窗口；为降低概率，判定放在同一请求紧邻提交之后。该窗口与 D1 的取舍一致，不追求跨崩溃精确一次提醒（PRD 允许失败只记录），但已占位的日志由启动补偿保证最多再试一次且不重复通知。
- **冲突差异计算**：`baseValues` 由客户端在打开对话框时从 `checkin-context` 的 `values` 原样带回；服务端仅用它对比最新值生成 `otherChangedKeys/overlapKeys` 供展示，任何写入值均以 `changes` 重新校验为准；客户端篡改 `baseValues` 只影响差异展示，不影响数据安全与正确性。若 `baseValues` 缺失按空处理，冲突面板仍返回最新记录与 `latestVersion`。
- **自定义指标单位锁**：值写入引用 `metric_id`，单位变更检查与值写入在同一 SQLite 写锁下串行；已存在值后修改单位必被拒绝；所有值删除（记录删除或字段 clear）后才解锁，解锁不需要清理其他状态。
- **日期与年龄一致性**：所有时间范围与“今天”由服务端按当前 `household_settings.timezone` 计算；时区修改后未来请求按新时区边界，历史 `record_date` 原值不迁移；年龄按每条记录日期计算，卡片当前年龄按今天计算。

### 7.3 降级与失败处理

| 场景 | 行为 |
|---|---|
| 判定预览失败/超时（建议前端超时 5s） | 字段提示“保存后显示判定”，不阻止保存；保存返回最终判定并展示；预览请求携带序号，晚到旧响应丢弃；`stale=true` 时刷新 meta 后重试一次 |
| 保存网络/服务端失败 | 表单保留输入不关闭，提示重试；同幂等键重试不重复创建；成功后刷新 overview/summary/records |
| 保存成功但 reminder 评估/投递失败 | 响应仍 200/201 返回记录与判定；日志记录 `health.reminder.failed` 与 `last_error`，状态 `pending/partial/failed`，启动补偿最多再试一次；不向操作者暴露内部错误或接收人信息 |
| 标准百分位表加载异常/运行时不可用（A1 防御） | 正常发布的三张表在启动时校验，缺失或非法直接启动失败，不允许带缺失表上线；仅运行时引用未加载表时返回 `unjudged(standard_unavailable)` 并记录一次 warn，不参与提醒 |
| 资料缺失（出生日期/性别/身高） | 服务端返回 `unjudged` 原因，卡片/详情不显示错误判定；按 PRD 通用顺序与成人通用提示降级；不阻塞保存与记录 |
| 成员被停用/记录被删除 | 卡片与详情请求返回 404 或回退；深链接目标成员停用提示“该成员已停用”回健康页；记录删除后打开通知提示“这条记录已经删掉了”并定位成员；保存时记录被删返回 `health.record_deleted`，可选择重新新建或放弃 |
| 汇总/记录接口失败 | 卡片区与详情区独立请求与错误重试；图表数据截断时 `truncated=true` 前端提示缩小范围；不把失败渲染为空状态 |
| 自定义指标停用/删除/列表未加载 | 停用项不进入 meta/打卡/图表/记录摘要；已有记录中隐藏值保留；删除仅无值允许；停用后无法通过表单新录入 |
| 图表 SVG 渲染异常 | 组件内 ErrorBoundary/父级捕获显示“图表暂时画不出来”和重试，不影响记录明细与卡片；数据点仍可在记录明细以文本读取 |
| SQLite busy | 使用现有 busy timeout，重试由 SQLite 驱动完成；写事务短小避免长时间持锁；超时返回 500 让前端重试 |

### 7.4 硬限制

- 自定义指标最多 20 个（含停用）；指标名 1–12 字符；单位 0–6 字符；补充句 ≤60 字符；小数位 0–2；数值合理范围按 PRD §7.1，自定义 0–1,000,000。
- 每成员每天最多一条记录、每记录最多启用指标数个值（内置 ≤6 + 自定义 ≤20）；请求 `changes` 最多 26 项（按配置校验即可）；记录列表 `limit` 1–50；汇总单指标最多 5000 点且全部 chart 合计最多 20000 点/2MB；启动补偿单次扫描最多 100 条提醒日志。
- 不提供附件/图片上传；无 CSV/导出；无长连接/SSE；无后台定时提醒。

## 8. 安全与权限

### 8.1 认证与 Token 边界

- `/api/v1/health/*` 全部走现有 Session Cookie 认证与 `requireAuth`；现有 `routes_` 注册不加入 `tokens.go` 的 `scopeCatalog`/`tokenAccessRule` 白名单，Bearer Token 因无匹配规则默认 `allowed=false`，返回 403 `permission.denied`；补集成测试：管理员 Token 亦不能访问健康读写与配置接口。
- 成员健康资料字段（`gender/birthDate`）仅 Session 可见：family 成员 DTO 在 `currentToken(r) != nil` 时省略这两个字段；family scope Token 仍可读成员基础信息，但不能读健康判定输入；补 Token/Session 对比测试，断言 Token 响应不含 `gender/birthDate`。
- 健康写接口沿用现有 CSRF/SameSite Cookie/请求体验证链；无新增文件上传与导出通道。
- 健康接口不进入全局搜索、时光轴、dashboard、API Token；通讯录联系人不参与任何健康读写（目标成员必须为 `users` 中 active 家庭成员）。

### 8.2 权限谓词

| 能力 | 判定函数 | 规则 |
|---|---|---|
| 查看健康页/成员详情/增加打卡对象 | `canViewHealth(actor, target)` | 登录会话为有效成员；`target` 存在且 active；普通成员不能读取停用成员数据（404）；生日/性别缺失不影响可读 |
| 为成员打卡（新建/预览/上下文） | `canCheckinForMember(actor, target)` | 任意有效成员可为任意有效成员打卡，包括为自己；`assess` 的 memberId 同样校验 active；目标停用 404 |
| 编辑/删除记录 | `canEditHealthRecord(actor, record)` / `canDeleteHealthRecord` | `actor.ID == record.MemberUserID \|\| actor.ID == record.CreatedBy \|\| actor.IsAdmin`；记录路径 `{id}` 必须等于 record.member_user_id；前端 `canEdit/canDelete` 仅展示，服务端重新判定 |
| 管理健康设置 | `canManageHealthConfig(actor)` | 仅 `actor.Role == 'admin'`；所有 `/health/config*` 在读/写前校验；非管理员 403 |
| 修改成员健康资料 | `canEditMemberProfile(actor, target)` | 本人可改自己的 `gender/birthDate`；管理员可改任意成员；普通成员改他人 403；创建成员仅管理员；校验值与日期合法 |
| 读取提醒目标 | `canResolveReminderTarget(actor)` | 任意有效成员；只返回成员 id/名/日期/active，不返回异常指标、接收人、配置 |

### 8.3 数据暴露与输入安全

- 所有 SQL 使用参数化查询；动态排序仅接受白名单枚举（规则/优先级/自定义排序字段）；日期与范围解析白名单；禁止拼接用户输入到 SQL/ORDER BY。
- 自定义指标名称、单位、补充句与提醒通知摘要作为纯文本渲染，Vue 模板自动转义，不使用 `v-html`；服务端不解析 HTML/Markdown；通知摘要长度截断（建议 ≤200 字符，异常项最多 3 项）。错误响应仅返回友好信息与字段错误，不返回 SQL/堆栈。
- 输入校验：服务端按指标配置校验十进制格式（不允许指数/NaN/Infinity/负号按规则）、小数位、合理范围、血压 `primary>secondary`、血糖 subtype 枚举、日期 date-only、`baseVersion` 非负；未知字段拒绝。前端校验仅体验，不替代服务端。
- 模板渲染：占位符替换使用固定白名单与纯字符串拼接，不执行表达式/脚本；模板源为只读配置，管理员没有在线编辑入口；自定义补充句不允许占位符注入（按纯文本追加并做长度限制）。
- 隐私边界：健康信息对全体有效成员可见；不提供成员级隐私开关；通知只发送给配置的家庭成员且排除操作者；结构化 `slog` 不记录原始健康数值（只记录指标键、等级、方向、结果与 id）；`health_reminder_logs.notification_summary` 为通知投递所需的摘要快照，按业务需要保存成员名与异常指标文案（≤200 字），不写入 `slog`、不额外保存数值明细；不记录密码/Token；配置文件与数据库不存放额外敏感凭证。
- 权限失败统一返回 403/404 不泄露资源存在性（普通成员访问配置返回 403；访问停用成员健康数据返回 404 与不存在相同）。

## 9. 性能与容量

- **数据规模**：单家庭使用场景，成员数典型 ≤10，每成员每年最多 365 条记录，每记录值最多 6 内置 + 20 自定义 = 26；极端 10 人 10 年约 3.6 万记录、93.6 万值，属于 SQLite 可轻松承载；实际家庭通常 < 5 千值。
- **索引与查询**：
  - 卡片 overview：按成员顺序遍历，每成员每条指标 `ORDER BY record_date DESC LIMIT 1` 使用 `health_records UNIQUE(member_user_id, record_date)` 反向索引 + `health_record_values UNIQUE(record_id, metric_id)`；也可用窗口函数单查询，成员数少时相关子查询可接受，避免 per-value N+1（最多成员×3 次）。
  - 详情 summary：`health_records WHERE member_user_id=? AND record_date BETWEEN ? AND ?` 走唯一索引范围，再 join 值表取启用指标；规则与只读标准表加载到内存结构，判定在内存逐点完成；一次查询取记录与值，不按点查询。
  - 记录列表：同一范围索引 + `record_date DESC, id DESC` 游标，`LIMIT limit+1` 判断下一页。
  - 历史趋势话术/判定：预览与保存加载指标历史时按 `health_record_values` 的 `INDEX(metric_id, record_id)` + 记录日期范围查询，仅取需要的前一条/最近身高，不拉全量历史。
  - 提醒启动补偿：`INDEX(status, updated_at)`，单次最多 100 条。
- **缓存**：`internal/health` 启动加载只读标准表与话术模板到不可变内存结构；DB 配置（指标/规则/优先级）按 `health_config_state.revision` 做进程内缓存（`sync.RWMutex`），配置写事务提交后直接失效/重建；预览接口高频只读不查全表配置。`meta` 响应可加 `Cache-Control: private, no-store` 或不加缓存，前端 Pinia 在会话内缓存，管理员配置保存后主动刷新。
- **响应体积**：summary 单指标上限 5000 点、全部 chart 合计上限 20000 点/2MB；每点约 100–200 字节；常规家庭范围 12m × 26 指标约几百至几千点，响应通常 < 1MB；任一上限命中时该 chart `truncated=true`（顶层 `truncated` 为 OR），避免超大响应；记录列表每页 20 条 × 指标摘要 ≤ 50KB。
- **前端性能**：自建 SVG 无图表库依赖，路由懒加载 `HealthView` 与设置面板；图表按点数量直接生成 SVG path，5000 点场景不触发虚拟化但避免每点独立 Vue 响应式对象（用 computed/normalized 数组渲染）；手机成员卡片条横向滚动不做 sticky 重排；`self/today` 首页只发一次轻量查询，不阻塞首页其他请求。
- **预览请求**：每次 300ms 防抖，输入停止才发；请求取消/序号丢弃；服务端单次预览仅做内存判定 + 少量点查，典型响应 <10ms（本地 SQLite）；不开启限流不影响家庭规模；如有异常高频输入前端仍按防抖节流。

## 10. 可观测性

- 使用现有 `log/slog` JSON 结构化日志与 5MB × 7 轮转；新增日志事件与字段（只记录标识、键、等级，不记录原始数值/健康敏感值）：

| 事件 | 级别 | 关键字段 | 用途 |
|---|---|---|---|
| `health.record.created` / `health.record.updated` / `health.record.deleted` | Info | `actor_id, member_id, record_id, record_date, version, changed_keys, duration_ms` | 审计降级后的操作留痕与排障 |
| `health.record.conflict` | Warn | `actor_id, member_id, record_id, record_date, base_version, latest_version, overlap_keys` | 并发冲突频率与问题定位 |
| `health.assess.done`（可选采样） / `health.assess.invalid` | Debug/Info | `member_id, metric_keys, error_count, config_version, duration_ms` | 预览性能与校验失败排查，不记值 |
| `health.reminder.evaluated` | Info | `member_id, record_date, record_id, operator_id, config_version, abnormal_count, skipped_reason, status` | 为什么触发/未触发提醒 |
| `health.reminder.claimed` / `health.reminder.skipped` | Info | `log_id, member_id, record_date, recipient_count, skip_reason` | 去重占位与跳过原因 |
| `health.reminder.delivered` / `partial` / `failed` | Info/Warn | `log_id, member_id, record_date, attempts, recipient_count, delivered_count, error` | 投递结果与失败原因；error 截断 |
| `health.reminder.reconcile` | Info/Warn | `scanned, delivered, failed, duration_ms` | 启动补偿结果 |
| `health.config.updated` | Info | `actor_id, scope, metric_key/rule_id/group_key/custom_metric_id, revision` | 配置变更留痕（无需记录完整前后值） |
| `health.metric.unit_locked_rejected` / `health.metric_delete_rejected` | Warn | `actor_id, metric_id, reason` | 校验拦截情况 |
| `health.standards.unavailable` | Warn（每表一次） | `table_key, version` | 只读标准表缺失/不可用提示（A1） |
| `health.reminder_recipient.cleanup_failed` | Warn | `user_id, error` | 停用清理失败可排查 |
| `health.member_profile.invalid` | Warn | `actor_id, target_id, field` | 性别/出生日期非法提交 |

- 不记录完整健康数值、通知正文中的具体指标值、Cookie/密码；`error` 只记录错误类型与简短消息，避免把表单内容写日志。
- 前端错误只在控制台输出开发期日志；不做埋点/上报。用户可见错误使用内联告警与 `AppToasts`，映射见各接口错误码。
- 验收时结合日志验证：提醒触发/跳过/投递失败路径、启动补偿一次、预览 stale、冲突差异。

## 11. 实施拆分

### 11.1 阶段拆分与 Go/前端测试

> 开工前置条件（G1 B-1，已关闭）：`internal/health/standards/` 已交付 `height_for_age.json`、`bmi_for_age.json`、`bp_age_height.json`（均 v1.0.0）与 `manifest.json`，并通过结构、覆盖、阈值顺序与 SHA-256 校验（见 §4.4、§14.6）。满足 S0 开工条件。

| 阶段 | 内容 | 主要文件 | 验证 |
|---|---|---|---|
| S0 数据与基础 | 迁移 `0006_health_info.sql`（含 §4.2.1 的 18 行规则种子）、`users` 新字段与回填、成员创建/修改 API 与 `FamilyView` 表单；`internal/health` 的 decimal/age/standards loader/prompts 骨架与单测；`respond.go` 增加 `details`；抽取 `idempotency.go` 且财务行为不变；OpenAPI 骨架 | `migrations/0006_health_info.sql`、`model.go`、`store/users.go`、`httpapi/handlers_family.go`、`respond.go`、`idempotency.go`、`internal/health/*`、`FamilyView.vue` | `go test ./...`（含旧财务测试）；迁移回填测试：唯一公历已知回填、多条候选不回填、农历/年份未知不回填、非法日期跳过；标准表加载测试：身高 1–2 位小数（含 `113.51`）、BMI 1 位、血压整数、7–18 岁身高 `null` 字段；规则种子矩阵加载与 age 切换点校验（height 18/19、weight 17/18、BP 17/18）；小数/年龄边界单测 |
| S1 配置与判定 | 指标/规则/优先级 store 与种子；分型评价器与只读表加载；`GET /health/meta`（含 `today`）、`/health/config`、`POST /health/assess`；`configVersion` 缓存与 stale | `internal/health/evaluator.go`、`store/health_config.go`、`handlers_health_read.go`、`handlers_health_write.go`（assess）、`standards/*.json` | 评价器单测覆盖 PRD §7.1 各指标全部阈值边界、种子矩阵逐条可加载、血压复合、BMI 派生与身高日期（非法草稿身高回退）、血糖条件、身高 7 岁 P3→-2SD 衔接与 18→19 岁退出、BMI 全年龄分组边界（0/1月、6岁9月→7岁0月、17岁11月→18岁0月、half-up 舍入）、儿童血压 3/17/18 岁边界与身高区间首尾行、资料缺失 `unjudged`、话术 first/consecutive/improved/child diff；配置参数校验单测 |
| S2 记录读写与权限 | `overview`、`self/today`、`summary`、`records`、`checkin-context`（含 `canEdit`）；记录 create/patch/delete、冲突差异、幂等；权限谓词；Token 拒绝与 Token 响应字段过滤 | `store/health_records.go`、`handlers_health_read.go`、`handlers_health_write.go`、`health_permissions.go`、`store/health_reminders.go` 目标解析只读部分 | HTTP 集成测试：权限矩阵、Bearer Token 403、family Token 响应不含 `gender/birthDate`、带出 existing/previous/none、`canEdit` 场景（非本人/非创建者/非管理员只读）、字段级 patch/停用值保留、CAS 冲突 details、清空走 DELETE、`record_deleted`、幂等重放/冲突、未来日期/早于出生日期、停用成员 404 |
| S3 健康页与图表 | 前端 API/store、路由 `/health`；`HealthView` 卡片/详情/记录明细/空态；`HealthRangePicker`；`HealthTrendChart` 自建 SVG（多系列、带条件、参考带、键盘/aria/tooltip） | `web/src/api/health.ts`、`stores/health.ts`、`views/HealthView.vue`、`components/health/*`、`router/index.ts` | 组件构建通过；手工/浏览器验收卡片值、范围切换、隐藏无数据图、参考带规则、记录分页、暗色与响应式；图表键盘聚焦与 aria 读数 |
| S4 打卡与导航 | `HealthCheckinDialog`（带出、单位/视力换算、防抖预览、保存/冲突/删除）、全局 Store 与 `AppShell` 挂载；首页按钮与 `self/today`；侧边栏分组与手机抽屉；FAB 弹窗动作；成员资料补全弹窗 | `components/health/HealthCheckinDialog.vue`、`MetricField.vue`、`HealthConflictDialog.vue`、`AppShell.vue`、`HomeView.vue`、`FamilyView.vue`、`utils/health.ts` | 交互验收：既有/上次带出、跨日期切换确认、斤与视力换算、预览失败降级、保存冲突合并、清空删除、首页/FAB 本人模式、手机抽屉导航；前端工具单测 |
| S5 自定义指标与设置面板 | 自定义指标 CRUD/排序/单位锁定/删除保护套件；规则覆盖与恢复默认；优先级配置；`HealthSettingsPanel` 四区（含只读话术/标准表来源展示）；`SettingsView` 家庭设置挂载 | `handlers_health_config.go`、`store/health_config.go`、`HealthSettingsPanel.vue` 及子区组件、`SettingsView.vue` | API 测试：上限/重名/保留名 BMI/单位锁定/有值删除 409/排序校验/规则只读 422/恢复默认不伤自定义指标；非管理员 403；设置页保存后 meta 刷新 |
| S6 提醒、通知与收尾 | 提醒配置 API + UI 子区；提醒评估/占位/投递/状态；`cmd/server/main.go` 启动补偿（跳过停用接收人）；`NotificationPanel` 路由与目标解析；结构化日志埋点；OpenAPI 完整、主 PRD 与 README 同步、可访问性/文案/暗色回归 | `store/health_reminders.go`、`internal/health/reminder.go`、`cmd/server/main.go`、`NotificationPanel.vue`、`openapi.yaml`、文档 | 集成测试：触发合并、排除操作者、去重同日修改不重发、无接收人 skipped、补偿跳过停用接收人、失败重试幂等与 attempts 限制、启动补偿、通知深链、停用清理接收人、日志字段；全量 `go test ./...` + Web 构建 + UI 验收（含 `impeccable` 检查） |

- 每个阶段结束运行对应 Go 单测/集成测试与前端构建；Web UI 修改在交付前经 `impeccable` skill 检查并通过，避免无障碍/视觉问题；不跳过阶段门。
- 所有实现遵循 `docs/CodingStandards.md`：不写无意义注释、关键路径记录调试/结构化日志、组件拆分为通用业务组件、财务既有逻辑不回归。

### 11.2 设计条目（DS）索引

| 编号 | 设计要点 | 落点章节 |
|---|---|---|
| DS-1 | 成员健康资料字段、权限与旧生日档案唯一回填 | §3.6、§4.2、§4.3、§5、§6.1 |
| DS-2 | SQLite 表结构与 1e6 定点存储、唯一约束与索引 | §4.1–4.2 |
| DS-3 | 五类评价器、规则匹配、年龄与只读标准表/话术 | §2.4、§4.4 |
| DS-4 | 内置指标启停边界、自定义指标生命周期、单位锁定 | §3.5、§4.3、§5 |
| DS-5 | 配置覆盖、恢复默认、revision 与 configVersion 缓存 | §2.4、§3.5、§6.4 |
| DS-6 | 服务端判定预览协议与前端防抖/stale/失败降级 | §2.3、§3.4、§7.3 |
| DS-7 | 打卡上下文带出、字段级 patch、CAS 冲突差异、删除与幂等 | §3.3–3.4、§4.3、§7.1–7.2 |
| DS-8 | 统一时间范围、summary 参考带按类型输出、记录分页 | §3.3、§4.4 |
| DS-9 | 自建 SVG 趋势图与健康页组件/状态划分 | §2.5、§3.3、§11 |
| DS-10 | 侧边栏分组/手机抽屉、首页按钮/FAB 全局打卡对话框、设置入口 | §2.2、§6.2 |
| DS-11 | 超范围提醒配置、原子占位、幂等投递、状态与启动补偿 | §3.5、§4.3、§7.1、§8 |
| DS-12 | `health_reminder` 通知写入、目标解析接口与通知面板跳转 | §3.3、§6.3 |
| DS-13 | Session/Token 拒绝、权限谓词、输入与隐私安全 | §8 |
| DS-14 | 结构化日志、OpenAPI/主 PRD/README 同步、测试与回归 | §10、§11、§12 |

## 12. 需求映射

| PRD 章节 | 对应 DS | 验证方式 |
|---|---|---|
| §1.2 范围边界、§1.3 用语 | DS-3、DS-7、DS-9、DS-10、DS-13 | S1/S2/S4 单测与验收 |
| §2.2 设计原则、§2.3 中国家庭习惯与行业参照 | DS-6、DS-7、DS-8、DS-9、DS-10 | 交互验收：单位换算、带出、年龄段顺序、参考带与自建图表 |
| §2.4 模块关系、§2.5 非目标 | DS-10、DS-12、DS-13 | 确认不新增首页卡片/搜索/Token/时光轴；通知列表沿用扁平 |
| §3.1 权限矩阵、§3.2 隐私 | DS-13、DS-12 | HTTP 权限测试与 Token 403 测试；非管理员配置 403；停用成员 404 |
| §3.3 年龄性别与资料完善、§3.4 服务端判定与预览协议 | DS-1、DS-3、DS-6 | 迁移回填测试；年龄/月龄边界单测；预览接口 stale/失败降级验收 |
| §4.1 侧边栏调整、§4.2 页面清单、§4.3 深链接 | DS-10、DS-12 | 桌面侧边栏分组、手机抽屉、`/family` 原页签、`/health` 深链定位、FAB 弹窗 |
| §5.1 页面结构、§5.2 成员卡片 | DS-8、DS-9、DS-10 | 卡片字段/当前值/`--`/选中态/打卡入口验收；手机横向滑动 |
| §5.3 成员详情与图表、§5.4 时间范围、§5.5 记录明细、§5.6 空状态 | DS-3、DS-7、DS-8、DS-9 | summary 与记录 API 测试；无数据指标不渲染；范围切换同步；参考带按类型；错误态不冒充空态 |
| §6.1 入口、§6.2 对话框结构、§6.3 日期与数据带出 | DS-6、DS-7、DS-9、DS-10 | checkin-context 集成测试；前端带出交互验收；首页/FAB 本人模式；单位与视力换算 |
| §6.4 年龄段排序、§6.5 简化输入、§6.6 保存/编辑/删除、§6.7 校验异常 | DS-3、DS-4、DS-6、DS-7 | 顺序单测与验收；CAS/幂等/冲突合并/清空删除/预览降级 API 测试；日期与输入边界 |
| §7.1 内置指标与默认范围、§7.2 判定分级与命中、§7.3 年龄分组优先、§7.4 提示话术 | DS-3、DS-4、DS-5 | 评价器全阈值边界单测；话术组合矩阵测试；只读预览展示验收 |
| §7.5 自定义指标、§7.6 可配置化与组件化 | DS-4、DS-5、DS-9、DS-10 | 自定义指标 API 全边界测试；设置面板四区；恢复默认；组件复用检查；自建 SVG |
| §8.1 配置项、§8.2 触发合并与投递、§8.3 通知内容与跳转、§8.4 权限边界 | DS-11、DS-12、DS-13 | 提醒集成测试覆盖合并、排除操作者、去重、skipped、失败重试、启动补偿、通知深链与停用清理 |
| §9.1 产品实体、§9.2 时间数值并发、§9.3 留痕与保留 | DS-1、DS-2、DS-7、DS-11、DS-14 | 迁移/约束/事务测试；时区与边界日期单测；日志字段与 updated_by 验收 |
| §10 视觉与交互规范 | DS-9、DS-10 | 响应式/暗色/对比度/键盘与 aria/自定义组件检查，`impeccable` 验收 |
| §11.1–11.8 验收标准 | 全部 DS | 按 §11.1 各阶段测试 + 全量回归逐项勾选 |
| §12.1 交付顺序、§12.2 已确认决策与待确认 | §11、§14 | 阶段门与 G1 确认；A1–A8 产品前提确认 |

## 13. 风险与未决问题

| 编号 | 风险/问题 | 影响 | 应对 |
|---|---|---|---|
| RK-1 | 儿童青少年身高、血压标准表曾因数据源与版本未确认而阻塞（G1 B-1）；现三张表均已交付并按原文转录 | 已关闭；后续风险转为转录错误或标准版本更新 | 已用官方 PDF 转录、结构/覆盖/阈值顺序校验、关键行人工比对与 SHA-256 固化；标准更新时提升表版本并重跑 fixture |
| RK-2 | 医学参考阈值解释与边界可能与标准原文有偏差（如血压、血糖、视力、儿童体脂） | 分级错误或误导 | 阈值集中只读配置 + 种子单元测试覆盖边界；由领域专家复核 §7.1 表格与标准表版本；话术统一“参考不诊断” |
| RK-3 | 冲突差异依赖客户端 `baseValues`，被篡改时只影响差异展示 | 无数据安全风险，但冲突提示可能不准 | 文档与实现明确只用 `baseValues` 渲染；写入仍以 `changes` + CAS 为准；测试覆盖空 `baseValues` |
| RK-4 | 预览接口延迟或网络异常影响即时提示 | UI 提示不及时或缺失 | 300ms 防抖 + 取消旧请求 + 5s 超时降级“保存后显示判定”；保存路径永远可行，不依赖预览 |
| RK-5 | 自建 SVG 图表工作量大、可访问性与多系列边界复杂 | 开发超期或图表体验差 | 范围锁定 PRD 所需系列与交互；先实现基础折线/参考带/点击/键盘，记录明细作为文本等价回退；组件单测或手工验收清单；必要时提出轻量库替代需重新评审（当前决策 D5） |
| RK-6 | 旧生日档案多条候选或农历导致无法自动回填 | 部分成员初试年龄空、儿童标准不判定 | 迁移只唯一公历已知回填；UI 对未填成员提示补全资料；管理员可批量/逐个补全；提供迁移后统计日志（成功/跳过数量） |
| RK-7 | `idempotency.go` 抽取可能影响财务既有幂等行为 | 财务回归风险 | 保留 `writeIdempotentWithErrorCode` 包装与 `finance_idempotency_conflict` 行为；运行既有财务测试；代码评审重点检查 |
| RK-8 | 通知点击依赖新增目标解析接口 A4 | 若 G1 否决需增加通知 metadata 列与迁移 | 尽早确认；接口小且只读，不暴露敏感数据；若不接受可按变更 §1.3 调整 |
| RK-9 | 提醒只留日志、无独立排障页；失败仅靠日志与库表状态 | 运营/用户支持排障成本高 | 结构化日志字段齐全 + 管理员配置页显示最后修改人与时间；启动补偿日志；单家庭低频可接受 |
| RK-10 | 自定义指标小数位可改但历史只按 1e6 存储、展示按新小数位四舍五入 | 展示精度变化可能引起疑问 | 存储不丢精度；更改小数位时在自定义指标编辑弹窗提示“历史值显示按新小数位”；单位锁定单独处理避免单位误读 |
| RK-11 | SQLite 单写者在高并发打卡/配置保存时可能出现 busy | 请求失败或延迟 | 写事务极短、提示词与标准表内存判定不占锁；沿用 busy timeout；前端保存重试；单家庭场景并发极低 |
| RK-12 | 家庭成员隐私预期与产品已确认“全员可见”不一致 | 用户期望偏差 | 按 PRD v0.5 已确认决策执行；不在本模块新增隐私开关；若后续提出需独立设计卡片/曲线/通知/管理员范围 |

## 14. 领域专家确认（G1）

- 确认人：领域专家（当前会话）
- 确认日期：2026-12-18
- 输入：`docs/prd/PRD-健康信息.md` v0.5、`docs/design/11-health-info.md` v1.1（含 §1.3 产品前提、§11 实施拆分、§12 需求映射）
- 轮次：第 1 轮；补充确认：第 2 次（2026-12-18，BMI 表交付）、第 3 次（2026-12-18，身高/血压表交付）
- 结论：**通过（B-1 关闭，可按 §11.1 进入 S0）**

### 14.1 阻塞项

| 编号 | 严重度 | 问题 | 依据 | 关闭条件 |
|---|---|---|---|---|
| B-1 | 已关闭 | 儿童青少年身高、BMI、血压标准表的数据来源、版本与完整数据文件未提供 | PRD §12.2 #1、DS-3、§1.3 A1、§4.4、§11.1 | 三张表已于 2026-12-18 全部交付至 `internal/health/standards/`，通过结构、年龄覆盖、阈值顺序与 SHA-256 校验，`manifest.json` 固化版本与来源（见 §14.5、§14.6）；G1 复核通过，阻塞关闭 |

### 14.2 A1–A8 确认结果

| 编号 | 确认结果 | 回写位置 |
|---|---|---|
| A1 | 采用“**先提供标准表再开工**”：三张儿童标准表作为开工前置，在 S0 前提供并确认；`manifest.json` 必须声明并加载全部表，缺失/非法启动失败。**三张表均已交付**：`height_for_age.json`（WS/T 423—2022 + WS/T 612—2018，112 行，SHA-256 `71316b6e...`）、`bmi_for_age.json`（WS/T 423/456/586/428，132 行，SHA-256 `bf265e37...`）、`bp_age_height.json`（中国 3～17 岁血压参照标准 2017，210 行，SHA-256 `abe6c51b...`）；B-1 关闭 | §1.3 A1、§4.4、§14.5、§14.6、§11.1、§13 RK-1；PRD §7.1/§12.2 #1 |
| A2 | 接受默认：自定义指标有正常范围时，偏低/偏高统一判「需关注」，无「建议复查」分级，两端包含，超出参与超范围提醒 | §1.3 A2、§3.5、§7.2 |
| A3 | 接受并调整默认口径：周岁按公历出生日期与家庭时区计算；**2 月 29 日出生者在非闰年按 2 月 28 日满周岁**（原方案 3 月 1 日已改）；儿童按完成月龄查表 | §1.3 A3、§2.4；同步 PRD §3.3；S0/S1 年龄边界测试按 2 月 28 日 |
| A4 | 接受默认：新增只读 `GET /health/reminder-logs/{id}/target` 供通知点击解析成员与日期，不改通知表结构、不新增通知分组 | §1.3 A4、§3.3、§6.3、§8.2 |
| A5 | 接受默认：旧生日档案仅在唯一一条“公历 + 年份已知”日期时回填 `users.birth_date`；多条候选/农历/年份未知留空并提示补全 | §1.3 A5、§3.6、§4.3、§13 RK-6 |
| A6 | 接受默认：健康模块不写 `audit_logs`、不提供审计查看页，仅 `updated_by/updated_at` + 结构化日志留痕；`health_reminder_logs` 永久保留用于去重与排障 | §1.3 A6、§3.2、§6.5、§9.3、§10 |
| A7 | 身高界值按各标准原文：0–<7 岁 P3/P97，7–18 岁 -2SD/+2SD；18 岁行覆盖到满 19 周岁，≥19 岁不判定；两段在 7 岁衔接 | §1.3 A7、§2.4、§4.4、§14.6；PRD §7.1 身高行 |
| A8 | 儿童血压 3–<18 岁查表、≥18 岁转成人、<3 岁不判定；低血压用绝对 <90/60（标准无 P5）；按性别+周岁+取整身高直接定位区间行 | §1.3 A8、§2.4、§4.4、§14.6；PRD §7.1 血压行 |

### 14.3 G1 逐项检查结论

| 检查维度 | 结论 | 依据说明 |
|---|---|---|
| 需求覆盖 | 通过 | PRD §1.2–§12 全部映射至 DS-1–DS-14（§12），无悬空需求；PRD 已确认 4 项默认作为设计输入 |
| 验收可验证 | 通过 | PRD §11.1–§11.8 对应 §11.1 S0–S6 测试与验收；权限、迁移回填、带出、CAS 冲突、幂等、提醒投递/补偿、图表参考带均有具体验证方式；身高/BMI/儿童血压均可按已交付真实表验收 |
| 业务语义与范围 | 通过 | 未改变已确认的全员可见、任意成员代打卡、血糖每日一条、提醒排除操作者等业务口径；未新增审计页/队列/图表库/Token/搜索/导出等超范围内容；A3 年龄口径已按确认调整并同步 PRD |
| 完整性与异常分支 | 通过 | §7.3 覆盖预览失败、通知失败补偿、记录删除/成员停用、标准表异常、SVG 渲染异常、SQLite busy；§7.4 给出数量与请求上限 |
| 对象生命周期 | 通过 | §5 覆盖成员健康资料、健康记录与值、内置指标规则覆盖、自定义指标、优先级、提醒配置与接收人、提醒日志、站内通知的创建/编辑/删除/状态流转/关联约束；核心指标固定启用、自定义指标单位锁定与有值禁删、日志保留均明确 |
| 名词术语 | 通过 | 沿用 PRD 的“健康信息 / 打卡 / 指标 / 标准范围 / 需关注 / 建议复查 / 超范围提醒 / 成员 / 生日页签”等通行叫法；未生造词，不与现有页面术语冲突 |
| UI 交互逻辑 | 通过 | 导航分组与手机抽屉、首页与全站悬浮入口、带出与日期切换确认、清空全部走删除确认、冲突面板、空态/错误态、只读话术与标准表来源展示均符合 PRD 与 §2.3 行业参照（Apple 健康 / 亲宝宝类成长记录 / 华为运动健康） |
| 架构合理性 | 通过 | 单进程 SQLite 下无队列/无图表库/只读数据内嵌避免过度设计；服务端单一判定源与预览协议避免双端规则漂移；配置版本缓存与并发边界清晰 |
| 开放问题 | 已闭环 | PRD 4 项默认已确认；A1–A8 已确认；三张儿童标准表已交付并关闭 B-1；PRD §12.2 其余待确认项均为首期明确不做或保持只读（二次说明、备注、任意日期、提醒分档、按成员自定义范围、模板在线编辑），不阻塞方案实现 |

### 14.4 下一步

1. B-1 已关闭，三张标准表与 `manifest.json` 已就位，可按 §11.1 从 S0 开始实施。
2. S0 先落地迁移、成员性别/出生日期与回填、`internal/health` 骨架与标准表加载器，并补标准表 fixture 测试（含身高 7 岁衔接、BMI 18 岁切换、血压 3/17/18 岁边界）。
3. A2–A8 已定稿，开发按当前技术方案与 PRD v0.5 执行；后续标准版本更新或口径变更走方案修订与 G1 复核。

### 14.5 补充确认：儿童 BMI 源标准与数据表（2026-12-18，第 2 次）

| 项目 | 确认结果 |
|---|---|
| 源标准 | 0 ≤ 年龄 < 7 岁：WS/T 423—2022《7岁以下儿童生长标准》表 3、表 B.9（男）/B.10（女），采用年龄别 BMI 标准差界值；7 ≤ 年龄 < 18 岁：WS/T 456—2014《学龄儿童青少年营养不良筛查》表 B.1（消瘦）+ WS/T 586—2018《学龄儿童青少年超重与肥胖筛查》表 1（超重/肥胖）；≥18 周岁起：WS/T 428—2013《成人体重判定》成人固定阈值，不再查儿童表 |
| 年龄切换与查找 | 0–<7 岁按完成月龄取不大于当前月龄的最近行（0–23 月逐月，24–<84 月每 3 月一行，81 月行覆盖 81–<84 月）；7–<18 岁按半岁向下取组 `floor(完成月龄/6)*6`；满 18 周岁生日当天（月龄 ≥216）切到成人阈值。PRD“儿童青少年（18 岁及以内）”仅用于打卡排序，不改变 BMI 判定年龄切换点 |
| 分级映射与舍入 | BMI 由精确值 half-up 四舍五入保留 1 位小数后比较。0–<7 岁：`< -2SD` 偏瘦·需关注（合并消瘦与重度消瘦）；`-2SD ≤ BMI < +1SD` 正常；`+1SD ≤ BMI < +2SD` 超重·需关注；`≥ +2SD` 肥胖·建议复查（合并肥胖与重度肥胖）。7–<18 岁：`≤ 轻度消瘦上限`（等价于 `< 轻度消瘦上限 + 0.1`）偏瘦·需关注（合并轻度与中重度消瘦）；其后至超重界值正常；`超重界值 ≤ BMI < 肥胖界值` 超重·需关注；`≥ 肥胖界值` 肥胖·建议复查 |
| 交付物 | `internal/health/standards/bmi_for_age.json` v1.0.0；132 行（男/女各 66 行 = WS/T 423 44 行 + WS/T 456/586 22 行）；连续覆盖 `[0,216)` 月；SHA-256 `bf265e37a4c0e5f2a464a645a644be79ccdee999fbd4b5ed43cf52dad729349a`；PRD 同步至 v0.4（v0.5 已补齐身高/血压口径） |
| 校验记录 | 已核验行内阈值顺序 `underweightBelow ≤ overweightMin < obesityMin`、男女年龄区间无缺口/重叠均覆盖到 216 月；关键切换点（0 月、6岁9月→7岁0月、17岁11月→18岁0月）与 half-up 边界已列入 §11.1 S1 测试 |
| 不采用的来源 | 百度健康页面（AI 生成经专家审阅科普稿）仅作通俗说明参考，不作为标准表数据来源；儿童 BMI 不再使用与原标准不符的 P5/P85/P95 近似百分位口径 |
| 遗留阻塞 | 无；B-1 已关闭；儿童体脂按 PRD 宽松参考区间，不纳入三张表阻塞 |

### 14.6 补充确认：儿童身高与血压源标准及数据表（2026-12-18，第 3 次，B-1 关闭）

| 项目 | 确认结果 |
|---|---|
| 身高源标准 | 0 ≤ 年龄 < 7 岁：WS/T 423—2022《7岁以下儿童生长标准》表 A.3（男）/A.4（女）年龄别身长/身高百分位，表 B.3/B.4 标准差；7 ≤ 年龄 < 19 岁：WS/T 612—2018《7岁～18岁儿童青少年身高发育等级评价》表 A.1（男）/A.2（女）；≥19 周岁不做身高标准判定 |
| 身高界值与分级 | 0–<7 岁用 P3/P97：`<P3` 偏低·需关注，`P3–P97` 正常，`>P97` 偏高（上等）仅记录不提示；7–18 岁用 -2SD/+2SD（该标准下等/上等界值）：`<-2SD` 偏低·需关注，`[-2SD,+2SD]` 正常，`>+2SD` 偏高仅记录；18 岁行覆盖 `[216,228)` 月。两段在 7 岁衔接（6岁9月 P3 与 7岁 -2SD 相差约 1 cm） |
| 血压源标准 | 《中国 3～17 岁儿童性别、年龄别和身高别血压参照标准》（范晖、闫银坤、米杰等，中华高血压杂志 2017;25(5):428-435），基于 2010 年参照人群（n=106123）用 GAMLSS 更新，表 3（男）/表 4（女）给出 7 个身高区间的 P50/P90/P95/P99 |
| 血压年龄与查表 | 3 ≤ 年龄 < 18 岁：按性别 + 完成周岁 + 取整身高直接定位身高区间行（首行 `<x`、末行 `≥y`、中间连续）；<3 岁不判定；满 18 周岁起转 PRD 成人固定阈值；身高缺失时仅保留绝对极端值（SBP≥140 或 DBP≥90）复查提示，其余 `unjudged(missing_height)` |
| 血压分级 | 任一项 ≥P99 或 SBP≥140 或 DBP≥90 → 建议复查；`P95 ≤ 值 < P99` → 偏高·需关注；`P90 ≤ 值 < P95` → 正常高值·需关注；SBP<90 或 DBP<60 → 偏低·需关注；其余正常。收缩压与舒张压分别判定后取最严重等级。该标准不含 P5，故删除原“低于同龄 P5”表述 |
| 交付物 | `height_for_age.json` v1.0.0：男女各 56 行共 112 行，覆盖 `[0,228)` 月，SHA-256 `71316b6efbe4b9aea32bdfb422cfe5fea387194279d82fd1e1cd53a94b0541b7`；`bp_age_height.json` v1.0.0：男女各 105 行共 210 行（15 个年龄 × 7 个身高区间），SHA-256 `abe6c51b4cfb5b7f01bf083ee4d2a49e4a5a70031361c1991b735ee5dd7044c7`；`manifest.json` 登记三表版本、来源与校验和 |
| 校验记录 | 身高：行内中位数/阈值顺序合法、男女年龄区间连续覆盖到 228 月、0/81/84/216 月关键行与原文逐值比对；血压：每年龄 7 行、身高区间首尾开放且相邻连续、P50≤P90≤P95≤P99、SBP/DBP 随身高不下降；抽取男 3–6 岁与女 3–6、17 岁区间人工比对 PDF 页面；BMI 表校验见 §14.5 |
| 转录方式 | 官方 PDF 转文本后脚本解析，关键行渲染页面人工复核；不使用科普页面或二手表格；标准更新时提升版本并重跑 fixture |
| 关闭结论 | 三张表均已交付并通过校验，B-1 关闭，G1 通过，可按 §11.1 从 S0 开始开发 |
