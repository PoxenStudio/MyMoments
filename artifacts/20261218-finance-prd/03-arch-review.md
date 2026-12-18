# 评审记录：架构师 PRD 预评审（技术方案前置）

- task-id：20261218-finance-prd
- 评审角色：架构师
- 被审产物：`docs/prd/PRD-家庭记账.md`（v0.14）
- 日期：2026-12-18
- 轮次：第 1 轮 / 最多 3 轮
- 模型说明：技能建议架构师使用 DeepSeek V4 PRO，按用户确认以当前模型 DeepSeek V4.1 Flash 完成评审

## 审查范围与现状核验

本次只读 PRD 与仓库现状，不依赖前面对话结论。核验到以下与 PRD 前提相关的事实：

- 后端为单进程 Go + SQLite，迁移只有 `0001_init.sql`、`0002_photo_album.sql`、`0003_birthday_dates.sql`；进程只启动 HTTP Server，没有后台调度器、worker、队列或 outbox；提醒只有查询与状态更新接口，通知是 `inbox_notifications` 落表后由前端拉取，没有按用户偏好过滤的投递层（`cmd/server/main.go:41-99`、`internal/httpapi/handlers_reminders.go:10-50`、`internal/store/notifications.go:42-61`、`migrations/0001_init.sql:333-346`）。
- 媒体只服务待办：`task_media` 以 `task_id NOT NULL REFERENCES tasks(id) ON DELETE CASCADE` 绑定待办，上传/读取接口均按待办权限校验；MIME 白名单不含 HEIC；图片上限配置为 20 MiB；家庭容量只统计 `task_media`（`migrations/0001_init.sql:137-149`、`internal/httpapi/handlers_media.go:23-40,48-65,173-192`、`internal/store/media.go:96-105`、`internal/config/config.go:52-55`）。前端依赖没有图表库（`web/package.json:14-19`），PRD 已明确用轻量 SVG，不阻塞。
- 联系人是家庭通讯录实体，支持 `owner_scope='private'`；现有 `canReadContact` 对私密联系人只允许创建者读取，删除联系人会把联系人行物理删除（`internal/model/model.go:207-230`、`internal/httpapi/permissions.go:68-78`、`internal/httpapi/handlers_contacts.go:198-219`、`internal/store/contacts.go:309-346`、`migrations/0001_init.sql:213-233`）。成员资料没有独立路由，家庭页仅「成员」「生日」两个页签，成员编辑用弹窗；联系人详情页是纵向区块，没有页签（`web/src/views/FamilyView.vue:36-40,271-289`、`web/src/views/ContactDetailView.vue:94-118`）。
- 导航为扁平 `navItems` + 桌面侧边栏/移动抽屉，没有移动端底部导航与「更多」配置入口；全站 FAB 只在设置页隐藏；首页卡片前后端注册表都没有 `finance`，前端路由也没有 `/finance`（`web/src/components/AppShell.vue:25-34,66,77-82,261-274,384-391`、`web/src/router/index.ts:16-25`、`web/src/cards/registry.ts:27-40`、`internal/httpapi/handlers_dashboard.go:26-39`）。
- 设置页没有「通知」分区；`notification_prefs` 只是用户级 JSON，通知面板 `sourceType` 路由与类型定义是硬编码的有限集合；通知创建处没有读取用户偏好（`web/src/views/SettingsView.vue:224-274`、`web/src/components/NotificationPanel.vue:25-41`、`web/src/types.ts:328,352`、`migrations/0001_init.sql:36-48`、`internal/store/notifications.go:42-61`、`internal/store/mentions.go:35-43`）。
- 没有通用审计表与服务，现有审计只有 `api_token_audit`；用户只有 `admin/member` 角色，没有权限位字段；API Token scope 目录没有 `finance`（`migrations/0001_init.sql:21-34,361-368`、`internal/httpapi/handlers_tokens.go:14-26`、`internal/httpapi/server.go:104-110`）。
- 主 PRD 仍把记账/预算列为非目标，并规定管理员不因管理员身份越权查看仅自己可见内容、联系人数据可设为个人；与家庭记账 PRD 的新规则存在直接冲突，PRD 自身也要求在交付中同步主 PRD（`docs/spec/PRD-MyMoments.md:53,89,351`、`docs/prd/PRD-家庭记账.md:20,1073`）。

## 结论

需修改

## 阻塞项

| 编号 | 严重度 | 问题 | 依据（编号/文件:行） | 修改要求 |
| --- | --- | --- | --- | --- |
| R-1 | P1 | 【完整性缺失 / 集成前提不成立】PRD 同时要求周期收支"到期日首次有请求或后台检查任务运行时生成"、"期末判定不依赖用户打开页面"、以及定时预算/存钱/周期通知；但仓库没有调度器、worker、队列或 outbox，所有状态都在 HTTP 请求内计算，通知无后台投递与偏好过滤。按现架构无法兑现"不依赖打开页面"的时间型规则，也没有定义停机期间补生成、逾期判定、重试与幂等边界。 | `docs/prd/PRD-家庭记账.md:593,624,626,753-754,812,814,1371-1373`；`cmd/server/main.go:41-99`；`internal/httpapi/handlers_reminders.go:10-50`；`internal/store/notifications.go:42-61`；`migrations/0001_init.sql:333-346` | 在 PRD 与技术方案前明确一种执行模型：A）进程内调度器/worker（单实例 SQLite 前提、启动时补扫、周期任务扫描间隔、漏期补生成上限、与请求并发的唯一约束、失败重试与结构化日志）；或 B）改为懒计算，并删改"不依赖用户打开页面"、后台自动入账等承诺，只保留打开时补齐。无论哪种方案，都要定义预算阈值/节日提醒/周期与存钱通知的确定性 `idempotency_key`（例如 `finance:budget:{householdId}:{month}:{threshold}`）和通知记录状态，避免重复或漏发。 |
| R-2 | P1 | 【前提不成立 / 数据模型与接口缺失】PRD 称账目附件"复用任务媒体的存储目录与家庭总容量上限"、"不新建第二套文件服务"、"HEIC 与待办同时支持"、"单张 10 MiB"；现状是 `task_media` 强绑定 `task_id` 并可级联删除、上传读取接口全按待办鉴权、MIME 不支持 HEIC、图片上限 20 MiB、容量只统计 `task_media`。账务档案附件（最多 3 张）也未在 §17 给出独立实体和鉴权定义。 | `docs/prd/PRD-家庭记账.md:292,352-354,369,378,1433,1460,1532-1535,1548,1710`；`migrations/0001_init.sql:137-149`；`internal/httpapi/handlers_media.go:23-40,48-65,173-192`；`internal/store/media.go:96-105`；`internal/config/config.go:52-55` | 先定媒体架构再写技术方案：若保持"一套存储"则新增通用的媒体归属抽象或 `finance_entry_attachments` / `finance_record_attachments` 两张子表，分别提供按账目/按档案的受控读取与缩略图路由，禁止复用待办接口的权限校验；家庭容量查询需要并集统计 `task_media` 与财务附件；明确 HEIC 解码转码实现与镜像依赖、是否同时升级待办上传；为财务附件设定 10 MiB 上限并说明与全局 20 MiB 配置的关系；档案附件按档案可见范围鉴权；同步主 PRD §8.5 与 OpenAPI。 |
| R-3 | P1 | 【隐私与生命周期冲突 / 数据模型不成立】PRD 允许往来对象是任意联系人且"提交只带类型与 ID、不附带姓名副本"，又要求"往来台账全家可见"、"联系人删除后记录保留并显示历史姓名"；但现有联系人支持 `owner_scope=private`（对他人不可读），且删除是物理删除行，不保留姓名，也没有软删除字段。结果是：私密联系人一旦被选为家庭可见的往来对象就泄露姓名；物理删除后无法按 ID 找回历史姓名；与"不提交姓名副本"的契约不能同时满足。 | `docs/prd/PRD-家庭记账.md:257,1004,1008,1056,1070,1095,1104,1114`；`docs/spec/PRD-MyMoments.md:351`；`internal/httpapi/permissions.go:68-78`；`internal/httpapi/handlers_contacts.go:198-219`；`internal/store/contacts.go:309-346`；`migrations/0001_init.sql:213-233` | 明确两条规则并落到数据模型：1）往来对象是否可以选私密联系人；建议限定为家庭可见联系人，或在选择器与提交接口拒绝 `private` 联系人，若必须允许则定义每条往来/台账的可见范围并调整"全家可见"。2）历史姓名只能由服务端持有：将联系人改为软删除（`deleted_at`，保留姓名）并在所有读取中按删除态脱敏；或在删除联系人时由服务端把对象姓名快照写入往来记录/单独快照表（客户端仍只提交 type+id，不矛盾），同时更新删除联系人确认弹窗与关联统计，纳入审计与主 PRD 通讯录章节。 |
| R-4 | P1 | 【完整性缺失 / 数据模型不成立】勾清规则在借还与人情往来之间不对称：借还只写了"选一条待收回/待归还记录，再选一条还记录，确认后双方标记已勾清"，没有定义是否允许部分勾清与一还对多借；人情往来允许一条入对多条还、部分勾清；§12.6 又要求所有部分勾清行显示已还/共多少；`FinanceExchangeLink` 只声明"一条入可对应多条还"，没有定义"还"记录本身被分配后的状态、目标记录剩余额度、双方金额约束、并发与删除/编辑联动。 | `docs/prd/PRD-家庭记账.md:1022-1025,1030-1034,1038-1046,1079-1081,1111-1113,1442` | 给出统一的勾清领域模型与写入协议：勾清目标是哪种记录、源记录是否可以拆分到多个目标（一还多借/一入多还）、部分金额的上限（不得超过源剩余和每一目标剩余）、对象与立场必须一致的校验、`FinanceExchangeLink` 唯一约束与金额合计不变量、记录状态（未勾清/部分/已勾清/手动勾清）是派生还是存储、清除/删除/编辑任一记录时关联的级联规则；所有勾清写入要求事务与幂等键，并补充并发双端勾清、超额的 AC。 |
| R-5 | P1 | 【完整性缺失 / 数据模型不成立】预算要求支持"节日预算可按月单独关闭或改额"、"修改年度默认金额影响当年及以后"、以及逐月基础预算微调；但 §17 的 `FinanceBudgetMonth` 只存"该月节日预算合计"，`FinanceBudgetFestival` 只有模糊的"是否按月覆盖"，没有按月按节日的金额/启停覆盖实体。另"占用节日"标记的账目在节日被当月停用或改额后如何归属（基础或该节日）也未定义，无法生成可靠的进度与迁移。 | `docs/prd/PRD-家庭记账.md:291,642,689-692,1435-1437` | 定稿预算存储模型：按年度的节日默认配置（年 + 节日键 + 默认金额 + 启停 + 生效年份）、按月基础预算覆盖、按月按节日的覆盖/停用记录（或等价的版本化明细结构），明确唯一键、年度切换的继承与已过去月份不可改动规则；定义"本月及以后"展开的幂等与未来月份覆盖优先级；定义节日停用/删除后已标记账目的归属与提示，以及修改账目日期导致占用节日失效的处理（清空并要求重选）、这些变化对历史最终结果的影响。 |
| R-6 | P1 | 【完整性缺失 / 边界未定义】存钱周期目标只写了"按期自动生成"、期次键示例 `2026-W50`、周目标跨月两个月显示、期末判定按家庭时区；没有定义开始日期落在周期中间时首期是完整周期还是部分周期、周周期以周一还是家庭 `week_start` 为准（现设置可配置）、月/年周期边界是否对齐自然月年、未来开始日期何时物化期次、指定结束日期落在期中如何处理、宽限期"上一期"如何定位、期次生成并发去重。 | `docs/prd/PRD-家庭记账.md:794-795,804,812,814,848,895,1439`；`migrations/0001_init.sql:4-8` | 在 PRD 或技术方案前补全周期边界规则：首期从开始日期起算或对齐日历周期的选择；周锚点与 `household_settings.week_start` 的关系；月/年周期的起止定义；未来开始日期的期次投递时点（懒生成或调度）；期中结束的最后一期是否允许部分周期/按比例目标；期次键规范与唯一约束（目标+期次键）、生成幂等、宽限定位与跨时区处理；给出示例期次表与 AC。 |
| R-7 | P1 | 【完整性缺失 / 审计基础设施缺失】PRD 要求对所有删除写操作落审计，并在 §17.2 列出删除、归类迁移、权限授予、CSV 导出、预算调整、往来对象变更、勾清/清除勾清、手动整体结清、管理员代建/代存等大量审计事件，且管理员可在设置中查看；仓库没有通用审计表/写入服务/查看入口，只有 API Token 审计，设置页也没有审计入口。 | `docs/prd/PRD-家庭记账.md:187,1403,1451-1455`；`migrations/0001_init.sql:361-368`；`web/src/views/SettingsView.vue:224-274` | 收敛审计方案并写入 PRD/技术约束：新增通用审计表与写入服务（操作者、动作、对象类型/ID、变更前后关键值、原因、时间、请求标识、敏感信息脱敏与保留周期），或把无法落地的承诺降级为各表 `updated_by/updated_at` + 结构化日志并相应删减"管理员可查看审计"的 AC。确定审计查看入口（设置 → 家庭 → 财务审计，仅管理员）、筛选分页、导出审计是否也进入审计日志；明确审计写入在事务内还是失败可重试。 |
| R-8 | P1 | 【集成点不符 / 完整性缺失】PRD 把通知开关放在"设置 → 通知 → 记账"并声明"与主 PRD 通知偏好结构一致"；现状设置页无通知分区、`notification_prefs` 是用户级 JSON 且无 UI/无写入入口、通知面板按硬编码 sourceType 跳转，且没有定义家庭级事件（预算阈值、节日预算、周期自动入账）的接收人范围与开关归属（用户个人还是家庭配置）。"某家庭某节日 80% 只提醒一次"也没有说明由谁收、谁关。 | `docs/prd/PRD-家庭记账.md:754,1371-1375,1378`；`web/src/views/SettingsView.vue:224-274`；`web/src/components/NotificationPanel.vue:25-41`；`web/src/types.ts:328,352`；`migrations/0001_init.sql:36-48`；`internal/store/notifications.go:42-61`；`internal/store/mentions.go:35-43` | 明确通知领域模型：逐类定义收件人（仅账本有权查看者/管理员/所有成员/仅创建者）、个人偏好与家庭级偏好的边界、默认值与关闭粒度、写入 `inbox_notifications` 时的偏好过滤与幂等键；新增"设置 → 通知 → 记账"面板或改为写入现有通知中心分组（需列出 UI 与接口）；为每个新通知定义新的 `sourceType` 与前端跳转目标（`/finance/...`）及权限失效后的脱敏降级；补通知创建、已读、失效、点击的 AC。 |
| R-9 | P1 | 【现状假设错误 / 集成范围未列】PRD 假设已有桌面顶部一级导航、手机底部导航与"更多"可配置入口、首页悬浮创建入口；现状是扁平 `navItems` + 侧边栏/抽屉、底部导航不存在、FAB 为全站入口且动作仅覆盖待办/日历/留言/便签；PRD 还假设有独立"成员详情页"与"联系人详情页签"，现状成员编辑是家庭页弹窗、联系人详情无页签；`/finance` 全部路由、首页 `finance` 卡片前后端注册、OpenAPI 和默认布局均不存在。 | `docs/prd/PRD-家庭记账.md:241-244,250-260,1051,1056,1338,1351-1352`；`web/src/components/AppShell.vue:25-34,66,77-82,261-274,384-391`；`web/src/router/index.ts:16-25`；`web/src/cards/registry.ts:27-40`；`internal/httpapi/handlers_dashboard.go:26-39`；`web/src/views/FamilyView.vue:36-40,271-289`；`web/src/views/ContactDetailView.vue:94-118` | 明确交付边界：要么列出导航改造（桌面入口、手机底部导航+更多、FAB 扩展）作为本需求新增工作与验收，要么按现状侧边栏/抽屉修正 PRD 描述；列清所有新增前端路由、路由守卫与模块内二级页签如何进入；定义成员详情是新增路由页还是扩展现有成员弹窗（否则"财务信息页签"无载体），联系人详情增加页签的交互；补齐首页卡片的前端 registry、后端 `dashboardCardDefs`、openapi 枚举、权限与默认布局。 |
| R-10 | P1 | 【权限模型冲突 / 前提不成立】PRD 引入 `finance.view_household` 权限位，并允许管理员查看/删除他人个人账目明细；主 PRD 明确规定仅自己可见内容管理员也不因管理员身份越权查看、个人账本在 PRD 中是新增例外；现有 `users` 仅有 `admin/member` 角色，`permissions.go` 按 visibility 的私有规则实现，成员更新接口无权限位字段，Token scope 目录无 `finance`。PRD 还让目标归属人看到他人代存收入的"来源收入摘要"，但未定义摘要投影字段，存在把管理员个人账目明细漏给孩子的风险。 | `docs/prd/PRD-家庭记账.md:130,190-198,846,1434,1515`；`docs/spec/PRD-MyMoments.md:53,89`；`migrations/0001_init.sql:21-34`；`internal/httpapi/permissions.go:1-78`；`internal/httpapi/server.go:104-110`；`internal/httpapi/handlers_tokens.go:14-26` | 先把权限规则与主 PRD 对齐：在主 PRD §2.3/§4.2/§7/§16 中明确记账模块为新增范围，并写明"个人账本对管理员可见/可删"是经用户同意的显式例外、其他 private 内容仍沿用旧规则；确定 `finance.view_household` 的存储、授予/收回接口与审计、会话内权限刷新，以及权限判定集中到服务端统一 helper；覆盖列表、详情、统计、搜索、导出、日历、通知、API Token 全链路；定义目标归属人可见的来源收入摘要字段白名单（只含日期/金额/来源说明，不含其他个人账目备注），不在前端做字段裁剪；补 Token scope 目录与测试矩阵。 |
| R-11 | P1 | 【跨模块生命周期缺失】记账 @ 家人生成待办并回写结清状态依赖现有待办模块；现有待办有完成与撤销完成接口（`DELETE /tasks/{id}/completion` 会写 `undone_at`）、删除接口，没有恢复已删除待办的接口；PRD 只定义了"待办完成→结清"和"待办删除→解除关联"，没有定义撤销完成、重新打开、待办删除后账目状态回退、待办恢复，也没有定义账目删除时"未完成待办同步取消（可撤销期内一并恢复）"与现有待办撤销机制如何衔接；生成失败重试与同一账目同一成员唯一性仍需明确事务/幂等落点。 | `docs/prd/PRD-家庭记账.md:411-419,423-428,434,1432`；`internal/httpapi/server.go:119-121`；`internal/model/model.go:119`；`internal/store/completions.go:74`；`internal/store/tasks.go:248-272` | 明确待办事件契约：完成/撤销完成/删除/归档的账目状态重算规则（撤销完成应回退对应链接的结清人/时间并重算已处理 n/m）；确认是否支持恢复已删除待办，若不支持则删除 PRD"可撤销期内一并恢复"或新增软删除恢复；账目删除时对待办的取消/恢复使用同一事务或补偿幂等键；`FinanceEntryTodoLink` 增加唯一约束（账目+成员）与失败重试状态；补撤销完成、待办删除、账目删除、生成失败重试的 AC。 |

## 非阻塞建议

| 编号 | 建议 | 依据 |
| --- | --- | --- |
| S-1 | 【PRD 内部一致性】§4.2 页面表仍写"勾清他人记录仅管理员"，与 §3.2 权限矩阵、§12.8 表格中"对象为本人（家庭成员）可勾清"矛盾，需统一；§12.9 第一条"选择自己以外的无效成员时阻止保存"表述歧义，应为"选择自己或无效成员时阻止保存"；§12.4 写"与记账、预算、存钱、账务档案并列"，与 §4.1 二级页签中放入"更多"的账务档案需要统一入口描述。 | `docs/prd/PRD-家庭记账.md:244,257,181,1051,1099-1101,1108` |
| S-2 | 【数据实体补充】§17 的实体清单缺少标签实体与账务档案附件实体：`FinanceEntry` 只有"标签"字段但搜索按标签、统计按标签维度、CSV 导出标签列都要求可检索；`FinanceRecord` 说复用媒体存储但未定义 `FinanceRecordAttachment` 及 3 张上限、可见范围与存储键清理。建议在技术方案中明确标签用关联表或 JSON 及索引，补 `FinanceRecordAttachment`，并为 `FinanceEntry` 的互斥字段（资金方向、立场、对象、占用节日、勾清状态）给出 CHECK/分离表选择。 | `docs/prd/PRD-家庭记账.md:291,1388,1439-1442` |
| S-3 | 【接口与前端集成清单】现有 `handleSearch` 只覆盖待办/日历/联系人/留言/便签等类型，结果结构需增加 `finance` 类型、金额精确匹配与权限过滤；Token scope 目录无 `finance`；首页卡片注册与 `dashboardCardDefs`、OpenAPI schema 枚举、通知面板 sourceType、路由均需列出改动点；搜索建议为财务账目加日期/账本/归类/标签组合索引与分页，导出采用流式写入并限制单次条数。 | `internal/httpapi/handlers_search.go:19`；`internal/httpapi/handlers_tokens.go:14-26`；`web/src/cards/registry.ts:27-40`；`internal/httpapi/handlers_dashboard.go:26-39`；`web/src/components/NotificationPanel.vue:25-41`；`web/src/router/index.ts:16-25`；`docs/prd/PRD-家庭记账.md:1386-1413` |
| S-4 | 【文档同步】PRD 自身声明与主 PRD 冲突时以本文为准并需同步，但当前主 PRD 的 §2.3 首期非目标（第 53 行）、§4.2 隐私规则（第 89 行）、§5 导航（第 99-110 行）、§7 家庭成员/§11 通讯录（第 189、337-351 行）、§15 设置（第 470-479 行）、数据实体与验收章节都未更新；`docs/design/02-data-model.md`、`docs/design/03-backend-api.md` 与 `internal/httpapi/openapi.yaml` 也没有财务模型与路由。建议在交付顺序中显式列为"文档同步"任务并给出章节清单，避免实现与主 PRD 继续漂移。 | `docs/prd/PRD-家庭记账.md:20,1073,1700-1709`；`docs/spec/PRD-MyMoments.md:53,89,99-110,189,337-351,470-479` |
| S-5 | 【可观测性与容量】家庭账目、往来、周期与统计在单家庭 SQLite 下数据量可控，但建议提前定下：账目/往来/附件/通知的索引（账本+日期、创建者+日期、归类+日期、模板+期次键唯一、目标+期次键唯一）、统计与日历聚合避免前端自行累加、CSV/导出流式与上限、周期生成与通知失败的 `slog` 字段（household_id、template_id、period_key、entry_id、idempotency_key、error_code），并明确账目/往来 2,000 条、档案 200 条等上限触发时的服务端错误码与前端文案。 | `docs/prd/PRD-家庭记账.md:1428-1448,1444-1449,1470-1495`；`docs/CodingStandards.md` 第 6 节 |
| S-6 | 【待确认事项收敛】§20.2 中第 1（家庭汇总含个人账本合计）、第 4（家庭财务权限是否细分）、第 7（HEIC 依赖）、第 10（预算金额是否对普通成员隐藏）、第 22（占用节日是否只支持单节日/是否按标签自动归并）会直接改变表结构、权限 helper 或依赖打包；进入技术方案前请按当前默认锁定并在 PRD 标注"已确认默认"，或明确列为后续迭代，避免技术方案返工。 | `docs/prd/PRD-家庭记账.md:1704-1727` |

## 复核记录

- 第 1 轮：架构师基于 v0.14 首轮评审，结论「需修改」；发现 11 项 P1（无 P0）：后台任务载体、媒体/HEIC 附件栈、联系人隐私与删除历史、往来勾清模型、预算按月节日覆盖、存钱周期边界、审计基础设施、通知偏好与收件人、导航/卡片/成员详情现状、权限模型与主 PRD 冲突、待办互操作生命周期。需领域专家/产品先修订 PRD（尤其 R-3/R-4/R-5/R-6/R-10/R-11 的数据契约）并对齐主 PRD，再进行第 2 轮复核后进入技术方案。

---

# 评审记录：实现评审（G2）

- task-id：20261218-finance-prd
- 评审角色：架构师
- 被审产物：`02-tech-design.md`、`04-impl.md`、提交 `edb50af`/`ea5b1c1`/`79ea030` 实际代码
- 日期：2026-12-18
- 轮次：第 1 轮 / 最多 3 轮
- 模型说明：技能建议 DeepSeek V4 PRO，当前会话为 DeepSeek V4.1 Flash，按用户指示继续评审

## 结论

不通过

## 阻塞项

| 编号 | 严重度 | 问题 | 依据（编号/文件:行） | 修改要求 |
| --- | --- | --- | --- | --- |
| R-1 | P0 | 【完整性缺失】成员与联系人「财务信息」页签前端完全缺失，服务端 `/finance/parties/{type}/{id}/finance` 已就绪但无任何界面入口，PRD §12 与 AC §19.9 无法验收。 | `02-tech-design.md:109,359`；`04-impl.md`「未完成」第 2 条；`web/src/views/FamilyView.vue`、`web/src/views/ContactDetailView.vue` 无 finance 相关代码 | 在成员详情与联系人详情补财务页签（四数字 + 未勾清优先列表 + `hasRecords=false` 隐藏），或由领域专家书面同意将该能力移出首期验收并同步修订 PRD AC。 |
| R-2 | P1 | 【完整性缺失】设置页缺少记账相关分区：财务通知偏好（A5 承诺可逐类关闭）、成员财务查看授权、审计日志入口、档案类别管理；这些只能靠直接调 API 完成。 | `02-tech-design.md:109,330,358`；`web/src/views/SettingsView.vue` 无 finance 内容；`04-impl.md`「未完成」第 1、2 条 | 在设置页新增「记账」分区并复用 `PATCH /me/preferences`、`PATCH /family/members/{id}/finance-permission`、`GET /audit-logs`。 |
| R-3 | P1 | 【交互不符】删除/勾清/解绑等危险操作使用 `window.confirm` 与 `window.prompt`，共 10 处，未使用仓库既有 `AppConfirmDialog`，与全站交互和 DESIGN.md 约定不一致，且 `prompt` 无法做必填校验与无障碍提示。 | `web/src/views/FinanceView.vue:185,188,230,263,548,658,680,761,772,851`；`web/src/components/base/AppConfirmDialog.vue` | 全部替换为 `AppConfirmDialog`，删除原因改为对话框内必填输入。 |
| R-4 | P1 | 【安全】CSV 导出未对以 `= + - @` 开头的文本做前置单引号转义，存在电子表格公式注入风险；方案明确要求。 | `02-tech-design.md:350`；`internal/httpapi/handlers_finance_more.go:374-439`（无 `strings.HasPrefix` 处理） | 在写 CSV 前统一 sanitize 所有字符串列，并补用例覆盖 `=cmd`、`+1`、`-1`、`@x`。 |
| R-5 | P1 | 【完整性缺失】导出固定 `limit=50000` 且无超限判断，超出部分被静默截断，违反方案「不静默截断、返回 `finance_export_too_large` 并引导缩小范围」。 | `02-tech-design.md:390,434`；`internal/httpapi/handlers_finance_more.go:392-394` | 先查总数或探测第 50001 条，超限返回稳定错误码与提示；前端展示对应文案。 |
| R-6 | P1 | 【契约不一致】导出 CSV 列序与列集合和方案/PRD 不一致（实现为 日期、时间、账本、资金方向、归类、金额、退款金额、支付方式、受益成员、记账人、商家/对方、备注、标签、占用节日、来源），且 04 声称「CSV 完整列序与审计」已完成，与代码不符。 | `02-tech-design.md:350`；`internal/httpapi/handlers_finance_more.go:403`；`04-impl.md`「S6」 | 按 PRD §16.2 列序重排（含大类/子类分列），或经领域专家确认新列序并修订 PRD 与技术方案后回写 04。 |
| R-7 | P1 | 【抽象不足】`FinanceView.vue` 单文件约 1800 行承载 8 个标签页与 6 个弹窗，未按方案拆分 `views/finance/`、`components/finance/`、`stores/finance.ts`；04 未记录该结构偏差。 | `02-tech-design.md:108`；`web/src/views/FinanceView.vue`（全文件）；`04-impl.md` | 至少按页签拆为独立组件文件并抽出共享状态，或说明单文件方案的理由与后续拆分计划并经架构确认。 |
| R-8 | P1 | 【数据模型不一致】往来「单边勾清」实际写 `finance_entries.manual_settled_at`，而方案规定写 `finance_exchange_links(source_entry_id NULL, is_manual=1)` 且「每目标仅一条」；迁移中的 `is_manual` 列无任何写入路径成为死字段，也没有 manual 唯一约束，04 未说明该偏离。 | `02-tech-design.md:248,294`；`migrations/0004_family_finance.sql:159-170`；`internal/httpapi/handlers_finance_more.go:181-205`；`internal/store/finance_exchanges.go:120`（只写 `is_manual=0`） | 二选一并回写 02/04：①恢复链接表实现并补 manual 唯一约束；②删除 `is_manual` 死列，把「手动整体结清」在方案中改为 entry 字段语义，补状态派生与清除路径说明。 |
| R-9 | P1 | 【幂等】`Idempotency-Key` 仅按键重放首次响应，未校验同一 key 不同请求体，方案明确要求返回冲突；04 已说明但未获确认，存在客户端误用拿到旧结果的静默风险。 | `02-tech-design.md:124,367`；`04-impl.md`「偏差」第 2 条 | 在 `idempotency_keys` 增加请求体哈希并比对，不一致返回 409；或由架构/产品书面确认接受该降级并写入方案。 |
| R-10 | P2 | 【完整性缺失】方案要求记账页/明细页打开时轻量懒触发 `ensureDueRecurring`/`ensureSavingsPeriods`，实现只有 60 秒调度器，停机恢复后最长延迟一个 tick；04 未说明。 | `02-tech-design.md:116`；`cmd/server/main.go:60-73` | 在 `/finance/meta` 或列表入口加幂等懒触发，或补充说明并修订方案。 |
| R-11 | P2 | 【文档追溯】02 末尾 G1 仍为「待确认」，而实现已按 A1–A7 默认口径完成；04 未记录 G1 结论与确认人/时间，追溯断链。 | `02-tech-design.md:493-502`；`04-impl.md` 全文 | 回写 G1 结论（通过/条件通过）与 A1–A7 确认结果，并在 04 引用。 |
| R-12 | P2 | 【可追溯性】02 正文未定义 DS-1～DS-16 条目，§12 需求映射表引用的编号悬空，评审与测试无法按编号定位设计落点。 | `02-tech-design.md:461-477` | 补 DS 条目定义表（编号 → 章节/接口/表），或把映射表改为章节号引用。 |

## 非阻塞建议

| 编号 | 建议 | 依据 |
| --- | --- | --- |
| S-1 | `FinanceEntryDialog` 的 `allCategories()` 在渲染期每次调用重建数组，改为 `computed` 并缓存分类树。 | `web/src/components/business/FinanceEntryDialog.vue:allCategories` |
| S-2 | 为 CSV 表头列序与公式注入防护补快照用例，并把「导出超限」纳入 httpapi 测试。 | `internal/httpapi/finance_test.go` |
| S-3 | 目前 finance 只有领域与 httpapi 集成测试，建议补 store 层事务用例（勾清并发、存入合计、预算过去月锁定）。 | `internal/finance/finance_test.go`、`internal/httpapi/finance_test.go` |
| S-4 | 记账页每次切换标签页都会重复拉取 meta/goals，建议加会话内缓存与失效策略（方案 §9 已提）。 | `web/src/views/FinanceView.vue:onMounted/onTabChange` |

## 复核记录

- 第 1 轮：结论「不通过」。P0 1 项（成员/联系人财务页签前端缺失），P1 8 项（设置页记账分区、危险操作交互、CSV 注入与静默截断、CSV 列序契约、页面拆分、手动勾清数据模型、幂等体校验），P2 3 项（懒触发、G1 回写、DS 编号）。已核验通过的部分：迁移表/索引/CHECK 与 §4.2 基本一致（`migrations/0004_family_finance.sql:76-123`）、家庭/个人账目与借还勾清权限矩阵、存钱期次键 `W:/M:/Y:` 与方案一致、CSV BOM+CRLF 与导出审计已落地、前端样式已统一设计令牌。
- 第 2 轮：结论「需修改」。第 1 轮 P0/P1 全部关闭（R-1～R-10），R-11 已于 2026-12-18 获领域专家确认后关闭（A1–A7 均 Yes），R-12 关闭；新增 P2 4 项（私密联系人页签越权读取 R-13、包级可变全局 R-14、单边勾清字段语义与约束 R-15、impeccable 未执行 R-16），非阻塞 3 项（S-5～S-7）。验证结论：`go build ./...`、`go test ./...`、`npm run typecheck`、改动文件 `eslint`、`npm run build` 均通过。

# 评审记录：实现评审（G2·第 2 轮）

- task-id：20261218-finance-prd
- 评审角色：架构师
- 被审产物：`02-tech-design.md`、`04-impl.md`、工作区未提交改动
- 日期：2026-12-18
- 轮次：第 2 轮 / 最多 3 轮
- 模型说明：技能建议 DeepSeek V4 PRO，当前会话为 DeepSeek V4.1 Flash；按用户指示继续评审，结论以产物与代码为准

## 第 1 轮阻塞项关闭情况

| 编号 | 状态 | 核验证据 |
| --- | --- | --- |
| R-1 | 已关闭 | `web/src/components/finance/FinancePartyPanel.vue` 提供四数字、筛选、勾清/单边/清除与预填新增；`web/src/views/FamilyView.vue` 成员详情弹窗新增「资料/财务信息」页签；`web/src/views/ContactDetailView.vue` 以 `hasFinance` 控制页签显隐 |
| R-2 | 已关闭 | `web/src/components/business/FinanceSettingsPanel.vue` + `web/src/views/SettingsView.vue:229-231`，覆盖通知偏好、成员授权、档案类别、审计 |
| R-3 | 已关闭 | 全仓 `window.confirm/window.prompt` 为 0；删除他人个人账目改为 `AppDialog` 内 `AppField/AppInput` 必填原因（`FinanceView.vue`） |
| R-4 | 已关闭 | `internal/httpapi/handlers_finance_common.go:70-86`；账目/往来/存钱三处导出均调用 `sanitizeCSVRow` |
| R-5 | 已关闭 | `internal/httpapi/handlers_finance_more.go:394-404` 探测第 50001 条并返回 422 `finance_export_too_large`；前端 `downloadCsvFile`（`web/src/api/finance.ts:3-27`）解析错误并提示 |
| R-6 | 已关闭 | `handlers_finance_more.go:410` 表头与 PRD §16.2 逐列一致；`finance_export_test.go` 锁定列序与金额格式 |
| R-7 | 已关闭（有偏差待回写） | `web/src/views/FinanceView.vue` 399 行；`web/src/views/finance/` 8 个页签组件 + `shared.ts` + `finance.css`；未建 02 §2.2 所列 `stores/finance.ts`，见 S-5 |
| R-8 | 已关闭 | `migrations/0005_finance_manual_settle.sql` 删除 `is_manual`；`internal/store/finance_entries.go` 聚合与 `finance_exchanges.go:119-121,156-189` 已清理；02/design:248 改写入 entry 字段语义与状态派生 |
| R-9 | 已关闭 | `handlers_finance_common.go:323-340` 暂存请求体哈希，`:342` 起比对并返回 409 `finance_idempotency_conflict`；四处写入口均先 `stashRequestBody`；`finance_export_test.go` 覆盖同键异体与同体重放 |
| R-10 | 已关闭 | `handlers_finance_entries.go:26-46` 懒触发（30 秒节流），`/finance/meta` 入口调用 |
| R-11 | 已关闭（2026-12-18 补记） | 02/design §14 已由领域专家在本次会话逐条确认 A1–A7（批注 `Ans：Yes.` 且 8 项含命名差异），结论更新为「通过」，确认方式与确认人已写入；遗留项仅为主 PRD 同步时点，不阻塞 |
| R-12 | 已关闭 | 02/design 新增 §11.1 DS-1～DS-16 定义表，§12 映射编号可定位 |

## 结论

需修改

## 阻塞项

| 编号 | 严重度 | 类别 | 问题 | 依据（文件:行） | 修改要求 |
| --- | --- | --- | --- | --- | --- |
| R-13 | P2 | 其他（隐私） | 成员/联系人财务页签的两个服务端入口未做对象可读性校验：`handleFinancePartySummary` 与 `handleContactFinanceTab` 仅校验对象存在，未调用 `canReadContact`；对 `owner_scope='private'` 的联系人，任何成员只要知道 ID 就能取到该联系人姓名与 `hasRecords`，绕过联系人详情页的私密可见性。 | `internal/httpapi/handlers_finance_more.go:262-291`；`internal/httpapi/handlers_finance_exchanges.go:282-309`；`internal/httpapi/permissions.go` 中 `canReadContact` | 两个入口补 `canReadContact` 校验（不可读按 404 处理，与联系人详情一致），并补一条「他人私密联系人返回 404」的用例。 |
| R-14 | P2 | 其他（编码规范） | 懒触发使用包级可变全局 `var financeLazyTick struct{ sync.Mutex; last time.Time }`，违反 `docs/CodingStandards.md` §6「不使用全局可变状态；确需缓存时用显式结构体持有」的必须条目。 | `internal/httpapi/handlers_finance_entries.go:26-46`；`docs/CodingStandards.md:122` | 把节流状态挂到 `Server` 结构体字段（或显式 ticker 结构体）并由装配处注入，移除包级可变变量。 |
| R-15 | P2 | 生命周期缺失 / 抽象不足 | 单边勾清复用 `finance_entries.manual_settled_at/by` 后，与「待办手动整体结清」共用同一字段但缺少领域约束：`SetManualSettle` 不校验账目是否为往来目标（借/入）、是否存在部分勾清关联，也不校验影响行数，可对「还」记录或已部分勾清记录写入，导致 `ExchangeState` 直接判为 settled 而链接仍在；同时该动作审计为 `finance.entry.manual_settle`、权限走 `canEditEntry`，与往来页 `finance.exchange.settle/clear`+`canSettleExchange` 不一致。 | `internal/store/finance_todo.go:98-120`；`internal/httpapi/handlers_finance_more.go:188-206`；`internal/httpapi/handlers_finance_entries.go:837-860`；`internal/finance/exchange.go:65-73`；`02-tech-design.md:248` | 明确「单边勾清」与「待办手动结清」是同一语义还是两个状态；若同一语义，在 `SetManualSettle` 增加目标域校验（仅借/入）、已存在链接时的拒绝或清理策略、`RowsAffected=0` 返回 404，并统一审计动作与权限谓词；若不同语义，拆独立字段或独立链接记录。结果回写 02/design 与 04。 |
| R-16 | P2 | 其他（交付门槛） | 本轮新增成员/联系人页签与设置页记账分区属于 Web UI 改动，但 impeccable 走查未执行；`04-impl.md` 自述「尚未执行」。按技能硬性规则与仓库 UI 规范，UI 改动需经检查通过后才可交付。 | `04-impl.md:86`；`docs/DESIGN.md` | 执行 impeccable 走查并记录结论与修复项；若走查发现问题需在 04 记录修复结果。 |

## 非阻塞建议

| 编号 | 建议 | 依据 |
| --- | --- | --- |
| S-5 | 回写 02 §2.2 的文件清单偏差：实现使用 `web/src/api/finance.ts` + 父组件持有共享状态，未建 `services/finance.ts`/`stores/finance.ts`；在 04「偏差」中补一条说明，或按方案补 Pinia store。 | `02-tech-design.md:108`；`04-impl.md` |
| S-6 | 第 1 轮 S-2 只完成一半：已补列序与注入用例，未覆盖「导出超限」。建议加一条以 `limit+1` 探测的用例或记录不测理由。 | `internal/httpapi/finance_export_test.go`；`handlers_finance_more.go:394-404` |
| S-7 | `manual-settle` 路由与往来勾清路由对同一 `manual_settled_at` 写入但审计动作不同，设置页审计筛选按 `action` 维度会分散；建议在 04 的「已知问题」中登记，待 R-15 定案后统一。 | `internal/httpapi/routes_finance.go:23-28,53-55` |

## 待确认问题（本次会话直接提问）

1. ~~G1 的 A1–A7 是否按 02/design §14 所列默认口径确认~~ → 已确认（2026-12-18，见 02/design §14 与 R-11）。
2. 单边勾清与待办手动整体结清是否允许共用 `manual_settled_at`（由此产生 R-15 的约束缺口）？
3. 私密联系人的财务页签数据是否要求与联系人详情同权限（推荐，即 R-13 修复）？
4. R-7 的共享状态放在 `FinanceView` 父组件、不建 `stores/finance.ts`，是否接受并回写 02？

# 评审记录：实现评审（G2·第 3 轮）

- task-id：20261218-finance-prd
- 评审角色：架构师
- 被审产物：`02-tech-design.md`、`04-impl.md`、工作区未提交改动
- 日期：2026-12-18
- 轮次：第 3 轮 / 最多 3 轮
- 模型说明：技能建议 DeepSeek V4 PRO，当前会话为 DeepSeek V4.1 Flash；按用户指示继续评审，结论以产物与代码为准

## 第 2 轮阻塞项关闭情况

| 编号 | 状态 | 核验证据 |
| --- | --- | --- |
| R-13 | 已关闭 | `internal/httpapi/handlers_finance_more.go:275-279`、`internal/httpapi/handlers_finance_exchanges.go:289-293` 均校验 `canReadContact` 且不可读返回 404；`internal/httpapi/finance_test.go:221` `TestFinancePartySummaryContactPrivacy` 覆盖他人/管理员 404 与本人 200，实测通过 |
| R-14 | 已关闭 | `internal/httpapi/server.go:40` 新增 `financeLazy financeLazyThrottle` 字段；`internal/httpapi/handlers_finance_entries.go:26-53` 改为结构体+`allow` 方法并持锁节流；`financeLazyTick` 包级可变变量已移除 |
| R-15 | 已关闭（遗留谓词缺陷转 R-17） | `internal/store/finance_todo.go:100-164` 事务内校验还记录/无待办 422、已有勾清链接 409、影响行数=0 返回 `ErrNotFound`，审计动作按账目领域统一；`internal/httpapi/finance_permissions.go:101-115` 与 `handlers_finance_entries.go:859`、`handlers_finance_more.go:193` 共用 `canManualSettleEntry`；`02-tech-design.md:170,181,248` 与 `docs/design/10-family-finance.md` 同步；`internal/httpapi/finance_test.go:251` 覆盖约束与审计 |
| R-16 | 已关闭 | `04-impl.md` 记录 impeccable 上下文加载、`detect` 源码扫描（15 文件 0 发现）与 7 项修复；代码证据：`FinanceView.vue:336` 与 `FinanceRecordsTab.vue:204` 用 `at-sr-only`，`FinancePartyPanel.vue:163-166`、`FinanceCalendarTab.vue:123,131`、`FinanceBudgetTab.vue:177` 改为 `role="group"` + `aria-pressed`；渲染态元素级扫描限制已在 04 说明 |
| S-5 | 已关闭 | `02-tech-design.md:108`、`docs/design/10-family-finance.md:108` 与 `04-impl.md:177` 已标注 `api/finance.ts` + 父组件共享状态的偏差 |
| S-6 | 已关闭 | `internal/httpapi/finance_export_test.go:91` `TestFinanceEntriesExportTooLarge` 以 50001 条探测返回 422；`internal/store/finance_entries.go:190-204` 按 500 条分批查询，修复 32766 变量上限边界 |
| S-7 | 已关闭 | 借/入目标在 `manual-settle` 与往来单边勾清两入口统一写 `finance.exchange.settle`/`finance.exchange.clear` |

## 结论

需修改

## 阻塞项

| 编号 | 严重度 | 类别 | 问题 | 依据（文件:行） | 修改要求 |
| --- | --- | --- | --- | --- | --- |
| R-17 | P1 | 其他（权限 / 破坏既有契约） | R-15 统一权限谓词时 `canManualSettleEntry` 先判管理员、后判个人账本，导致管理员可对**他人个人账目**执行 `POST/DELETE /finance/entries/{id}/manual-settle`（只要该个人账目含待办链接，store 校验通过并写入 `manual_settled_at/by`），与主规则「管理员对他人个人账目只有查看与删除权，没有编辑权」及既有 `canEditEntry` 行为冲突；前端管理员查看他人个人账目详情时 `settleState` 非空即显示「手动整体结清/撤销手动结清」按钮（`web/src/views/FinanceView.vue:343-345`），可实际点击成功。此为第 2 轮修复引入的权限回归。 | `internal/httpapi/finance_permissions.go:101-115`（105 行先 `isAdminUser` 返回 true，108 行才判断 personal）；`internal/httpapi/handlers_finance_entries.go:855-862`（`canReadEntry` 对 admin 为 true，随后 `canManualSettleEntry` 放行）；`internal/httpapi/handlers_finance_more.go:188-197`；`web/src/views/FinanceView.vue:343-345`；`docs/prd/PRD-家庭记账.md:186,329,424,1515`；`02-tech-design.md:181` | 1）`canManualSettleEntry` 将 `BookType == "personal"` 判定前置：个人账本仅 `OwnerUserID == u.ID` 可操作，管理员不得操作他人个人账目；管理员权限仅作用于家庭账本与往来记录（往来强制家庭账本）。2）补齐未通过 `canReadEntry` 时的返回一致性：往来别名 `manual:true` 入口对他人不可读个人账目按 404 或至少不泄露存在性（与账目详情入口对齐）。3）前端 `FinanceView.vue` 在 `viewingOtherPersonal` 或「个人账本且非本人」时隐藏手动结清/撤销按钮。4）回写 `02-tech-design.md:181` 与 `docs/design/10-family-finance.md:181` 的权限描述（明确管理员仅限家庭账本），`04-impl.md` 记录修复。5）新增用例：管理员对他人含待办链接的个人账目 POST 与 DELETE `manual-settle` 均被拒绝（403），本人仍可成功；`TestFinanceManualSettleConstraints` 补充该断言。 |

## 非阻塞建议

| 编号 | 建议 | 依据 |
| --- | --- | --- |
| S-8 | `02-tech-design.md:170` 与 `docs/design/10-family-finance.md:170` 对 `exchanges/settle` 的 `manual:true` 写「仅无链接的借/入目标」，实际 `SetManualSettle` 也允许含待办链接的非往来账目；建议改为「与 `manual-settle` 同一约束」以与实现和 §3.2/§4.2 描述一致。 | `02-tech-design.md:170,181,248`；`internal/store/finance_todo.go:108-129` |
| S-9 | 存在 4 处仅用于压制未使用导入的冗余占位 `var _ = ...`（`handlers_finance_common.go:398`、`handlers_finance_entries.go:887`、`handlers_finance_stats.go:728`、`store/finance_recurring.go:360`）；虽非可变全局状态（不违反 R-14），但会掩盖真实未使用导入，建议随 R-17 修复顺手清理。 | `internal/httpapi/handlers_finance_common.go:398`；`internal/httpapi/handlers_finance_entries.go:887`；`internal/httpapi/handlers_finance_stats.go:728`；`internal/store/finance_recurring.go:360` |
| S-10 | impeccable 源码走查与 `detect` 通过，但元素级渲染扫描（tiny-text/low-contrast、窄屏与深色主题截图）因未启动 dev server 与种子数据未执行；已在 04 登记，建议在测试阶段或手工验收时补做一次真实浏览器走查。 | `04-impl.md:105-120,182` |

## 复核验证

- 后端：`gofmt -l internal` 无输出；`go build ./...` 通过；`go test ./...` 全部通过（含第 2 轮新增的 3 个用例）。
- 前端：`npm run typecheck` 通过；改动文件 `eslint` 无报错；`npm run build` 成功。
- 文档：`02-tech-design.md` 与 `docs/design/10-family-finance.md` 的 §2.2、§3.2、§4.2 修改一致。

## 轮次说明

G2 已进行满 3 轮（含首次评审），第 3 轮结论仍为「需修改」（仅剩 R-17 一项 P1 权限回归，修改点集中、可定位可修）。按 `references/workflow.md`「同一环节最多 3 轮，第 3 轮仍未通过停止并请用户决定」，本轮停止并交由用户选择处理方式。

# 评审记录：G2 第 3 轮收尾复核（R-17 专项）

- task-id：20261218-finance-prd
- 评审角色：架构师
- 被审产物：`02-tech-design.md`、`04-impl.md`、工作区未提交改动
- 日期：2026-12-18
- 范围：用户决定破例做一次最小修复，仅复核 R-17，不扩大范围
- 模型说明：技能建议 DeepSeek V4 PRO，当前会话为 DeepSeek V4.1 Flash；按用户指示继续评审，结论以产物与代码为准

## 核验结果

| 编号 | 状态 | 核验证据 |
| --- | --- | --- |
| R-17 | 已关闭 | 1）`internal/httpapi/finance_permissions.go:101-115` 已改为先判 `BookType == "personal"`（仅 `OwnerUserID == u.ID` 返回 true），后判管理员与家庭账本创建者/往来对象；2）`internal/httpapi/handlers_finance_more.go:193-199` 往来别名 `manual:true` 入口先 `canReadEntry`（不可读 404），再 `canManualSettleEntry`（管理员操作他人个人账目返回 403）；3）`web/src/views/FinanceView.vue:343` 按钮条件已限定 `bookType !== 'personal' || ownerUserId === auth.user?.id`；4）`02-tech-design.md:181` 与 `docs/design/10-family-finance.md:181` 权限描述已同步；5）`04-impl.md:121-127` 已记录修复与验证；6）`internal/httpapi/finance_test.go:291-312` 新增断言：管理员对他人含待办个人账目 POST/DELETE `manual-settle` 及往来别名 `manual:true` 均返回 403，本人 POST/DELETE 均返回 200，用例实测通过 |

## 结论

通过

## 阻塞项

无（P0：0，P1：0，R-17 已关闭）。

## 非阻塞建议（承接第 3 轮，不阻塞进入测试阶段）

| 编号 | 建议 | 依据 |
| --- | --- | --- |
| S-8 | `02-tech-design.md:170` 与 `docs/design/10-family-finance.md:170` 的 `exchanges/settle` `manual:true` 约束描述可与「与 `manual-settle` 同一约束」对齐（本次按最小范围未改）。 | `02-tech-design.md:170`；`internal/store/finance_todo.go:108-129` |
| S-9 | 冗余 `var _ = ...` 占位可后续清理（本次按最小范围未改）。 | `internal/httpapi/handlers_finance_common.go:398`；`internal/httpapi/handlers_finance_entries.go:887`；`internal/httpapi/handlers_finance_stats.go:728`；`internal/store/finance_recurring.go:360` |
| S-10 | 真实浏览器渲染态 impeccable 走查建议在测试阶段或手工验收补做。 | `04-impl.md:107-119,186` |

## 复核验证

- 后端：`gofmt -l internal` 无输出；`go build ./...` 通过；`go test ./...` 全部通过（`TestFinanceManualSettleConstraints` 0.49s 通过，含 R-17 新断言）。
- 前端：`npm run typecheck` 通过；`npx eslint src/views/FinanceView.vue` 无报错；`npm run build` 成功。
- 文档：`02-tech-design.md` 与 `docs/design/10-family-finance.md` §3.2 权限描述一致。

G2 门禁通过，可进入下一阶段（测试专家编写 05-test-plan.md / 执行 06-test-report.md）。
