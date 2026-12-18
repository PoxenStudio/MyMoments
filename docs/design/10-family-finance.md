# 技术方案：家庭记账模块

- task-id：20261218-finance-prd
- 版本：v1.0（对应 PRD v0.14）
- 作者：架构师
- 日期：2026-12-18
- 说明：本文为家庭记账模块的技术方案，后文用 DS 编号标记设计条目，供开发实现与评审引用。阶段产物副本见 `artifacts/20261218-finance-prd/02-tech-design.md`。

## 1. 方案概述与取舍

### 1.1 范围

覆盖 `docs/prd/PRD-家庭记账.md`（v0.14）的全部首期内容：

- 双账本（我的账本 / 家庭账本）、三档记账类别（家庭 / 借还 / 人情往来）、归类管理、账目 CRUD、退款与明细流。
- 记账 @ 家人生成待办及结清状态聚合、图片附件与 HEIC 转码、账务档案及附件。
- 家庭账本预算（基础预算、节日预算、逐月微调、独立进度与提醒）。
- 存钱目标（周期目标、存入关联、宽限期、状态判定、年度达成）。
- 借还与人情往来台账、勾清 / 部分勾清 / 手动勾清、成员与联系人详情财务信息页签。
- 收支统计工具、收支日历与筛选、首页记账卡片、全局搜索、CSV 导出、API Token、通知偏好。
- 服务端权限、审计、后台任务、迁移与 OpenAPI 更新。

### 1.2 核心决策与取舍

| 编号 | 决策 | 取舍与理由 |
|---|---|---|
| D1 | 沿用单进程 Go + SQLite 单实例架构，新增进程内调度器 `internal/jobs`（60 秒 tick，启动即补扫） | 不引入外部队列/worker，符合现有单容器部署与“一个库只允许一个实例”的约束；所有周期生成、存钱期末判定与提醒用（幂等键 + 唯一约束）保证重复执行安全。代价是不支持多实例横向扩展；未来多实例时需要引入 leader 选举或独立 worker。 |
| D2 | 账目主表 `finance_entries` 同时承载家庭、借还、人情三类记录，勾清关系单独存 `finance_exchange_links` | 账目列表、搜索、导出、权限与统计统一走一条主表；互斥字段用 CHECK 约束约束，勾清状态由链接金额派生，避免多处状态不一致。 |
| D3 | 预算采用“年度物化月度快照 + 当月节日明细”，节日日期由 `internal/holiday` 按年换算，不把农历日期落库 | 解决 `FinanceBudgetMonth` 无法表达按月停用/改额节日的问题，也保证已过去月份不被后来改基准回改。预算计算完全由已落库的月度快照决定，读取路径稳定。 |
| D4 | 抽出共享媒体能力 `internal/media`：MIME 校验、HEIC→JPEG、客户端/服务端缩放、缩略图、存储键、清理；新增 `finance_entry_attachments`、`finance_record_attachments` 两张表，家庭容量统计合并 `task_media` + 两张财务表 | 不新建第二套文件服务；保留任务媒体现有 20 张 / 20 MiB 规则，记账附件 9 张 / 10 MiB、档案附件 3 张 / 10 MiB；HEIC 转码对任务媒体同步生效。 |
| D5 | 往来对象只接受有效对象 ID（`user`/`contact`）；联系人删除改为软删除（`contacts.deleted_at`），名称由服务端解析 | 满足“不提交姓名副本、删除后仍显示历史姓名”。同时限制往来对象只能选择 `owner_scope='household'` 且未删除的联系人，避免私密联系人信息通过往来台账泄露。 |
| D6 | 财务权限位落在 `users.finance_view_household` 单列，管理员天然具备；权限判定集中在服务端 `finance_permissions.go` 与 DB 查询约束 | 与现有 `User`/`permissions.go` 的判定方式一致，避免权限表 join；API Token 增加 `finance` 作用域并与用户权限取交集。管理员查看/删除他人个人账目作为显式例外记录在权限矩阵与审计中。 |
| D7 | 复用 `inbox_notifications` 和 `user_preferences.notification_prefs`，新增 `finance_*` sourceType 与 `finance` 偏好分组，写通知时统一走幂等键 | 不新建通知表；预算/节日等家庭级事件按活跃成员逐人写通知（含用户偏好过滤），`idempotency_key` 保证同月同阈值/同节日同年度只提醒一次。 |
| D8 | 新增 `/finance` 路由树与 `FinanceView` 外壳，所有写入在服务端校验；前端筛选状态存 localStorage，常用归类/最近账本/支付方式存账号偏好 | 与现有 Vue 3 + Pinia + App* 组件体系一致，不引入图表库；首页卡片前后端与 openapi 同步增加 `finance` 类型。 |

### 1.3 产品前提（PM 复核建议，待 G1 确认）

架构评审后产品经理已给出以下默认口径；本技术方案先按此落地，领域专家在 G1 如否改，对应影响列在最后一列：

| 编号 | 默认口径 | 若变更的影响 |
|---|---|---|
| A1 | 往来对象只允许**家庭可见**联系人；私密联系人需先改为家庭可见；联系人删除后由软删除保留历史姓名。 | 若允许私密联系人：需给 `finance_entries` 增加对象可见性并对往来列表做逐对象过滤；见 §8.4。 |
| A2 | 借还与往来统一：一条借/入可被多条还部分勾清；一条还只能核销一个目标；还金额大于剩余时按剩余核销并提示；“还”不进入待勾清区。 | 若允许一条还拆给多笔，需要改 `finance_exchange_links` 唯一约束和勾清接口入参；见 §4、§7。 |
| A3 | 节日当月停用/改额不改历史归属；节日被关闭后，已标记该节日的支出归入基础预算并提示受影响笔数。 | 若要求禁止关闭或迁移账目，需要增加校验与批量迁移接口；见 §6.5。 |
| A4 | 存钱周期从开始日期起算完整周期：周为每 7 天；月按开始日期的“日”对齐（遇月末取最后一天）；年按满一年；未来开始日期在开始前只显示“计划中”。 | 若改为按自然周/自然月对齐，只需替换 `internal/finance/savings.go` 的周期算法与 `period_key` 规则；表结构不变。 |
| A5 | 家庭级财务通知（预算 80/100%、节日预算 80%、周期自动入账）默认发给全部活跃成员，个人可在设置 → 通知 → 记账逐类关闭；存钱提醒只发给目标归属人；周期提前提醒发给模板创建者。 | 若要改为家庭级总开关或仅管理员接收，调整通知创建时的收件人集合与偏好 UI；表结构不变。 |
| A6 | 管理员可查看、删除他人个人账目，但不能编辑；目标归属人看到的代存来源摘要字段固定为：日期、金额、归类、存入人姓名。 | 若收紧管理员权限或增加摘要字段，修改 `finance_permissions.go` 与摘要 DTO；见 §8.1、§8.3。 |
| A7 | 待办撤销完成会清除对应链接的结清记录并重算账目状态；待办删除解除关联；待办无恢复能力，删除账目时同步取消未完成待办，不再承诺“可撤销期内一并恢复”。 | 若保留恢复待办，需要补充待办软删除/恢复接口及链接恢复规则。 |

## 2. 架构与模块

### 2.1 组件关系

```mermaid
flowchart LR
    subgraph HTTP[HTTP API 层]
        H1[handlers_finance_entries]
        H2[handlers_finance_budget]
        H3[handlers_finance_savings]
        H4[handlers_finance_exchanges]
        H5[handlers_finance_records]
        H6[handlers_finance_stats_calendar]
        H7[handlers_finance_media]
        H8[handlers_search / dashboard / notifications]
    end
    subgraph Domain[internal/finance 领域规则]
        D1[recurring.go / budget.go / savings.go]
        D2[exchange.go / stats.go / festivals.go]
        D3[permissions.go]
    end
    subgraph Store[internal/store]
        S1[finance_*.go]
        S2[audit.go / contacts.go / tasks.go / notifications.go]
    end
    subgraph Infra[基础设施]
        I1[internal/jobs 调度器]
        I2[internal/media 媒体处理]
        I3[internal/holiday 节日换算]
    end
    DB[(SQLite)]
    FS[(媒体文件目录)]

    HTTP --> Domain
    HTTP --> Store
    HTTP --> Infra
    Domain --> Store
    Domain --> I3
    Store --> DB
    Infra --> Store
    HTTP --> I2
    I2 --> FS
    I1 --> Domain
```

### 2.2 新增与改造模块

| 位置 | 职责 |
|---|---|
| `migrations/0004_family_finance.sql` | 建财务全部表、索引、内置归类与预置节日初始化；`users` 加 `finance_view_household`；`contacts` 加 `deleted_at`。 |
| `internal/finance/` | 纯领域规则：周期日期计算、预算计算与节日月份映射、勾清校验与分配、存钱期次/状态计算、统计口径、权限谓词、CSV 列定义。 |
| `internal/jobs/scheduler.go` | 进程内定时器：注册 `finance_recurring`、`finance_savings`、`finance_notifications` 任务；启动立即执行一次；每个 tick 带超时与 panic recover；仅单实例运行。 |
| `internal/media/` | 从 `handlers_media.go` 抽出的共享能力：MIME 检测、HEIC 解码转 JPEG、长边 2000px 压缩、缩略图、存储键、删除清理；待办与财务共用。 |
| `internal/httpapi/handlers_finance_*.go` | 入口校验、参数解析、权限调用、返回 DTO 与错误码；每个文件对应一个子域，路由在 `server.go` 集中注册。 |
| `internal/store/finance_*.go`、`store/audit.go` | SQL 查询与事务；跨表写（账目+标签+存入关联、勾清、预算调整、条目删除）封装为 store 事务方法。 |
| `internal/httpapi/finance_permissions.go` | `canViewHouseholdFinance`、`canReadEntry`、`canEditEntry`、`canDeleteEntry`、`canManageCategory`、`canManageBudget`、`canReadSavingsGoal`、`canSettleExchange`、`canReadRecord`、`canViewAudit` 等统一判定。 |
| `cmd/server/main.go` | 创建并启动 `jobs.Scheduler`；服务关闭时 cancel 并等待当前 tick 退出。 |
| `internal/httpapi/handlers_dashboard.go`、`handlers_search.go`、`handlers_tokens.go`、`openapi.yaml` | 新增 `finance` 卡片摘要、搜索分支、Token scope 目录、接口与模型定义。 |
| `web/src/views/finance/`、`components/finance/`、`api/finance.ts`（会话级共享状态由 `FinanceView` 父组件与页签 props 持有，不单建 service/store，偏差见 04-impl.md） | 记账模块页面、组件与 API。 |
| `web/src/cards/FinanceCard.vue`、`cards/registry.ts`、`router/index.ts`、`components/AppShell.vue`、`components/NotificationPanel.vue`、`views/SettingsView.vue`、`views/FamilyView.vue`、`views/ContactDetailView.vue` | 导航入口、FAB 记一笔、卡片注册、通知跳转、设置与成员/联系人页签集成。 |

### 2.3 运行时与请求链路

- 请求链路：`resolveUser` → `requireAuth`（或 Bearer Token 的 `tokenAllows` 检查）→ handler 权限校验 → 领域规则校验 → store 事务 → 写审计（必要时）→ 原子/幂等响应。
- 异步后的补偿：账目保存事务提交后，再尝试创建 @ 待办与预算通知；待办失败不回滚账目，返回 `todoFailures` 并由详情页“重新生成待办”补偿（DS-11）。
- 后台任务：`jobs.New(st, holidaySvc, logger)` 每 60 秒执行一次；启动时立即跑一次以覆盖停机期间的到期周期、存钱期末判定、预算通知补扫；所有任务必须幂等且单次批量上限明确（见 §9.3）。
- 手工触发：记账首页/明细/周期页等打开时会调用轻量 `ensureDueRecurring` 与 `ensureSavingsPeriods`（仅补当前家庭），与调度器共用唯一约束，避免“等到下一个 tick”才看到到期账目。

## 3. 接口定义

### 3.1 通用约定

- 统一前缀 `/api/v1`，cookie session 与 Bearer Token 均可用；JSON 请求/响应（附件上传为 multipart，CSV 为 `text/csv`）。
- 金额一律整数分（`int64`），日期 `YYYY-MM-DD`（家庭时区 date-only），时间 `HH:mm`（可空），年月 `YYYY-MM`。
- 所有写接口接受 `Idempotency-Key` 请求头；同一用户同一 key 重放返回首次结果（241h 内；复用现有 `idempotency_keys` 表；清理由维护任务负责）。上传接口额外接受表单字段 `clientKey`，同一账目内重试不产生重复附件。
- 分页游标：`cursor`（base64 的 `date|id`）与 `limit`（默认 50，最大 100）；排序默认 `entry_date DESC, id DESC`。
- 错误结构：`{ "error": { "code": "finance_xxx", "message": "中文文案", "field": "可选" } }`；稳定错误码如 `finance_entry_not_found`、`finance_forbidden`、`finance_validation_failed`、`finance_already_settled`、`finance_period_locked`、`finance_quota_exceeded`、`finance_conflict`。
- 所有响应 DTO 都由服务端按权限裁剪：无权用户不会收到金额、备注或附件键；前端隐藏不作为授权手段。

### 3.2 接口清单

| 方法与路径 | 用途 | 权限/说明 |
|---|---|---|
| `GET /api/v1/finance/meta?month=YYYY-MM` | 记账元数据：启用归类、支付方式、币种、当前家庭可用节日/月份、权限与默认偏好；含 `pinnedCategoryIds`（按个人偏好顺序的常用归类 ID，首次默认餐饮/买菜/交通/日用/红包/其他） | 登录可见；分类按权限返回（普通成员可见只读树） |
| `GET /api/v1/finance/entries` | 明细流/搜索式筛选：`book=all|mine|family&domain=&direction=&categoryId=&memberId=&tag=&festival=&from=&to=&keyword=&cursor=&limit=` | 服务端按 `canReadEntry` 过滤；`mine` 仅本人+管理员；`finance_view_household` 可看家庭账本明细但不能看他人个人明细（聚合另见 `/stats`） |
| `POST /api/v1/finance/entries` | 新建账目（家庭/借还/人情往来三类统一入口）；可携带 `savingsAllocations`、`needFamilyTodo`、`todoMembers`、`festivalKey` | 登录成员可建自己的账目；借还/人情自动落家庭账本；返回账目与 `todoFailures` |
| `GET /api/v1/finance/entries/{id}` | 账目详情（含标签、勾清摘要、待办处理清单、附件元数据、存钱关联摘要） | `canReadEntry` |
| `PATCH /api/v1/finance/entries/{id}` | 编辑账目；支持 `updateTemplateAmount`（仅周期自动账目） | `canEditEntry`；管理员不能编辑他人个人账目；只改本人/管理员可编辑的家庭账目 |
| `DELETE /api/v1/finance/entries/{id}` | 删除账目；body `{reasonCode, reasonText}` | 本人或管理员；删除他人个人账目必须填原因并写审计；删除周期自动账目会生成跳过本期记录 |
| `POST /api/v1/finance/entries/{id}/attachments` | 上传图片附件（multipart，`clientKey`） | 上传人可编辑该账目；最多 9 张、单张 10 MiB；先写文件后事务落元数据；容量与类型校验 |
| `GET /api/v1/finance/entries/{id}/attachments` | 附件列表（不含真实路径） | `canReadEntry` |
| `GET /api/v1/finance/attachments/{id}` | 读取原图/缩略图（按权限鉴权，不暴露磁盘路径） | `canReadEntry`；`?download=1` 下载原图 |
| `DELETE /api/v1/finance/attachments/{id}` | 删除单张附件 | 可编辑账目者；文件与元数据清理后再返回成功 |
| `GET /api/v1/finance/categories` | 归类树（含停用状态、常用标记） | 登录可见 |
| `POST /api/v1/finance/categories` | 新增自定义归类 | 管理员、家庭财务查看者；不得新增顶级大类？允许两级，见 §8 |
| `PATCH /api/v1/finance/categories/{id}` | 改名、图标、停用/启用、排序 | 管理员、家庭财务查看者；停用后历史账目仍显示归类名 |
| `DELETE /api/v1/finance/categories/{id}` | 删除自定义归类 | 仅管理员；内置不可删；有引用则拒绝或要求先迁移（下架时拒绝并提示） |
| `PUT /api/v1/finance/category-prefs` | 保存个人常用归类与排序 | 登录成员，仅影响本人 |
| `GET /api/v1/finance/recurring-templates` | 周期模板列表（含本月已入账/待发生/暂停） | 登录成员；个人模板仅本人/管理员，家庭模板全员可读 |
| `POST /api/v1/finance/recurring-templates` | 新建模板 | 成员可建自己创建的模板（家庭模板可由成员建、创建者/管理员改）；管理员可改全部 |
| `PATCH /api/v1/finance/recurring-templates/{id}` | 编辑模板（`scope=future|current_and_future`） | 创建者或管理员；已生成账目不回改 |
| `DELETE /api/v1/finance/recurring-templates/{id}` | 删除模板（保留已生成账目） | 创建者或管理员；写审计 |
| `POST /api/v1/finance/recurring-templates/{id}/skip` | 跳过指定期次 | 创建者或管理员；写入 `finance_recurring_skips` |
| `POST /api/v1/finance/recurring-templates/{id}/pause` / `resume` | 暂停/恢复模板 | 创建者或管理员；恢复时设置 `resume_floor_date` |
| `GET /api/v1/finance/recurring-templates/{id}/occurrences` | 预览起止范围内期次与预计金额 | 可见该模板者 |
| `GET /api/v1/finance/budget?year=YYYY` | 12 个月预算卡、本月详情、基础/节日独立进度、排除归类、可编辑权限 | 全员可查看；`canManageBudget` 决定返回编辑入口 |
| `PUT /api/v1/finance/budget/settings` | 基础预算基准、节日默认金额/开关、排除归类、预算总开关与提醒开关；body 含 `effectiveScope` | 管理员、家庭财务查看者；写审计 |
| `PATCH /api/v1/finance/budget/months/{YYYY-MM}` | 逐月调整：`baseCents`、`festivals:[{key,amountCents,enabled}]`、`scope=month|month_and_future`、`copyPrevious` | 管理员、家庭财务查看者；写审计；过去月禁止改 |
| `GET /api/v1/finance/savings-goals` | 目标列表（自己的 + 可见的全家可见 + 管理员全部） | 按 `canReadSavingsGoal` 裁剪字段 |
| `POST /api/v1/finance/savings-goals` | 新建目标（管理员可为他人创建） | 普通成员只能建自己的 |
| `GET/PATCH/DELETE /api/v1/finance/savings-goals/{id}` | 目标详情/编辑/删除 | 本人或管理员；编辑周期等字段需保持期次一致；删除按 §5 |
| `GET /api/v1/finance/savings-goals/{id}/periods?year=` | 年度期次与达成记录 | 按目标可见性裁剪；他人只返回汇总与状态 |
| `POST /api/v1/finance/savings-goals/{id}/manual-mark` | 手动标记本期已达成/未达成/清除标记 | 归属人、管理员；记录操作者与时间 |
| `GET /api/v1/finance/calendar?month=YYYY-MM` | 日历月视图：每日收支汇总（仅家庭域）、预算行、个人存钱周期标记、筛选参数（`domain` 支持逗号多值、`direction`、`categoryIds` 多值、`memberId`+`memberBy`、`book`、`minAmountCents`/`maxAmountCents`、`keyword`、`includeExchanges`） | 登录；预算行不随筛选改变；`domain` 不含 `family` 时家庭明细与汇总为空；`includeExchanges=1` 时往来仅返回 `domain` 选中的 `loan`/`favor` 子集，不混入家庭明细，且不受家庭专属 `categoryIds`/`festival` 过滤；筛选为单一记账类别/资金方向且归类仅一个时，「在这天记一笔」预填对应类别、方向与归类 |
| `GET /api/v1/finance/calendar/day?date=YYYY-MM-DD` | 某日账目明细（应用同一筛选） | 登录；账目按可见性返回 |
| `GET /api/v1/finance/stats` | 统计工具：卡片、按维度下钻、Top 10、成员贡献、标签视角、环比/同比、CSV 入口标记 | `scope=personal|household`；家庭汇总需 `canViewHouseholdFinance`；`memberId` 明细分只对管理员开放 |
| `GET /api/v1/finance/entries/export.csv` | 导出当前筛选账目 CSV（仅家庭类别；可取消内部转账；默认不含借还/人情） | 按权限过滤；导出写审计；流式 UTF-8 BOM + CRLF |
| `GET /api/v1/finance/savings-goals/{id}/export.csv` | 导出年度达成 CSV | 按目标可见性；他人目标不含存入人与来源收入 |
| `GET /api/v1/finance/exchanges` | 往来台账：未勾清优先、可按对象/方向/日期/状态筛选 | 全员可见；对象类型+ID 过滤 |
| `GET /api/v1/finance/exchange-objects?q=` | 成员+联系人对象选择器（成员在前后联系人，联系人按家庭可见且未删除） | 登录；用于表单 `{type,id}` 提交 |
| `POST /api/v1/finance/exchanges/settle` | 勾清：`{targetEntryId, sourceEntryIds:[], manual:false}` | `canSettleExchange`；事务内校验与写链接；`manual:true` 走 `canManualSettleEntry` 与 `SetManualSettle` 同一约束（仅无链接的借/入目标）；返回目标/来源最新状态 |
| `DELETE /api/v1/finance/exchanges/{targetEntryId}/links` | 清除勾清（可按 `sourceEntryId` 解除单条；手动勾清也可清除） | `canSettleExchange` |
| `GET /api/v1/finance/parties/{type}/{id}/finance` | 成员/联系人详情财务信息页签：四个数字、未勾清优先列表、是否显示页签 | 登录；联系人无关联记录返回 `hasRecords:false`（前端隐藏页签） |
| `GET /api/v1/finance/records`、`POST /api/v1/finance/records`、`GET/PATCH/DELETE /api/v1/finance/records/{id}` | 账务档案 CRUD（类别、名称、内容、备注、可见范围、排序） | 查看：默认仅 admin/finance viewer，`visibility=family` 全员；增改：admin/finance viewer；删除：仅 admin |
| `POST /api/v1/finance/records/{id}/attachments`、`GET /api/v1/finance/record-attachments/{id}`、`DELETE /api/v1/finance/record-attachments/{id}` | 档案附件（最多 3 张） | 按档案可见性与管理权限校验；不暴露磁盘路径 |
| `GET /api/v1/audit-logs` | 管理员查看财务审计（筛选、分页） | 仅管理员；字段脱敏 |
| `PATCH /api/v1/family/members/{id}/finance-permission` | 授予/收回家庭财务查看权限 `{viewHousehold:bool}` | 仅管理员；写审计；返回成员权限 |
| `GET /api/v1/dashboard/cards/finance` | 首页记账卡片摘要 | 复用 dashboard 卡片权限；按当前用户账簿可见性计算 |
| `GET /api/v1/search?q=` | 搜索扩展 `finance` 类型：归类、备注、商家/对方、标签、往来对象、模板名、档案名/内容、金额精确匹配 | 各结果逐项权限过滤，摘要不泄露他人个人账目金额 |
| `POST /api/v1/finance/entries/{id}/todo-links/retry` | 重新生成缺失待办 | 可编辑账目者；幂等 |
| `DELETE /api/v1/finance/entry-todo-links/{id}` | 解除某成员与账目的待办关联 | 记账人/管理员；保留待办但不再回写结账状态 |
| `POST /api/v1/finance/entries/{id}/manual-settle`、`DELETE /api/v1/finance/entries/{id}/manual-settle` | 手动整体结清/撤销手动结清（单边勾清与待办手动整体结清共用） | `canManualSettleEntry`（个人账本仅归属人本人；管理员仅限家庭账本与往来记录；家庭账本创建者；往来对象为本人）；仅未勾清的借/入目标或含待办链接的账目可结清，还记录与无待办账目 422、已有勾清关联 409、不存在 404；写审计（借/入目标 `finance.exchange.settle`/`finance.exchange.clear`，待办账目 `finance.entry.manual_settle`/`_clear`） |

### 3.3 关键请求/响应契约

**创建账目（无敏感字段示例）**

```json
{
  "domain": "family",
  "direction": "expense",
  "bookType": "family",
  "amountCents": 12800,
  "entryDate": "2026-12-18",
  "entryTime": null,
  "categoryId": 12,
  "paymentMethod": "wechat",
  "beneficiaryUserId": 3,
  "merchant": "永辉超市",
  "note": "买菜",
  "tags": ["春节", "年夜饭"],
  "festivalKey": "spring_festival",
  "refundCents": 0,
  "todoMembers": [4],
  "savingsAllocations": []
}
```

响应包含 `entry`、`todoFailures`（每位失败成员的 `memberId`/`message`）、`budgetWarnings`（节日标记失效等），均使用 `Idempotency-Key` 去重。

**勾清**

```json
{ "targetEntryId": 101, "sourceEntryIds": [108, 109], "manual": false }
```

服务端只接受同家庭账本、同往来对象、同立场（借还）、方向为“借/入”的目标与方向为“还”的来源；`manual=true` 时 `sourceEntryIds` 必须为空。返回 `{ "target": {...}, "links": [...], "sourceStates": [...] }`。

**预算月调整**

```json
{
  "baseCents": 600000,
  "festivals": [{"key": "national_day", "amountCents": 300000, "enabled": true}],
  "scope": "month_and_future"
}
```

## 4. 数据模型与存储

### 4.1 约定

- 金额统一 `INTEGER` 分；日期 `TEXT` 仅 `YYYY-MM-DD`；时间戳 `INTEGER` Unix 秒；布尔 `INTEGER 0/1`。
- 所有业务表含 `created_at`/`updated_at`（如适用）；外键 `PRAGMA foreign_keys=ON`；删除优先软删除业务保留对象（归类、联系人），流水账目硬删除但级联清理。
- 单迁移 `migrations/0004_family_finance.sql`，按既有迁移执行器顺序执行；内置归类与预置节日通过 `builtin_key`/`festival_key` 稳定标识，保证改名不影响引用。

### 4.2 表清单与关键字段

| 表 | 关键字段与约束 |
|---|---|
| `users`（ALTER） | 增加 `finance_view_household INTEGER NOT NULL DEFAULT 0`；管理员不依赖该列，`isFinanceViewer` 按 `role='admin' OR finance_view_household=1` 判定。 |
| `contacts`（ALTER） | 增加 `deleted_at INTEGER`；`ListContacts`/`GetContact`/选择器/清理接口过滤已删除；`DeleteContact` 改为置 `deleted_at` 并保留原名。 |
| `finance_categories` | `id, applies_to(expense/income/transfer/favor_in/favor_out), parent_id, builtin_key NULL UNIQUE, name, icon, sort_order, is_builtin, is_disabled, deleted_at, created_by, created_at, updated_at`；只允许两级（父级必须顶级）；内置不可硬删。 |
| `finance_category_prefs` | `user_id, category_id, pinned(0/1), sort_order, PRIMARY KEY(user_id, category_id)`；用于常用归类。 |
| `finance_entries` | `id, book_type(personal/family), owner_user_id NULL, created_by, domain(family/loan/favor), direction(expense/income/transfer/borrow/return/favor_in/favor_return), stance(NULL/receivable/payable), category_id NULL, amount_cents CHECK>0, refund_cents>=0 AND refund_cents<=amount_cents, refund_date, entry_date, entry_time, payment_method, beneficiary_user_id, merchant, note, festival_key, object_type(NULL/user/contact), object_id NULL, favor_reason, manual_settled_at, manual_settled_by, source(manual/recurring), recurring_template_id, recurring_period_key, created_at, updated_at`。CHECK 约束组合合法性（见下）；唯一索引 `(recurring_template_id, recurring_period_key)` WHERE template NOT NULL。 |
| `finance_entry_tags` | `entry_id, tag, PRIMARY KEY(entry_id, tag)`；`INDEX(tag, entry_id)`；标签去空格、最多 5 个由服务端校验。 |
| `finance_entry_todo_links` | `id, entry_id, member_user_id, task_id UNIQUE, settled_by NULL, settled_at NULL, created_at`；`UNIQUE(entry_id, member_user_id)`；`ON DELETE CASCADE` entry/task 由服务清理时触发。 |
| `finance_entry_attachments` | `id, entry_id, client_key, storage_key UNIQUE, original_name, mime_type, size_bytes, created_by, created_at, position`；`UNIQUE(entry_id, client_key)`；`ON DELETE CASCADE`。 |
| `finance_exchange_links` | `id, target_entry_id, source_entry_id, amount_cents>0, created_by, created_at`；`UNIQUE(target_entry_id, source_entry_id)`；`UNIQUE(source_entry_id)`；`INDEX(target_entry_id)`。只记录「还」对「借/入」的核销明细；**手动整体结清不写本表**，使用 `finance_entries.manual_settled_at / manual_settled_by`（偏离说明见 04-impl.md，migration 0005 已删除原 `is_manual` 死列）。状态派生：`manual_settled_at` 非空或 `SUM(amount_cents) >= 目标金额` 为已勾清，`0 < SUM < 目标金额` 为部分勾清；手动结清仅允许两类账目：①往来的借/入目标且尚无核销链接（单边勾清）；②存在 `finance_entry_todo_links` 的账目（待办手动整体结清）；还记录、已有链接的目标、无待办的普通账目在 `SetManualSettle` 事务内拒绝（422/409），更新影响行数=0 返回 404。撤销手动结清清空两列后重算；清除勾清仅在无 `source_entry_id` 时一并清空手动结清标记。审计动作按账目领域统一：借/入目标写 `finance.exchange.settle`/`finance.exchange.clear`（`metadata.manual=true`），待办账目写 `finance.entry.manual_settle`/`finance.entry.manual_settle_clear`。 |
| `finance_recurring_templates` | `id, name, book_type, owner_user_id NULL, created_by, direction, direction 限 expense/income/transfer, category_id, amount_cents, payment_method, beneficiary_user_id, recur_unit(day/week/month/quarter/year/custom), interval_n DEFAULT 1, weekday NULL, day_of_month NULL, month_of_year NULL, start_date, end_type(never/until_date/count), end_date NULL, max_occurrences NULL, auto_post, reminder_offset_days(0/1/3/7), note, status(active/paused), paused_at, resume_floor_date, last_error, last_attempt_at, created_at, updated_at`；`owner_user_id` 为模板归属（个人模板）。 |
| `finance_recurring_skips` | `template_id, period_key, skipped_at, skipped_by, reason(user_delete/manual_skip/pause_catchup) PRIMARY KEY(template_id, period_key)`。 |
| `finance_budget_settings` | 单家庭单行（`id=1`）：`base_budget_cents, enabled, reminders_enabled, updated_by, updated_at`；排除归类另表。 |
| `finance_budget_excluded_categories` | `category_id PRIMARY KEY, created_by, created_at`；首次初始化按内置 `builtin_key` 写入房贷/房租/物业费/保险费/学费。 |
| `finance_budget_festival_settings` | `festival_key PK, enabled, default_amount_cents, updated_by, updated_at`；预置 10 个节日，默认开启春节/中秋/国庆/五一。 |
| `finance_budget_months` | `year, month, base_cents, updated_by, updated_at, PRIMARY KEY(year, month)`；按年物化 12 个月，过去月份只读。 |
| `finance_budget_month_festivals` | `year, month, festival_key, enabled, amount_cents, updated_by, updated_at, PRIMARY KEY(year, month, festival_key)`；保存该月启用/停用节日与金额；无记录视为不启用。 |
| `finance_savings_goals` | `id, owner_user_id, created_by, name, target_cents, cycle(once/weekly/monthly/yearly), per_period_cents, start_date, end_type(target/date/never), end_date, icon, color, visibility(private/family), note, status(active/ended), ended_at, created_at, updated_at`。 |
| `finance_savings_periods` | `id, goal_id, period_key, period_start, period_end, target_cents, status(planned/active/achieved/exceeded/missed), manual_status(NULL/achieved/missed), manual_by, manual_at, finalized_at, grace_until, locked_at, created_at, updated_at`；`UNIQUE(goal_id, period_key)`；`period_key` 采用 `{unit}:{period_start}`（如 `W:2026-12-03`）。 |
| `finance_savings_deposits` | `id, goal_id, period_id NULL, entry_id, depositor_user_id, amount_cents>0, created_at`；`INDEX(entry_id)`、`INDEX(goal_id, period_id)`；不存冗余累计，按需聚合。 |
| `finance_records` | `id, category_key, name, content, note, visibility(finance/family), sort_order, created_by, updated_by, created_at, updated_at`；`INDEX(category_key, sort_order)`；整体最多 200 条由写入事务校验。 |
| `finance_record_attachments` | 结构同 `finance_entry_attachments`，外键 `record_id`；最多 3 张。 |
| `audit_logs` | `id, actor_user_id, action, target_type, target_id, summary, metadata TEXT(JSON), request_id, created_at`；`INDEX(created_at)`, `INDEX(target_type, target_id)`；不存原始敏感内容，仅关键字段/脱敏摘要。 |

**`finance_entries` 组合 CHECK（摘要）**

- `domain='family'` 时 `direction IN ('expense','income','transfer')`、`stance IS NULL`、`object_type IS NULL`、`object_id IS NULL`、`category_id IS NOT NULL`；`favor_reason IS NULL`。
- `domain='loan'` 时 `direction IN ('borrow','return')`、`stance IN ('receivable','payable')`、`category_id IS NULL`、`object_type/object_id` 均非空、`book_type='family'`。
- `domain='favor'` 时 `direction IN ('favor_in','favor_return')`、`stance IS NULL`、`category_id` 非空（红包/礼金树）、`favor_reason` 非空、`object_type/object_id` 非空、`book_type='family'`。
- `book_type='personal'` 时仅允许 `domain='family'`；`festival_key` 仅允许 `domain='family' AND direction='expense' AND book_type='family'`；`owner_user_id` 与 `book_type` 对应。

**关键索引**

- `finance_entries(entry_date, id)`、`(book_type, owner_user_id, entry_date, id)`、`(category_id, entry_date)`、`(domain, direction, entry_date)`、`(festival_key, entry_date)`、`(created_by, entry_date)`、`UNIQUE(recurring_template_id, recurring_period_key) WHERE recurring_template_id IS NOT NULL`。
- `finance_entries(object_type, object_id, entry_date)` 支持财务信息页签与台账筛选。
- `finance_savings_periods(goal_id, period_start)`、`finance_savings_deposits(entry_id)`、`finance_savings_deposits(goal_id, period_id)`。

### 4.3 存储与事务要点

- 账目写入（含标签、存入关联、待办链接）：账目与标签/存入在一个事务；存入关联需校验合计 ≤ 收入净额且目标归属/存入权限合法；任一失败整体回滚。
- 勾清写入：`BEGIN IMMEDIATE` 读取目标与来源剩余，计算核销金额，插入链接；并发后提交者看到 `UNIQUE(source_entry_id)` 或目标余额不足，返回 `409 finance_already_settled`。
- 附件：文件先写入临时名，元数据事务成功后 rename 为正式存储键；失败清理临时文件；删除时先删文件再删元数据，文件清理失败回滚元数据删除并记录日志（不返回成功）。
- 预算月度调整：一个事务内更新 `finance_budget_months`、`finance_budget_month_festivals`、必要时的默认设置，并写审计；过去月份（`< 当前家庭月`）拒绝修改。
- 账目删除：级联附件、存入关联、标签、待办链接；若为周期自动账目，同时插入 `finance_recurring_skips`；与待办的取消调用在同一事务或通过明确的补偿状态完成（见 §6.2）。

## 5. 对象生命周期

| 对象 | 创建 | 编辑 | 删除 | 状态流转 | 关联约束 |
|---|---|---|---|---|---|
| 账目 `finance_entries` | 表单/API 创建；必填项按记账类别校验；初始 `source=manual`；权限为本人可建自己的账本；借还/人情强制家庭账本；写审计（非普通新建可省略但保留日志） | 可改字段按类别/方向；个人账目仅本人（管理员不可编辑）；家庭账目创建者与管理员；改金额需校验存入关联合计；周期自动账目可选“仅改本期/同时改模板金额”；改日期需重算占用节日与预算；不支持改记账类别/对象（对象变更需二次确认与审计，按 PRD） | 硬删除；本人/管理员；删除他人个人账目必填原因；级联清理附件/标签/存入关联/待办链接并取消未完成待办；周期自动账目生成跳过记录；写审计 | 结清状态（仅带待办）：无关联→未结清；全部完成→已结清；部分→已处理 n/m；手动结清覆盖聚合；往来状态：未勾清/部分勾清/已勾清；删除为终态 | 外键：周期模板保留模板记录（账目保留 template_id 可空）；存入关联的源收入被删时事务释放目标；账目上的往来对象不随联系人删除而删，仍可读历史名 |
| 账目附件 | 上传接口；校验 MIME/大小/9 张/家庭容量；记录 `created_by`；`clientKey` 防重 | 不适用（无编辑，仅上传/删除） | 单张删除立即生效；账目删除级联；文件删除失败回滚并报错 | 无状态 | 仅 `canReadEntry` 可读；附件继承账目可见性；待办凭证由任务媒体保存并交叉鉴权 |
| 归类与常用偏好 | 管理员/家庭财务查看者新增；内置种子初始化；两级结构 | 同上；改名保留历史关联；停用后不可选但历史仍展示 | 仅管理员删除自定义且未被引用；内置不可删；或先停用 | 启用↔停用；删除为终态（推荐软删 `deleted_at` 保留历史归属） | 被账目/模板/预算排除/存钱目标引用（存钱目标用内置图标/颜色不引用归类） |
| 周期模板 | 创建者（成员/管理员）；必填账本、方向、归类、金额、周期规则、开始日期、结束条件；初始 active | 创建者/管理员；`future` 只影响未来，`current_and_future` 仅当前未入账时可选；修改周期规则重算下一期；已生成账目不回改 | 删除模板保留已生成账目；写审计；成员停用时自动 pause 并记录 | active↔paused；skip 期次不改模板；达到结束条件后 job 标记 completed 或停止生成（由 `end_type` 计算） | 模板生成的账目唯一键 `(template_id, period_key)`；删除一期自动账目写 skip；暂停恢复不回溯暂停期 |
| 预算设置与月度快照 | 首次访问预算页或迁移初始化：写入 settings 与当年 12 个月快照（按节日所在月生成月份节日行）；`enabled=1` | 基础基准/节日默认金额修改影响当年及以后，过去月行保持不变；逐月调整仅本月或本月及以后；复制上月；排除归类可改；写审计 | 整体关闭预算保留历史行，可重新开启；不物理删除已过去快照 | 预算总开关 enabled/disabled；月卡片：未来/当前/过去（过去锁定最终结果）；节日行 enabled/disabled；关闭节日后已标记账目归基础 | 月快照与 `finance_budget_festival_settings`、`finance_budget_month_festivals` 一致；年份滚动时生成下一年快照 |
| 存钱目标与期次 | 本人或管理员为他人创建；必填金额、周期、开始日期等；初始 active；周期期次在开始日期到达后生成；一次性目标无期次 | 本人/管理员；修改需避免破坏已锁定期次；周期字段修改仅影响未来期次；手动标记本期 achieved/missed/clear；写审计 | 删除由本人/管理员；若有存入关联需先解除或提示；删除后关联释放；不生成负存入 | 目标 active→ended（达成自动或手动）；期次 planned→active→achieved/exceeded/missed，宽限期内可重算，`locked_at` 后不可改；手动标记覆盖自动状态可撤销 | 存入关联只能来自家庭类别收入账目；一笔收入分配合计 ≤ 金额；目标归属人/管理员/存入人可见明细；他人仅汇总 |
| 往来记录与勾清链接 | 往来记录通过账目创建（家庭账本）；`借/入`进入待勾清；`还`仅作为勾清动作来源；勾清创建 link | 记录行编辑按 §8；对象变更二次确认审计；勾清链接不编辑（清除后重建）；清除勾清解除链接并重算剩余 | 删除未勾清记录二次确认；删除已勾清记录只解关联不影响对方（按 PRD §12.9）；手动勾清目标可清除 | 目标：未勾清→部分勾清→已勾清（也可手动勾清/清除回未勾清）；来源还：未关联→已核销（清除回未关联）；无自动删除 | 同一来源唯一链接；目标可多链接；目标/来源必须同对象、同立场（借还）；删除目标或来源时事务清理 link 并重算；并发以先提交为准 |
| 账务档案 | 管理员/家庭财务查看者创建；必填类别/名称/内容/可见范围；初始排序末尾；最多 200 条 | 同上；内容/可见范围/排序可改；可见范围变更即时影响读取投影；写审计 | 仅管理员；二次确认；级联删除附件；写审计 | 无状态；停用类别不删档案（预置类别可改名停用） | 附件最多 3 张；`visibility=finance` 仅 admin/finance viewer；`family` 全员可读；列表 DTO 默认不返回完整内容 |
| 通知与偏好 | 业务事件/任务创建通知；按 `source_type+source_id+user` 幂等规则写入 `inbox_notifications` | 用户 PATCH `/me/preferences` 修改 `notification_prefs.finance`；写回保持其他键 | 通知随源数据删除/失效置 `invalidated_at`；不物理删用户历史 | 未读→已读；失效后不可点开敏感目标 | 生成前读取用户偏好；预算/节日等家庭事件逐活跃成员写；`idempotency_key` 保证同阈值只一次 |
| 待办关联 | 账目保存后为每位选中成员创建 task + link；初始 pending（无 settled） | 重复保存只更新标题/预计时间（PRD §6.4）；不改已结清链接 | 解除单成员关联或账目删除时取消待办/删 link；待办删除时删 link；编辑账目不清空手工结清 | 待办完成→link 写 settled_by/at；撤销完成→清空并重算；手动整体结清设置 entry 手动标记；解除关联不影响其他成员 | 唯一 `(entry_id, member_user_id)`；task 与 link 同事务创建；失败可重试不重复；凭证读取按账目权限校验 |

## 6. 依赖与集成

### 6.1 假期与节日预算（`internal/holiday`）

- 复用 `holiday.Service` 的农历数据/节气计算；新增 `internal/finance/festivals.go` 定义 10 个内置节日（key、名称、类型 lunar/solar/static、默认月份、默认开启），将农历节日换算为家庭时区所在公历月（春节按初一所在月、中秋按八月十五、端午按五月初五、清明按清明当日、其余静态公历）。
- 不落库农历日期；只在生成年度预算快照与“占用节日”候选项时计算。闰月不重复计入（按 §9.3）。

### 6.2 待办集成

- 账目保存：先提交账目与标签/存入关联；随后对每位成员逐人创建 task + link（同一事务内完成 task 与 link）；任何一人失败只记录在响应 `todoFailures`，不阻塞账目保存；重试接口只补缺失 `(entry_id, member_user_id)`。
- 待办完成/撤销完成：在 `handlers_tasks.go` 的完成/撤销事务中，若存在 `finance_entry_todo_links.task_id`，同步写入/清空 `settled_by/settled_at`；账目详情聚合状态。
- 待办删除：事务内删除链接；账目按剩余链接重算状态；不做跨表级联删除账目。
- 账目删除：在同一事务取消未完成关联待办（调用任务取消内部 store 方法，不再删 task 历史？按 PRD“同步取消”，实现为将待办置完成/取消？需明确：PRD 说同步取消，优先采用现有待办删除能力，硬删除待办并清理链接；现有待办无恢复，因此不承诺恢复）。删除后的凭证文件由任务媒体删除流程清理。
- 凭证读取：`handleTaskMediaGet` 前增加检查：若任务存在财务链接，额外要求 `canReadEntry`；账目“结清凭证”区走同一条鉴权路径。
- 任务可见性沿用主 PRD：家庭账本→全家可见；个人账本→创建者与指定成员（链接成员可读账目例外由 `canReadEntry` 显式处理）。

### 6.3 通知与偏好

- 扩展 `user_preferences.notification_prefs` JSON：

```json
{
  "finance": {
    "budget": true,
    "festival": true,
    "recurring": true,
    "savings": true
  }
}
```

- 缺省值全部 true；通知创建前由 `notificationAllowed(userID, category)` 判断；预算/节日/周期自动入账默认发给全部活跃成员；存钱提醒发目标归属人；周期提前提醒发模板创建者。
- `source_type` 新增：`finance_budget`（source_id=0，occurrence_date=YYYY-MM）、`finance_festival`（同前，summary 带节日名）、`finance_recurring`（source_id=entry_id）、`finance_savings`（source_id=goal_id）；原待办通知仍用 `task`（已有跳转）。
- 幂等键示例：`finance:budget:{yyyymm}:{threshold}:u{uid}`、`finance:festival:{year}:{festivalKey}:80:u{uid}`、`finance:recurring:{templateId}:{periodKey}:u{uid}`、`finance:savings:{goalId}:{periodKey}:reminder:u{uid}`；命中 `inbox_notifications.idempotency_key UNIQUE` 即跳过。
- 前端 `NotificationPanel.target` 扩展上述 sourceType 的跳转路由与 query（`month`/`goal`/`open`）；设置页新增通知分组，复用 `PATCH /me/preferences` 原子更新。

### 6.4 媒体（`internal/media`）

- 抽离共享处理：上传临时文件 → 检测 MIME/大小 → 若 HEIC 解码转 JPEG（image/jpeg，质量 85）→ 客户端已缩则再兜底保证长边 ≤2000px → 生成缩略图 → 计算哈希/存储键落盘 → 事务写附件元数据。
- HEIC 支持：新增 Go 侧解码实现（优先纯 Go HEIC 解码库并验证 iOS 样本；若纯 Go 不满足目标格式，则实现可替换的 `TranscodeHEIC` 适配器，部署镜像预装 libheif/heif-convert，并在构建检查中报错而非静默失败）；任务媒体同步升级 MIME 白名单与转码路径，保持 20 张 / 20 MiB 限制。
- 账目附件 9 张 / 10 MiB；档案附件 3 张 / 10 MiB；任务附件沿用 20 张 / 20 MiB；共享 MIME 与鉴权工具，容量按家庭总媒体占用并集统计（`task_media` + `finance_entry_attachments` + `finance_record_attachments`）。
- 读取路由不复用 `/media/{id}` 的待办权限分支：财务附件走 `/finance/attachments/{id}` / `/finance/record-attachments/{id}`，服务端按所属账目/档案可见性判定；支持 `Range`（复用现有媒体响应实现）与下载头。

### 6.5 预算计算与节日失效

- 预算计入流程遵循 PRD §9.6 流程图：仅家庭账本、`domain='family'`、`direction='expense'`、归类不在排除表、按退款净额计入；`festival_key` 非空且该月 `finance_budget_month_festivals` 中对应节日启用时计入节日已花，否则计入基础已花；总已花恒等于两类之和。
- 关闭/改额节日：只改对应月行；已标记账目的归属按 A3 默认归基础并返回 `ignoredFestivalMarks` 计数；重新启用后该月标记恢复计入节日。改账目日期时重校验当月启用节日，失效则按 PRD 清空并提示重选。

### 6.6 搜索、导出、卡片与 OpenAPI

- 搜索：`handleSearch` 增加 `finance` 分支（账目：归类名、备注、商家/对方、标签、对象名、模板名；档案：名称与内容；往来对象名；金额精确匹配解析 `¥?数字` 后按分比较）。返回 `type`/`id`/`title`/`summary`/`date` 并带权限裁剪；受 `tokenAllows("finance","read")` 限制。
- CSV：实现 `internal/finance/csv.go` 统一列序（PRD §16.2）：日期、记账类别、资金方向、大类、子类、金额、账本、支付方式、受益成员、商家/对方、备注、标签、占用节日、来源、记账人；`text/csv; charset=utf-8`、UTF-8 BOM、CRLF；文本以 `= + - @` 开头时加前置单引号防公式注入；导出写审计；财务查看者导出不包含他人个人账目明细。
- 卡片：`web/src/cards/registry.ts` 增加 `finance`（`defaultVisible:false`，支持 standard/tall）；`handlers_dashboard.go` 新增 card handler，按用户可见账簿计算本月支出/收入/结余、预算总进度、最近 3 笔；家庭汇总入口仅管理员/财务查看者可见；卡片失败独立降级。
- OpenAPI：补充 `/finance/*`、`/audit-logs`、成员权限接口、card id `finance`、通知 sourceType 说明与 `finance` Token scope。

### 6.7 联系人、家庭成员与财务页签

- 联系人软删除：`handlers_contacts.go` 删除改为更新 `deleted_at`；`store/contacts.go` 的列表、搜索、清理、关联统计与提及校验排除已删除；清理任务若联系人被财务记录引用则跳过软删除保留行；`GET /contacts/{id}/associations` 可包含财务摘要或由新页签接口提供。
- 对象解析：`finance` 返回 DTO 时批量解析成员/联系人名称与状态（`已停用`/`联系人已删除`）；不在客户端保存姓名副本。
- 家庭成员权限：`PATCH /family/members/{id}/finance-permission` 管理员调用，写入用户列、审计；关闭权限后其访问接口立即被服务端拒绝，已有待办/创建者权限不受影响。
- 页签：成员详情弹窗/面板扩展为“资料 / 财务信息”（复用 `/finance/parties/user/{id}/finance`）；联系人详情页在返回 `hasRecords=true` 时显示页签，无关联记录时前端隐藏页签且不展示空状态。

## 7. 异常、降级、幂等与并发

### 7.1 幂等键矩阵

| 操作 | 幂等键/唯一约束 | 重放行为 |
|---|---|---|
| 创建/编辑/删除账目等写接口 | `Idempotency-Key`（`idempotency_keys` 表，用户+key） | 返回首次响应体与状态码；同一 key 不同请求体返回冲突 |
| 上传附件 | `finance_entry_attachments(entry_id, client_key)`；文件存储键按 clientKey 生成 | 重试返回已存在附件元数据，不重复落文件 |
| 周期入账 | `(recurring_template_id, recurring_period_key)` 唯一部分索引 + `finance_recurring_skips(template_id, period_key)` | 重复 tick/并发请求生成一条或跳过 |
| 存钱期次 | `finance_savings_periods(goal_id, period_key)` | 重复生成跳过 |
| 勾清 | `finance_exchange_links(source_entry_id)` 唯一 + 事务重算目标余额 | 重复提交返回 `409 finance_already_settled` |
| 预算通知/节日通知/存钱提醒 | `inbox_notifications.idempotency_key` 唯一 | 重复事件不再通知 |
| 账目生成待办 | `finance_entry_todo_links(entry_id, member_user_id)` 唯一 + 重试只补缺失 | 不重复建任务 |
| 存入关联 | 事务校验收入可用额；同一收入多目标分配无重复目标行（按分配项唯一 `(entry_id, goal_id, period_id)`） | 重试/编辑同语义更新 |

### 7.2 并发与一致性

- 所有多步写使用 `BEGIN IMMEDIATE` 或 SQLite 单写者事务；开启 `busy_timeout`；预算调整与勾清失败可重试。
- 勾清并发以先提交为准，后提交校验失败返回明确文案“该记录已勾清”；清除勾清后来源可重新关联。
- 存入关联与收入编辑并发：编辑收入金额事务内校验所有 `finance_savings_deposits` 合计，超过新金额则 422 并返回需调整的关联列表；删除收入事务内释放并重算期次状态。
- 附件上传与账目删除并发：元数据插入事务校验账目存在且未删；文件清理失败保留元数据并返回错误。
- 预算过去月只读：事务读取当前家庭日期（时区）并拒绝修改 `< 当前月` 的月快照；管理员改基准仅影响当前及未来未物化年份/当前年当前月及以后。

### 7.3 降级与失败处理

- 调度器 tick 单任务超时 30 秒；panic recover 并记录 `job=...` 日志；单个模板失败写 `last_error`，不影响其他模板；下次 tick 重试；周期页展示“部分期次生成失败，稍后自动重试”。
- 待办服务写失败不阻塞账目保存（PRD §6.2 #6）；媒体文件删除失败不能报成功（PRD §5.6 #11）；SSE/推送不做，通知落在站内收件箱，由前端拉取。
- 读路径降级：卡片/统计单块查询失败返回该块空态与重试，不拖垮整页；搜索财务分支失败不阻塞其他类型结果。
- 时间基准：所有“今天/期末/月底/宽限期”以 `household_settings.timezone`（默认 `Asia/Shanghai`）计算；数据库时间戳仍为 UTC Unix 秒，日期字段为当地日期。
- 超过上限（往来 2,000、档案 200、同时存钱目标 10、家庭媒体 1 GiB）返回稳定错误与引导文案，不静默截断。

## 8. 安全与权限

### 8.1 服务端判定顺序与谓词

每次请求按“认证用户 → 角色/财务权限位 → 账本可见性 → 对象归属 → 操作类型”判定（PRD §3.5）：

- `isFinanceViewer(u) = u.Role == "admin" || u.FinanceViewHousehold`
- `canReadEntry(u,e)`：家庭账本与借还/人情→所有活跃成员可读（个人账本→仅 `owner_user_id` 与管理员，或 `finance_entry_todo_links` 指定成员可读该笔账目）；无权时返回 404/403，不带金额。
- `canEditEntry`：个人账目仅本人；家庭账目创建者与管理员；管理员不可编辑他人个人账目。
- `canDeleteEntry`：本人或管理员；管理员删除他人个人账目必须填原因并写审计。
- `canManageCategory`：管理员或 `finance_view_household`；删除归类仅管理员。
- `canManageBudget`：管理员或 `finance_view_household`；普通成员可看预算进度但不能改。
- `canManageRecurringTemplate`：创建者或管理员（家庭模板其他成员只读；成员停用时其模板自动暂停）。
- `canReadSavingsGoal`：归属人、管理员；其他成员仅 `visibility=family`；`canEdit`: 归属人或管理员；关联收入到目标：本人收入仅能存自己的目标，管理员可用自己账本收入为任意目标存入；普通成员/财务查看者不可为他人目标存入（PRD §10.8）。
- `canSettleExchange`：创建者本人、管理员，或对象为当前家庭成员本人；手写联系人无“本人”。
- `canReadRecord`：`visibility=family` 全员；否则管理员/财务查看者；写仅管理员/财务查看者，删除仅管理员。
- `canViewAudit`：仅管理员。

### 8.2 API Token

- `tokenScopeCatalog` 增加 `"finance": {"read","write","delete"}`；路由使用现有 `tokenAllows` 语义：GET 需 read，POST/PATCH 需 write，DELETE 需 delete。
- Token 身份仍解析为所属用户，最终有效权限 = Token scope ∩ 用户权限位（含管理员身份与 `finance_view_household`）；Token 不能突破个人账本/私密联系人限制。OpenAPI 标注 scope，AI Skill 文档补充财务接口时沿用同一约束。

### 8.3 隐私、敏感信息与输出裁剪

- 个人账本：列表、详情、统计、搜索、导出、日历、通知、卡片全部按 `canReadEntry` 裁剪；管理员可见/可删不得转化为其他成员可见；管理员查看他人个人明细的响应/页面固定显示“你正在查看{成员}的个人账目”标识并写审计（查看本身可留结构化日志，删除必写审计）。
- 存钱目标：他人（含全家可见）只能看到名称、累计存入/目标、进度与本期状态；存入明细与来源收入仅归属人、管理员、存入人本人可见；他人查看 `GET .../savings-goals/{id}` 不返回 `deposits`；年度 CSV 对他人目标不含存入人与来源收入。
- 代存摘要：目标归属人查看他人代存的明细时，来源收入只投影 `entryDate`、分配金额、归类名称、存入人姓名四项，不包含备注、标签、商家、附件、其他账目字段（A6）。
- 账务档案：列表默认不返回明文 `content`（返回是否已填与脱敏占位），点击“显示”调用详情接口获取明文并由前端 30 秒后自动掩码；`visibility=finance` 仅管理员/财务查看者可取详情；审计与日志不记录明文内容；按 PRD 明示不做端到端加密承诺。
- 联系人：选择器/提交/服务端校验均拒绝 `owner_scope != 'household'` 或已删除联系人；联系人是私密的时仅创建者可见；删除后通过软删除保留姓名供历史往来展示，但普通联系人接口不再返回。
- 附件：不放在公开静态目录；URL 不暴露磁盘路径；鉴权读取；待办中来自财务关联的凭证同时校验任务可读与账目可读。

### 8.4 审计清单

- 审计动作：删除账目（含原因）、管理员删除他人个人账目、归类增删改名停用、归类迁移、周期模板删除/暂停/恢复/跳过、预算设置与月度调整、权限授予/收回、CSV 导出、往来对象变更、勾清/清除勾清/手动整体结清、管理员代建目标/代存、账务档案增删改与可见范围变更、审计查看可按需记录。
- 写入：业务事务内写 `audit_logs`（关键字段、变更前后摘要、request_id）；失败则业务回滚；`GET /audit-logs` 仅管理员查询，元数据脱敏。
- 保留：默认 365 天，由维护任务清理或按部署配置。

## 9. 性能与容量

- 数据规模：单家庭账目年量级数千；按年度统计/日历查询应走索引 + 范围条件，目标在普通硬件上单次月历/月度统计 < 150ms，年度统计 < 400ms；不做全表扫描。
- 后台批处理：调度器每 tick 最多处理 200 个待生成模板/目标；周期补记每模板最多最近 12 期（PRD §8.4 #4）；超量留到下轮；通知扫描按当前月 + 存钱待判定期次批量查。
- CSV 流式写入 `http.ResponseWriter`，不组装大字符串；单次导出上限 50,000 行，超出提示按时间范围缩小（产品未承诺无限导出，作为技术保护上限，错误码 `finance_export_too_large`）。
- 媒体容量：家庭总 1 GiB（复用现有配置/容量展示），上传前先按 `MediaTotalBytes` 并集估算，事务插入前复检；文件存储与 SQLite 同持久化卷。
- 归档策略：无无限增长表；`idempotency_keys`、`audit_logs` 定期清理；`inbox_notifications` 沿用既有清理策略；不引入缓存层，前端对只读元数据做会话内缓存。

## 10. 可观测性

- 结构化 `slog` 必带 `household_id`、`user_id`、`request_id`；关键事件：`finance.entry.created/updated/deleted`、`finance.attachment.upload_failed/cleanup_failed`、`finance.exchange.settled/cleared`、`finance.budget.updated/notified`、`finance.savings.period.finalized/grace_recalculated`、`finance.recurring.generated/skipped/error`、`finance.todo.link_failed/retry`、`finance.job.tick/error`、`audit.write_failed`。
- 周期/存钱任务记录 `job`、`template_id`/`goal_id`、`period_key`、`entry_id`、`duration_ms`、`error`；失败写 `last_error` 并在周期页可见。
- 不记录金额以外的敏感备注/档案明文；日志中金额可按需脱敏或在生产级别关闭明细。
- 健康检查：`/readyz` 沿用；调度器运行状态可在 `/healthz` 或内部日志体现；不新增外部监控依赖。

## 11. 实施拆分

开发按以下顺序推进；每个阶段必须可编译、可运行、带最小测试，并遵循 `docs/CodingStandards.md` 与 `docs/DESIGN.md` 的适用部分（Web UI 在实现阶段再过 `impeccable` 检查）：

1. **S0 基础迁移与共享设施**：`0004_family_finance.sql`（含预算内置种子、权限列、联系人软删除）；`internal/media` 抽取与 HEIC 适配；`internal/jobs` 骨架；`audit_logs` 与审计服务；`finance_permissions.go`；Token scope 与 OpenAPI 基础。
2. **S1 账目与归类**：`finance_categories`/`prefs`、`finance_entries`/`tags`、明细流、CRUD、退款、双账本权限、搜索基础、CSV 基础；前端记账表单与明细页、元数据接口。
3. **S2 附件与待办联动**：账目附件上传/读取/HEIC/容量并集、任务媒体兼容；@ 待办创建、结清聚合、撤销完成/删除/手动结清、重新生成；结清凭证访问校验。
4. **S3 周期收支与预算**：周期模板、期次计算、skip/pause、调度器任务与懒触发；预算 settings/月快照/节日换算/排除归类/逐月调整/复制上月；预算通知与偏好。
5. **S4 存钱目标与日历/卡片**：目标、期次、存入关联、宽限期、手动标记、年度视图/导出；财务日历（含预算行与存钱标记）；首页记账卡片与 FAB/导航/路由外壳。
6. **S5 账务档案与往来台账**：档案 CRUD/附件/可见范围/掩码接口；借还与人情往来记录、对象选择器、勾清与清除、成员/联系人财务信息页签；联系人软删除集成。
7. **S6 统计、导出与收尾**：统计工具与下钻、日历筛选、CSV 完整列序与审计、通知面板/设置页偏好与审计入口、成员权限 UI、OpenAPI/主 PRD 同步清单核对、验收回归。

建议每个 S 阶段补充对应 Go 单测（store/domain/权限/任务幂等）与集成测试；前端交互验收覆盖 PRD §19.1–§19.13。

## 11.1 设计条目定义（DS）

| 编号 | 主题 | 对应章节 | 主要落点 |
|---|---|---|---|
| DS-1 | 账目与账本模型 | §5、§4.2 | `finance_entries` 表与 CHECK 组合；`/finance/entries` CRUD；本周起算与金额分整数 |
| DS-2 | 归类树与常用偏好 | §7 | `finance_categories`、`finance_category_prefs`；两级结构、停用、迁移与内置保护 |
| DS-3 | 附件与媒体处理 | §5.6、§6.4 | `internal/media`（HEIC 转码/缩略图）；`finance_entry_attachments`；`/finance/attachments/{id}` |
| DS-4 | 周期收支与调度 | §8 | `finance_recurring_templates/skips`；`internal/jobs` 周期补记；`/finance/recurring-templates*` |
| DS-5 | 预算与节日 | §9 | `finance_budget_*` 表；年度物化、逐月调整、节日失效归属；`/finance/budget*` |
| DS-6 | 存钱目标与期次 | §10 | `finance_savings_goals/periods/deposits`；期次边界、宽限期、手动标记；`/finance/savings-goals*` |
| DS-7 | 账务档案 | §11 | `finance_records`、`finance_record_attachments`；掩码与 reveal 审计；`/finance/records*` |
| DS-8 | 往来与勾清 | §12 | `finance_exchange_links`；`PlanSettlement` 按剩余额度核销；单边勾清走 `manual_settled_*`；`/finance/exchanges*` |
| DS-9 | 统计与财务日历 | §13、§14 | `/finance/stats`、`/finance/calendar`、`/finance/calendar/day`；退款净额与预算行隔离 |
| DS-10 | 幂等与并发 | §7 | `idempotency_keys`（含 `request_hash`）；唯一索引兜底；事务与并发冲突文案 |
| DS-11 | 待办联动 | §6.2 | `finance_entry_todo_links`；完成/撤销钩子、手动结清、删除/解绑、重试补建 |
| DS-12 | 通知与偏好 | §6.3 | `inbox_notifications` 的 `source_type`/`idempotency_key`；`user_preferences.notification_prefs.finance` |
| DS-13 | 权限与 Token scope | §8 | `isFinanceViewer`/`canReadEntry` 等谓词；`/family/members/{id}/finance-permission`；`finance` scope 目录 |
| DS-14 | 搜索、导出与 OpenAPI | §6.6、§16 | `searchFinance`；CSV 列序/BOM/注入防护/5 万行保护；`openapi.yaml` |
| DS-15 | 导航、卡片与入口 | §4 | `web/src/router`、`FinanceView` 页签、FAB 记一笔、首页 `finance` 卡片注册 |
| DS-16 | 迁移、审计与容量 | §17、§6.5 | `audit_logs` 与写入服务；家庭容量并集统计；迁移 0004/0005 |

## 12. 需求映射

| 需求（PRD 章节/验收） | 设计条目 | 验证方式 |
|---|---|---|
| §3 用户、账本与权限；AC §19.1 | DS-13（权限谓词、Token scope）、DS-1 | 单测权限矩阵：每角色×账本×操作；API 越权返回 403/404；管理员查看个人账目提示与审计；Token 越界测试 |
| §4 信息架构与导航；AC §19.1 | DS-15（路由、FinanceView 页签、导航/FAB） | 路由可达性测试；桌面/移动入口回归；成员/联系人页签在有/无记录时显示规则 |
| §5 账目与录入；§5.6 附件；§5.7 校验；AC §19.2、§19.3 | DS-1、DS-3、DS-10 | 表单字段联动与占用节日校验单测/组件测试；金额分整数；HEIC/超限/取消/重试；附件鉴权与容量并集 |
| §6 @ 待办；AC §19.4 | DS-11 | 账目保存失败注入（待办失败不影响账目）；完成/撤销/删除/手动结清/重试幂等；凭证权限 |
| §7 归类管理；AC §19.2 | DS-2 | 两级结构、内置不可删、停用历史显示、财务查看者与管理员权限差异 |
| §8 周期收支；AC §19.5 | DS-4 | 日期容错（29/30/31/闰年 2/29）、幂等、补 12 期、跳过、暂停恢复、失败重试、通知合并 |
| §9 预算与节日；AC §19.6 | DS-5 | 月快照与年度滚动；节日农历月份；关闭/改额/占用失效；独立进度与手动调整；80% 通知幂等 |
| §10 存钱目标；AC §19.7 | DS-6 | 周期边界（首期/月中/未来/跨月/宽限期）；存入合计约束；隐私裁剪；手动标记与锁定 |
| §11 账务档案；AC §19.8 | DS-7 | 200 条上限、3 张附件、掩码/不再明文下发、可见范围、管理员删除 |
| §12 往来与勾清；AC §19.9 | DS-8、DS-12 | 借还四组合、部分勾清、超额还礼、并发勾清、清除、软删除历史姓名、私密联系人拒绝、联系人无记录隐藏页签 |
| §13 统计与工具；§14 日历；AC §19.10 | DS-9、DS-14 | 口径（退款净额、内部转账排除、借还默认排除/可开启）；三级下钻；筛选与预算行隔离；空结果清除 |
| §15 首页卡片、通知、入口；AC §19.11 | DS-15、DS-12 | 卡片默认关闭/尺寸/权限/失败降级；通知偏好、幂等、跳转；FAB 记一笔 |
| §16 搜索、导出、API；AC §19.12 | DS-14、DS-13 | 搜索金额精确/权限过滤；CSV 列序/BOM/注入防护/范围；Token scope；幂等键 |
| §17 数据规则与索引；§20 交付 | DS-1～DS-16 | 迁移前向、外键级联/清理、时间时区、上限与错误码；阶段验收清单 |
| §19.13 综合验收 | DS-1～DS-16 | 端到端回归 + 无障碍/移动检查 + 关键路径故障注入 |

## 13. 风险与未决问题

| 风险/问题 | 影响 | 应对 |
|---|---|---|
| 产品前提 A1–A7 未在 PRD 定稿 | 实现方向可能返工 | G1 由领域专家逐条确认；本方案按默认实现，表中列出变更影响面 |
| HEIC 纯 Go 解码兼容性 | 部分 iPhone HEIC 变体解码失败或依赖镜像体积增大 | S0 先做样本冒烟；`internal/media` 保持适配器接口，失败时切换 libheif CLI；构建/启动检查依赖 |
| 进程内调度器单实例假设 | 多实例会重复执行或漏执行 | 部署文档延续单实例约束；任务全部幂等；若未来横向扩展需增加分布式 leader/锁（本次不做） |
| 联系人软删除对既有模块的影响 | 提及、关联统计、清理接口可能出现已删除联系人 | S0 统一 store 查询过滤 `deleted_at`；补回归测试；清理接口跳过被财务引用的联系人 |
| 管理员查看/删除个人账目与主 PRD 隐私规则 | 文档冲突被实现成隐式越权 | 将主 PRD §4.2 例外写入权限矩阵与 §19 验收；所有读路径集中 helper；删除必审计 |
| 预算快照年度物化时机 | 跨年首次请求若未物化会显示未配置 | 调度器每年 1 月 1 日及首次访问时 `ensureBudgetYear(year)`；单元测试覆盖跨年 |
| 通知数量与偏好变更 | 家庭级事件逐人写入可能刷屏 | 按幂等键 + 同模板合并（PRD §8.4 #9）；设置页可逐类关闭；批次上限 |
| 统计/导出数据增长 | 大量账目时聚合/CSV 变慢 | 复合索引、流式导出、50,000 行保护上限；必要时后续加月度汇总表 |
| 主 PRD 同步未完成 | 开发对隐私与导航存在两套说法 | 把主 PRD §2.3/§4.2/§5/§7/§11/§15/§16 同步列为交付前置检查项，由产品确认后合并 |

## 14. 领域专家确认（G1）

- 结论：通过（A1–A7 已获领域专家逐条确认，见下）
- 轮次：第 1 轮
- 确认方式：2026-12-18 用户在本会话确认（在 `artifacts/20261218-finance-prd/02-tech-design.md` §14 对 A1–A7 逐条批注 `Ans：Yes.`），确认人：领域专家（用户）
- 口径确认结果（逐条对照见 `04-impl.md`「G1 口径对照」）：
  1. A1 联系人可见性：往来对象只允许家庭可见且未删除的联系人（私密联系人拒绝）。 Ans：Yes.
  2. A2 勾清规则：一条还只核销一条目标、允许部分核销并按剩余额度封顶；单边勾清用 `manual_settled_at/by` 记录。 Ans：Yes.
  3. A3 节日失效归属：节日当月停用/删除后已标记账目归基础并返回 `ignoredFestivalMarks`。 Ans：Yes.
  4. A4 存钱周期边界：期次键 `W:/M:/Y:` + 周期起始日；首期从开始日期对齐；宽限期内可重算。 Ans：Yes.
  5. A5 通知收件人：家庭级事件逐活跃成员写入并读取个人偏好开关。 Ans：Yes.
  6. A6 管理员个人账目例外：管理员可查看/删除他人个人账目，删除必填原因并写审计；目标归属人只看到来源收入摘要四字段。 Ans：Yes.
  7. A7 待办删除不恢复：待办删除只解除关联，不提供恢复；账目删除时取消未完成待办。 Ans：Yes.
  8. 命名/拆分差异（`users.finance_view_household`、`finance_budget_month_festivals`、`finance_exchange_links`）按本方案实施。 Ans：Yes.
- 遗留事项（不阻塞 G1）：
  1. 主 PRD 隐私规则与导航/通知设置的同步修订责任人与时点仍待产品侧确定。
- 阻塞项：无。
