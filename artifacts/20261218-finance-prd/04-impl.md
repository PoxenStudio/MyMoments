# 家庭记账模块实现说明（04-impl）

- 角色：anythings-dev 开发工程师
- 依据方案：`docs/design/10-family-finance.md`（与 `02-tech-design.md` 一致）、PRD `docs/prd/PRD-家庭记账.md` v0.14
- 实施方式：按 S0→S6 分阶段落地，每阶段保持 `go build ./...` 与前端 `typecheck` 可验证

## 阶段完成情况

### S0 基础与迁移
- 新增迁移 `migrations/0004_family_finance.sql`：财务全部表、内置收支归类种子、预算排除归类、10 个节日定义、`finance_record_categories`（11 个预置类别）与 `finance_budget_settings.favor_in_stats`。
- `internal/model/finance.go` 类型补齐（分类颜色、长辈/待办字段、父归类、预算 `FavorInStats` 等）。
- 新增领域包 `internal/finance`：常量/金额格式化/标签/组合校验、节日、周期期次、存钱期次与宽限期、往来勾清计划。
- 新增 `internal/media`（魔数识别、HEIC/HEIF 检测与转码、缩略图）与 `internal/jobs` 调度器；`cmd/server/main.go` 注册周期补记、存钱结算、预算/节日通知 3 个任务。
- 审计基础设施 `internal/store/audit.go`；Token 权限目录与 `searchTokenModules` 增加 `finance`。

### S1 账目与归类
- store：账目 CRUD、游标分页与筛选（账本/类别/方向/成员/标签/支付方式/金额/对象/节日/关键字）、标签汇总、已存金额校验、删除级联清理待办与附件、周期来源删除写 `finance_recurring_skips('user_delete')`。
- 归类树与偏好、删除迁移（`migrateTo`）、内置保护；分类方向/停用校验；收支组合校验。
- HTTP：`/finance/meta`、`/finance/entries` CRUD、`/finance/entries/export.csv`、分类与偏好接口；统一幂等包装 `writeIdempotent`（`Idempotency-Key` 241h 重放）。
- 前端：`web/src/api/finance.ts`、`FinanceView.vue` 明细标签页、`FinanceEntryDialog.vue`（记一笔/编辑）。

### S2 附件与待办联动
- 账目附件上传（≤10 MiB、≤9 张、HEIC 转 JPEG、`clientKey` 幂等）、缩略图/下载、删除先删文件。
- 待办创建（最多 3 人、同事务写任务与链接）、失败明细返回、详情页补建/解除关联、任务完成/撤销钩子同步 `settled_by/settled_at`、手动整体结清/撤销。
- 容量统计改为 `task_media + finance_entry_attachments + finance_record_attachments` 并集。

### S3 周期收支与预算
- 周期模板 CRUD、occurrences、skip、pause/resume（停用成员自动暂停）；每日补记上限近 12 期，更早写 `pause_catchup`；`autoPost=false` 当日提醒、提前提醒。
- 预算设置（基准/节日默认/排除归类/`favorInStats`/开关）、年度 12 月物化、月度预算编辑（过去月锁定、`scope=month|month_and_future`、复制上月）、退款按退款日抵减、未启用节日标记计入基础并提示。
- 通知偏好解析 `user_preferences.notification_prefs.finance.{budget,festival,recurring,savings}`（缺省 true），通知幂等写入。

### S4 存钱目标与日历/卡片
- 存钱目标 CRUD/归档（软归档保留历史期次与存入）、手动/周期标记达成/未达成、期限与宽限期状态计算、存入关联（收入账目分配，合计≤净收入）、期次与年度汇总、年度 CSV；管理员代建审计、他人代存仅返回四字段。
- 日历接口（月汇总、退款抵减、预算进度、节日/存钱标记、可选往来）与单日接口。
- 仪表盘卡片与注册、路由 `/finance`、导航与 FAB、`FinanceCard.vue`。

### S5 账务档案与往来台账
- 档案类别列表/更新、档案 CRUD（上限 200）、附件上传/读取/删除（最多 3 张）、列表与搜索内容掩码（`****`+末 4 位），详情 `?reveal=1` 返回明文并记录审计。
- 借还/人情记录与勾清：同对象同立场、一还只核销一目标、按剩余上限核销并返回 warning、审计 `finance.exchange.settle/clear`、单边勾清、往来汇总与成员/联系人筛选、CSV 导出、对象选择器（同名联系人提示）。
- 联系人软删除（列表/详情过滤 `deleted_at IS NULL`）；成员停用暂停周期模板；管理员删除他人个人账目需原因。
- 前端：往来台账与勾清弹窗、档案列表/显示/新增/编辑/图片、成员与联系人财务页签接口。

### S6 统计/搜索/设置/联调收尾
- 统计接口：范围（个人/家庭汇总）、日期、方向、维度（分类含父级 children/成员/账本/支付/标签/商家/类别）、趋势（日/周/月/季/年 + 环比/同比）、Top10、成员贡献、标签、固定支出占比；前端统计页。
- 搜索接入财务：账目/档案（摘要掩码）/周期/成员/联系人/标签；`SearchDialog` 新增类型与跳转；通知面板新增财务来源跳转。
- 前端 `FinanceView.vue` 全部 8 个标签页（明细/日历/统计/预算/周期/存钱/往来/档案）与 `FinanceEntryDialog.vue`、`FinanceCard.vue`、类型与 lint 通过。
- `internal/httpapi/openapi.yaml` 增补核心财务路径、财务 tag、`FinanceEntryInput/FinanceEntry` schema 及搜索类型枚举。
- 新增测试：`internal/finance/finance_test.go`（组合/标签/格式/周期/存钱状态/勾清计划/Festivals）、`internal/httpapi/finance_test.go`（权限、个人/家庭账目、借还与勾清、档案掩码与显示、存钱存入、预算年度与修改）。

## G2 实现评审修复记录（第 1 轮）

依据 `03-arch-review.md` 的 G2 阻塞项逐条修复；修复后仍以上述 S0–S6 结构交付，新增/调整如下。

| 编号 | 结论 | 变更要点 | 代码位置 |
|---|---|---|---|
| R-1 | 已修复 | 新增共享财务页签组件：四数字（待收回/待归还/待还人情/已勾清）、未勾清优先列表、全部/借还/人情筛选、勾清/单边勾清/清除勾清、空状态与「记一笔往来」（对象预填锁定）。成员详情弹窗新增「资料 / 财务信息」页签；联系人详情在 `hasRecords=true` 时显示页签。 | `web/src/components/finance/FinancePartyPanel.vue`；`web/src/views/FamilyView.vue`；`web/src/views/ContactDetailView.vue`；`web/src/components/business/FinanceEntryDialog.vue`（`presetDomain/presetObject` 与对象锁定） |
| R-2 | 已修复 | 设置页新增「记账」分区：记账通知偏好四类开关（读写 `notification_prefs.finance`）、成员财务授权、账务档案类别改名/停用、最近审计日志（管理员）。 | `web/src/components/business/FinanceSettingsPanel.vue`；`web/src/views/SettingsView.vue` |
| R-3 | 已修复 | `window.confirm/prompt` 全部移除：周期删除、存钱目标删除、存入关联删除、档案删除/图片删除、待办解绑、账目图片删除、单边勾清、清除勾清改 `AppConfirmDialog`；删除他人个人账目改为专用对话框内必填原因。 | `web/src/views/finance/*.vue`；`web/src/views/FinanceView.vue`；`web/src/components/finance/FinancePartyPanel.vue` |
| R-4 | 已修复 | CSV 文本列统一 `sanitizeCSVValue`（`= + - @ \t \r` 前置单引号），账目、往来台账、存钱年度三处导出均处理。 | `internal/httpapi/handlers_finance_common.go`；`handlers_finance_more.go`；`handlers_finance_exchanges.go`；`handlers_finance_savings.go` |
| R-5 | 已修复 | 导出改为探测 `limit+1`，超 5 万条返回 `finance_export_too_large`（422）并提示缩小范围；前端改 `fetch` 下载并在错误时 toast 文案。 | `internal/httpapi/handlers_finance_more.go`；`web/src/api/finance.ts`（`downloadCsvFile`）；`web/src/views/finance/FinanceLedgerTab.vue`；`FinanceExchangesTab.vue`；`FinanceSavingsTab.vue` |
| R-6 | 已修复 | CSV 列序改为 PRD §16.2：日期、记账类别、资金方向、大类、子类、金额、账本、支付方式、受益成员、商家/对方、备注、标签、占用节日、来源、记账人；大类/子类分列，金额纯数字两位小数。新增列序与注入防护测试。 | `internal/httpapi/handlers_finance_more.go`；`internal/httpapi/finance_export_test.go` |
| R-7 | 已修复 | `FinanceView.vue` 拆分：`views/finance/` 下 8 个页签组件 + `shared.ts` + `finance.css`；父组件只保留头部、页签、账目详情与记一笔弹窗、跨页签刷新。行数：`FinanceView.vue` 约 380 行。 | `web/src/views/FinanceView.vue`；`web/src/views/finance/*` |
| R-8 | 已修复（选方案②） | 单边勾清沿用 `finance_entries.manual_settled_at/by` 语义；migration 0005 删除 `finance_exchange_links.is_manual` 死列，相关读写与审计元数据同步清理；状态派生与清除路径写回 02/design。 | `migrations/0005_finance_manual_settle.sql`；`internal/store/finance_entries.go`；`internal/store/finance_exchanges.go`；`artifacts/.../02-tech-design.md:248`；`docs/design/10-family-finance.md:248` |
| R-9 | 已修复 | `idempotency_keys` 增加 `request_hash`；写请求先 `stashRequestBody` 暂存并哈希，同 key 不同请求体返回 409 `finance_idempotency_conflict`；同请求体重放首次响应。新增测试。 | `migrations/0005_finance_manual_settle.sql`；`internal/httpapi/handlers_finance_common.go`；`handlers_finance_entries.go`；`handlers_finance_savings.go`；`handlers_finance_templates.go`；`finance_export_test.go` |
| R-10 | 已修复 | `/finance/meta` 增加懒触发：30 秒节流执行 `EnsureDueRecurring` 与 `EnsureDueSavings`，失败仅告警日志。 | `internal/httpapi/handlers_finance_entries.go` |
| R-11 | 已关闭（2026-12-18） | 02/design 的 G1 段已由领域专家在本次会话逐条确认 A1–A7（`Ans：Yes.`），结论更新为「通过」并记录确认方式/确认人；实现与「G1 口径对照」一致。 | `artifacts/.../02-tech-design.md` §14；`docs/design/10-family-finance.md` §14；本文「G1 口径对照」 |
| R-12 | 已修复 | 02/design 新增「§11.1 设计条目定义（DS）」，给出 DS-1～DS-16 的主题、章节与代码落点，映射表编号不再悬空。 | `artifacts/.../02-tech-design.md` §11.1；`docs/design/10-family-finance.md` §11.1 |

### G1 口径对照（A1–A7）

| 口径 | 实现落点 |
|---|---|
| A1 只允许家庭可见且未删除的联系人 | `store.ValidateExchangeObject` 过滤 `owner_scope='private'` 与 `deleted_at` |
| A2 一条还只核销一条目标、按剩余封顶 | `finance.PlanSettlement` + `finance_exchange_links.UNIQUE(source_entry_id)` |
| A3 节日停用/删除后归基础并提示 | `ignoredFestivalMarks` 计数与预算页提示 |
| A4 存钱期次键与边界 | `finance.SavingsPeriodKey`（`W:/M:/Y:`）、宽限期状态计算 |
| A5 家庭级通知逐成员并读偏好 | `user_preferences.notification_prefs.finance` + `inbox_notifications.idempotency_key` |
| A6 管理员个人账目例外与来源摘要 | `canReadEntry/canDeleteEntry` + 代存只返回四字段 |
| A7 待办删除不恢复 | 待办删除仅删 link；账目删除取消未完成待办，无恢复接口 |

## 验证结果
- 后端：`go build ./...` 通过；`go test ./...` 全部通过（含既有测试与新增测试，httpapi 约 7.6s）。
- 第 1 轮新增测试：`TestFinanceEntriesExportCSVColumnsAndInjection`（列序、公式注入、纯数字金额）、`TestFinanceIdempotencyKeyRejectsDifferentBody`（同 key 异体 409、同体重放）。
- 第 2 轮新增测试：`TestFinancePartySummaryContactPrivacy`（他人/管理员读私密联系人财务页签 404、创建者 200）、`TestFinanceManualSettleConstraints`（还记录/无待办 422、已有链接 409、对象成员可手动结清、统一审计动作）、`TestFinanceEntriesExportTooLarge`（50001 条探测返回 422 `finance_export_too_large`）。
- 前端：`npm run typecheck` 通过；改动文件 `eslint` 无 error/warning；`npm run build` 成功（产出 `FinanceView` 分包）。
- OpenAPI：YAML 解析通过（69 个 paths，本轮未新增路径）。
- UI 检查：新增页面/组件样式统一使用现有设计令牌（`--at-bg-surface/--at-bg-canvas-soft/--at-color-primary/--at-color-muted/--at-color-ink/--at-color-danger/--at-color-success/--at-text-*`），保留深浅主题适配；`AppConfirmDialog` 与 `AppTabs` 复用既有交互组件。impeccable 走查已于 G2 第 2 轮修复中执行，结论见下文。

## G2 实现评审修复记录（第 2 轮）

依据 `03-arch-review.md` G2 第 2 轮阻塞项与非阻塞建议逐条修复。

| 编号 | 结论 | 变更要点 | 代码位置 |
|---|---|---|---|
| R-13 | 已修复 | `handleFinancePartySummary`（contact 分支）与 `handleContactFinanceTab` 读取联系人后校验 `canReadContact`，不可读统一返回 404（与联系人详情一致，管理员亦不例外）；创建者本人仍可读取。新增 `TestFinancePartySummaryContactPrivacy`。 | `internal/httpapi/handlers_finance_more.go`；`internal/httpapi/handlers_finance_exchanges.go`；`internal/httpapi/finance_test.go` |
| R-14 | 已修复 | 移除包级可变全局 `financeLazyTick`，改为 `Server.financeLazy` 字段（`financeLazyThrottle` 显式结构体，`allow(now, interval)` 持锁节流），由装配处随 Server 构造，无包级可变状态。 | `internal/httpapi/handlers_finance_entries.go`；`internal/httpapi/server.go` |
| R-15 | 已修复（方案 A：共用字段+约束） | `SetManualSettle` 事务内加载账目并校验：还记录（`loan:return`/`favor:favor_return`）拒绝 422；非往来账目需存在待办链接否则 422；借/入目标已存在勾清链接拒绝 409；UPDATE 影响行数=0 返回 `ErrNotFound`。权限统一为 `canManualSettleEntry`（管理员、个人账本归属人、家庭记账人、往来对象为本人），账目详情与往来页单边勾清两个入口共用；审计动作按账目领域统一：借/入目标写 `finance.exchange.settle`/`finance.exchange.clear`（`metadata.manual=true`），含待办账目写 `finance.entry.manual_settle`/`finance.entry.manual_settle_clear`。已回写 02/design §3.2 与 §4.2。新增 `TestFinanceManualSettleConstraints`。 | `internal/store/finance_todo.go`；`internal/httpapi/finance_permissions.go`；`internal/httpapi/handlers_finance_common.go`；`internal/httpapi/handlers_finance_entries.go`；`internal/httpapi/handlers_finance_more.go`；`artifacts/.../02-tech-design.md`；`docs/design/10-family-finance.md` |
| R-16 | 已修复 | 执行 impeccable 走查并修复问题，清单与结论见下文「Impeccable 走查结论（R-16）」。 | `web/src/components/finance/FinancePartyPanel.vue`；`web/src/components/business/FinanceSettingsPanel.vue`；`web/src/views/FinanceView.vue`；`web/src/views/finance/*` |
| S-5 | 已修复 | 02/design §2.2 文件清单改为实际实现 `api/finance.ts` + `FinanceView` 父组件共享状态，不单建 service/store；本文「偏差与说明」补记。 | `artifacts/.../02-tech-design.md`；`docs/design/10-family-finance.md`；本文 |
| S-6 | 已修复 | 新增 `TestFinanceEntriesExportTooLarge`：以递归 CTE 灌入 50001 条账目，导出探测 `limit+1` 返回 422 `finance_export_too_large`。同时修复 `store.loadEntryExtras` 按 500 条分批查询，避免超过 SQLite 32766 变量上限导致导出探测在 5 万条边界返回 500。 | `internal/httpapi/finance_export_test.go`；`internal/store/finance_entries.go` |
| S-7 | 已修复 | 随 R-15 按账目领域统一审计动作：`manual-settle` 与往来单边勾清对借/入目标均写 `finance.exchange.settle` / `finance.exchange.clear`，设置页审计按 action 筛选不再分散。 | `internal/store/finance_todo.go` |

### Impeccable 走查结论（R-16）

- 走查方式：按 `impeccable` skill 加载上下文（项目无 `PRODUCT.md`，采用仓库 `docs/DESIGN.md` 与既有 `--at-*` 设计令牌；未执行 init 以免阻塞）并运行 `impeccable detect` 源码扫描（15 个 .vue/.css/.ts 文件，正则规则 0 发现）；随后按 a11y / 性能 / 主题 / 响应式 / 实现完整性五个维度逐文件走查。限制：未启动 dev server 与种子数据，元素级渲染扫描（tiny-text/low-contrast）与截图对比未执行，已列为后续手工验证项。
- 发现与修复：

| 级别 | 维度 | 问题 | 修复 |
|---|---|---|---|
| P1 | A11y | 账目详情与档案卡片的图片上传使用 `hidden` 的 `input[type=file]` 包裹在 label 中，键盘无法聚焦/触发上传 | 在 `FinanceView.vue`、`FinanceRecordsTab.vue` 改用全局 `.at-sr-only` 保留可聚焦，`finance.css` 为 `.fin-link` 增加 `:focus-within` 可见焦点环 |
| P1 | A11y / ARIA | 成员/联系人财务页签筛选使用 `role="tablist"` 但子按钮无 tab 角色与 `aria-selected`；日历容器 `role="grid"` 子元素不是 row/gridcell | 统一改为 `role="group"` + `aria-pressed`；预算月份与日历日期按钮补 `aria-pressed`；存钱圆点补 `role="img"` + `aria-label` |
| P2 | A11y | 明细/档案搜索框仅靠 placeholder 提示，无无障碍名称；预算节日金额输入 aria-label 重复 | 补 `aria-label`；节日输入改为 `{节日名} 默认金额/预算金额` |
| P2 | Responsive / A11y | 小型文本按钮触控目标偏小（`.party__seg button`、`.party__link`、`.fin-link-btn`、`.fin-check`）；窄屏下往来行、设置行、节日行不换行 | 提升最小高度至 28–32px，允许换行；`FinancePartyPanel.vue` 增加 640px 媒体查询，`.fin-fest-row` 允许换行 |
| P2 | Theming / 对比度 | 日历跨月单元用 `opacity:.45` 降低文字对比度；移动端单元格 10px、`.fin-tag` 11px 低于字号令牌；段控件阴影硬编码 | 跨月单元改为 `canvas-soft` 背景 + 弱化文字色；字号统一 `--at-text-micro`；阴影改 `--at-shadow-xs` |
| P2 | UX | 设置页档案类别名称清空后静默失败，输入框留空 | 提示「类别名称不能为空」并重新加载恢复原名 |
| P3 | A11y / 布局 | 小屏日历金额可能撑破单元格 | 金额文本单行省略 |
| P3 | 实现完整性 | 全量扫描结论 | 无硬编码颜色（全部 `--at-*` 令牌）、无 `div`/`span` 点击处理（均为 button/AppButton）、图片 `loading="lazy"`、无新增依赖、空状态/加载态齐全 |

- 走查结论：通过（上述问题已全部修复；修复后 `npm run typecheck`、改动文件 `eslint`、`npm run build` 均通过，`impeccable detect` 无发现；渲染态元素级扫描待有运行环境时补做）。

## G2 第 3 轮复核修复记录（R-17）

| 编号 | 结论 | 变更要点 | 代码位置 |
|---|---|---|---|
| R-17 | 已修复 | `canManualSettleEntry` 个人账本判定前置：个人账本仅 `OwnerUserID` 本人可手动结清/撤销，管理员权限仅限家庭账本与往来记录；往来别名 `manual:true` 入口补 `canReadEntry` 校验，不可读统一 404（与账目详情一致，管理员可读他人个人账目但仍被权限谓词拒绝为 403）；`FinanceView` 对非本人个人账目隐藏手动结清/撤销按钮；02/design §3.2 权限描述同步；`TestFinanceManualSettleConstraints` 新增管理员对他人含待办个人账目的 POST、DELETE 与往来别名入口均 403，本人 POST/DELETE 均 200 的断言。 | `internal/httpapi/finance_permissions.go`；`internal/httpapi/handlers_finance_more.go`；`web/src/views/FinanceView.vue`；`artifacts/20261218-finance-prd/02-tech-design.md`；`docs/design/10-family-finance.md`；`internal/httpapi/finance_test.go` |

修复后验证：`gofmt -l internal` 无输出；`go build ./...` 通过；`go test ./...` 全部通过（`TestFinanceManualSettleConstraints` 0.49s 通过）；前端 `npm run typecheck`、`npx eslint src/views/FinanceView.vue`、`npm run build` 均通过。

## 实施范围
- 后端：迁移 0004/0005、`internal/model/finance.go`、`internal/finance`、`internal/media`、`internal/jobs`、`internal/store/finance_*.go`、`internal/httpapi/handlers_finance_*.go`、`routes_finance.go`、`openapi.yaml`。
- 前端：`web/src/api/finance.ts`、`views/FinanceView.vue` 与 `views/finance/*`、`components/business/FinanceEntryDialog.vue`、`FinanceSettingsPanel.vue`、`components/finance/FinancePartyPanel.vue`、`FamilyView.vue`、`ContactDetailView.vue`、`SettingsView.vue`、首页卡片与路由导航。
- 不在范围：主 PRD/通讯录章节的产品文案修订；旧数据回填。

## 变更清单
- 迁移：`migrations/0004_family_finance.sql`（财务全部表与种子）、`migrations/0005_finance_manual_settle.sql`（删除 `is_manual`、增加 `request_hash`）。
- 后端新增：`internal/finance/*`、`internal/media/*`、`internal/jobs/*`、`internal/store/audit.go`、`internal/store/finance_*.go`、`internal/httpapi/handlers_finance_*.go`、`routes_finance.go`、`finance_test.go`、`finance_export_test.go`。
- 后端修改：`cmd/server/main.go`（注册调度任务）、`internal/store/media.go`（容量并集）、`internal/store/contacts.go`（软删除）、`internal/httpapi/handlers_tokens.go`（finance scope）、`handlers_family.go`（财务授权）、`permissions.go`（财务谓词）、`internal/httpapi/permissions.go` 未改动（隐私校验复用 `canReadContact`）、`internal/store/finance_entries.go`（`loadEntryExtras` 分批）、`internal/store/finance_todo.go`（`SetManualSettle` 约束与统一审计）、`internal/httpapi/handlers_finance_*.go`（R-13/R-14/R-15 修复）。
- 前端新增：`views/finance/` 8 个页签组件 + `shared.ts` + `finance.css`、`components/business/FinanceSettingsPanel.vue`、`components/finance/FinancePartyPanel.vue`、`FinanceCard.vue`。
- 前端修改：`api/finance.ts`、`views/FinanceView.vue`、`FinanceEntryDialog.vue`、`FamilyView.vue`、`ContactDetailView.vue`、`SettingsView.vue`、`router/index.ts`、`components/AppShell.vue`、`cards/registry.ts`、`SearchDialog.vue`、`NotificationPanel.vue`、`types.ts`。
- 文档：`docs/design/10-family-finance.md`、`artifacts/20261218-finance-prd/02-tech-design.md`（含 DS 定义与 G1 口径）。

## 需求映射（PRD 章节 → 实现）
| PRD 章节 | 实现落点 |
|---|---|
| §6 账目与账本 | `/finance/entries` CRUD、`FinanceEntryDialog`、`FinanceLedgerTab` |
| §7 归类 | `/finance/categories*`、归类树与偏好、明细筛选 |
| §8 周期收支 | `/finance/recurring-templates*`、`jobs` 补记、`FinanceRecurringTab` |
| §9 预算与节日 | `/finance/budget*`、`FinanceBudgetTab` |
| §10 存钱目标 | `/finance/savings-goals*`、`FinanceSavingsTab` |
| §11 账务档案 | `/finance/records*`、`FinanceRecordsTab` |
| §12 往来与勾清 | `/finance/exchanges*`、`FinanceExchangesTab`、`FinancePartyPanel` |
| §13 统计 | `/finance/stats`、`FinanceStatsTab` |
| §14 财务日历 | `/finance/calendar*`、`FinanceCalendarTab` |
| §15 搜索/通知/卡片/导航 | `searchFinance`、通知 `sourceType=finance`、`FinanceCard`、路由与 FAB |
| §16 CSV 导出 | `/finance/entries/export.csv`、`/finance/exchanges/export.csv`、`/finance/savings-goals/{id}/export.csv` |
| §17 数据与审计 | 迁移 0004/0005、`audit_logs`、容量并集 |
| §19 验收 | 见本文「G2 修复记录」与测试用例 |

## 规范遵循
- `docs/Coding_Standards.md`：Go 侧沿用 `gofmt`、`errors` 包装与 `writeError` 统一出口；前端使用 `<script setup lang="ts">`、复用基础组件、不改全局样式；新增代码未写注释（必要处仅保留单行说明）。
- `docs/DESIGN.md`：色板/间距/圆角全部走 `--at-*` 设计令牌，深浅主题均可读；页签、对话框、空状态复用既有组件，未引入新依赖。

## 运行与验证方式
```bash
gofmt -w internal
go build ./...
go test ./...
cd web && npm run typecheck && npx eslint src && npm run build
```
- 手工验证入口：`/finance`（8 个页签）、家庭页成员详情「财务信息」、联系人详情「财务信息」（仅有往来时出现）、设置页「记账」分区。
- 本轮实测：以上命令全部通过；`go test ./...` 含 `TestFinanceEntriesExportCSVColumnsAndInjection` 与 `TestFinanceIdempotencyKeyRejectsDifferentBody`。

## 调试日志位置
- 调度与懒触发：`finance.lazy.recurring_posted` / `finance.lazy.recurring_failed` / `finance.lazy.savings_failed`（`internal/httpapi/handlers_finance_entries.go`）。
- 周期任务：`internal/jobs` 内注册任务的结构化日志（补记数量、跳过与失败原因）。
- 审计事件：`audit_logs` 表 `action` 字段（`finance.entry.delete`、`finance.exchange.settle`、`finance.record.reveal` 等）。

## 与方案的偏差与说明
1. `DELETE /finance/savings-goals/{id}` 采用软归档（`status=ended` 保留期次与存入），与 PRD“历史可查”一致；与设计里“提示先解除/归档”流程相比不要求用户先清空存入。
2. 幂等复用 `idempotency_keys` 表并新增 `request_hash`：同 Key 同请求体重放首次响应，同 Key 不同请求体返回 409 `finance_idempotency_conflict`（migration 0005）。
3. “最近使用账本/支付方式”改由前端按成员维度记忆在 `localStorage`（`finance.lastBookType.{userId}`、`finance.lastPaymentMethod.{userId}`），打开记一笔时作为默认值；常用归类走后端 `finance_category_prefs` 并由 `/finance/meta` 返回 `pinnedCategoryIds`。
4. 预算设置扩展了 `favorInStats` 字段（“人情往来计入收支”开关），对应表列 `favor_in_stats`。
5. 无权限读取他人个人账目统一返回 404（不泄露存在性），删除/编辑同样以 404/403 拒绝；管理员查看会传 `viewingOtherPersonal=true`。
6. 搜索/通知面板仅做跳转，不深度定位到具体档案/成员财务页签。
7. 前端未单建 02/design §2.2 原列的 `services/finance.ts` 与 `stores/finance.ts`：接口集中在 `web/src/api/finance.ts`，会话级共享状态由 `FinanceView` 父组件持有并经 props/emits 下发给 8 个页签组件；02/design §2.2 文件清单已同步标注偏差（S-5）。
8. 单边勾清与待办手动整体结清按 G1 A2 口径共用 `finance_entries.manual_settled_at/by`（R-15 方案 A）：`SetManualSettle` 在事务内限定仅未勾清的借/入目标或含待办链接的账目可结清，统一权限谓词与审计动作命名，详见 02/design §3.2 与 §4.2。

## PRD 差距补齐（G2 收尾复核后）

依据 PRD §5.3、§7.4、§13.5、§14.6、§16.2 补齐实现差距。

| 编号 | PRD 条目 | 差距 | 补齐内容 | 代码位置 |
|---|---|---|---|---|
| G-1 | §14.6 日历筛选 | 仅有「显示往来」开关，缺可叠加筛选器 | 日历页新增筛选面板与 chips：记账类别多选（家庭/借还/人情）、资金方向随类别联动、归类多选（下拉添加 + chip 移除）、成员 + 记账人/受益口径、账本、金额区间、关键字；条件按设备存 `localStorage`；「筛选中」标记；「清除全部筛选」；筛选为空显示「没有符合筛选条件的账目」；预算行标注「预算按全部家庭支出计算，不受筛选影响」；筛选参数同样作用于日视图与「在这天记一笔」预填 | `web/src/views/finance/FinanceCalendarTab.vue`；`web/src/views/finance/finance.css` |
| G-2 | §14.6 日历筛选（后端） | 后端仅支持单 `domain`、单 `categoryId`，无金额区间 | `FinanceEntryFilter` 增加 `CategoryIDs`、`MinAmountCents`、`MaxAmountCents`，`entryWhere` 支持 `domain` 逗号多值与归类多值、金额区间；日历接口解析 `categoryIds`/`minAmountCents`/`maxAmountCents` | `internal/store/finance_entries.go`；`internal/httpapi/handlers_finance_calendar.go`；`internal/httpapi/handlers_tasks.go`（`queryIDList`） |
| G-3 | §16.2 CSV 导出 | 后端已支持 `excludeTransfer`，前端无处勾选 | 明细页导出改为导出弹窗，提供「包含内部转账（在资金方向列标注）」勾选，取消时传 `excludeTransfer=1` | `web/src/views/finance/FinanceLedgerTab.vue` |
| G-4 | §5.3 快速记账、§7.4 常用归类 | 无常用归类快捷区、无「再记一笔」、未记住上次账本/支付方式 | `/finance/meta` 新增 `pinnedCategoryIds`（按 `finance_category_prefs.sort_order`，无偏好时按默认 6 个内置 key 顺序）；记一笔表单新增常用归类快捷区（按当前方向过滤，前 6 个 + 「更多」）；保存后回到列表并出现「再记一笔」入口（保留账本/支付方式/日期，清空金额与归类）；账本与支付方式按成员记忆在 `localStorage` | `internal/store/finance_categories.go`（`PinnedCategoryIDs`）；`internal/httpapi/handlers_finance_entries.go`；`web/src/api/finance.ts`；`web/src/components/business/FinanceEntryDialog.vue`；`web/src/views/FinanceView.vue` |
| G-5 | §13.5 图表与可访问性 | 拆分/趋势为标准 div 条形，无 SVG、无表格视图、无键盘聚焦 | 拆分与趋势改为轻量 SVG（不引入图表库）；每个数据点 `tabindex=0` + `role="img"` + 中文 aria-label；图表/表格切换，表格视图输出具体数字；图例用文字标注「支出（-）/收入（+）」不只依赖颜色；下钻明细保留文字数值行 | `web/src/views/finance/FinanceStatsTab.vue`；`web/src/views/finance/finance.css` |

补齐后验证：
- 后端：`gofmt -l internal` 无输出；`go build` 财务相关包通过；`go test -count=1 ./internal/httpapi ./internal/store ./internal/finance` 全部通过（新增 `TestFinanceCalendarFiltersAndPinnedCategories`）。
- 前端：`npm run typecheck`、`npm run lint`（`--max-warnings 0`）、`npm run build` 全部通过。
- UI 走查：`impeccable detect` 对 6 个改动文件无 regex 规则发现；新增控件均使用 `--at-*` 令牌、原生 `button`/`label`/`aria-label`/`aria-pressed`/`aria-expanded`；SVG 焦点环与表格替代已具备。渲染态元素级扫描仍待运行环境。
- 说明：`go build ./...` 当前因工作区未跟踪的 `internal/health/config.go`（健康模块在建，非本次改动）失败，财务相关包单独构建与测试均通过。

## G2 收尾复核修复（R-18、R-19 与 S-11、S-12、S-14）

| 编号 | 修复内容 | 代码位置 |
|---|---|---|
| R-18 | 后端日历月/日主查询仅取家庭域：`calendarSelectedDomains` 解析 `domain`，不含 `family` 时家庭明细与汇总为空；往来 `exchanges` 仅查询所选 `loan`/`favor` 子集（后端 `calendarExchanges`）；新增用例 `TestFinanceCalendarExchangeDomains` 覆盖仅借还、家庭+借还、仅人情、全部类别四组断言。前端月格子渲染往来空心标记 + 虚线金额（聚合当日所选往来域笔数与金额，`role="img"` 中文 aria-label），日视图往来金额同样空心点 + 虚线；`toggleDomain` 在移除家庭类别后清空归类筛选；空态判断含 `exchanges`。 | `internal/httpapi/handlers_finance_calendar.go`；`web/src/views/finance/FinanceCalendarTab.vue`；`web/src/views/finance/finance.css`；`internal/httpapi/finance_export_test.go` |
| R-19 | 后端 `PinnedCategoryIDs` 与 `categoryPrefs` 共用 `hasPrefs` 判定：偏好存在但全部未置顶时返回空数组不回退默认，偏好查询过滤 `is_disabled=0`；新增 `TestFinanceCategoryPrefsEmptyAndDisabled`。前端设置页「记账」分区新增「我的常用归类」（最多 8 个、添加/上移/下移/移除、保存调用 `PUT /finance/category-prefs`）；记一笔快捷区合并「最近使用 5 个自动置顶」（`localStorage finance.recentCategoryIds.{userId}`，保存创建时记录）与个人常用归类，按方向过滤并保持前 6 + 更多；首页 `FinanceCard` 新增常用归类快捷按钮（最近 + 常用前 6），点击跳 `/finance?new=1&categoryId=...` 预选归类打开记一笔；快捷区过滤停用归类。 | `internal/store/finance_categories.go`；`web/src/components/business/FinanceSettingsPanel.vue`；`web/src/components/business/FinanceEntryDialog.vue`；`web/src/views/FinanceView.vue`；`web/src/cards/FinanceCard.vue` |
| S-11 | 新增 `TestFinanceEntriesExportExcludeTransfer`：默认导出含内部转账，`excludeTransfer=1` 排除内部转账且保留普通支出。 | `internal/httpapi/finance_export_test.go` |
| S-12 | 将 `.fin-form__chips` / `.fin-form__chip` 公共样式从 `FinanceEntryDialog.vue` scoped 样式移至 `finance.css`，日历筛选类别 chip 样式生效。 | `web/src/views/finance/finance.css`；`web/src/components/business/FinanceEntryDialog.vue` |
| S-14 | 新建账目保存后切回「明细」页签并高亮新增行 1 秒（`FinanceLedgerTab.highlightEntryId`）；保存后「再记一笔」入口始终可见；编辑保存不触发切换/高亮。 | `web/src/views/FinanceView.vue`；`web/src/views/finance/FinanceLedgerTab.vue`；`web/src/views/finance/finance.css` |

修复后验证：
- 后端：`gofmt -l internal` 无输出；`go test -count=1 ./internal/httpapi ./internal/store ./internal/finance` 全部通过（新增 `TestFinanceCalendarExchangeDomains`、`TestFinanceCategoryPrefsEmptyAndDisabled`、`TestFinanceEntriesExportExcludeTransfer`）。
- 前端：`npm run typecheck`、`npm run lint`（`--max-warnings 0`）、`npm run build` 全部通过。
- UI 走查（impeccable）：本轮加载 context + 读取 `reference/craft-floor.md` 对照检查；`detect` 扫描 7 个改动文件无 regex 规则发现（元素级规则需运行态，未执行）。走查中修正：往来标记由 Unicode 字符改为 CSS 空心圆点 + 虚线数值，避免字形不一致；快捷 chip 最小高度 32px、焦点环、`aria-label`/`aria-expanded`/`aria-pressed` 齐全；设置页新增下拉与操作按钮使用 `--at-*` 令牌与原生可访问控件；空态、无数据、禁用态均覆盖。结论：源码与检测器层面通过，运行态渲染扫描待补。

## G2 专项复核修复（R-20、R-21、S-15）

| 编号 | 修复内容 | 代码位置 |
|---|---|---|
| R-20 | ① 日视图空态提示改为仅在 `entries` 与 `exchanges` 均为空时显示；只选借还/人情且有往来的日期仅展示往来列表，不再出现“没有符合筛选条件的账目”矛盾提示。② `calendarExchanges` 复制基础筛选后清空家庭专属条件 `CategoryID`/`CategoryIDs`/`Festival`，家庭+借还/人情同时勾选并设置归类/节日筛选时往来仍正常返回；`TestFinanceCalendarExchangeDomains` 增补 `domain=family,loan&categoryIds=...` 组合断言。③ 方向筛选保持全局语义：选定方向后仅展示该方向记录（借还/人情与家庭方向互斥时对应域为空）。 | `web/src/views/finance/FinanceCalendarTab.vue:465`；`internal/httpapi/handlers_finance_calendar.go:87-92`；`internal/httpapi/finance_export_test.go:160-173` |
| R-21 | ① `FinanceEntryDialog` 新增 `presetDirection` 入参，与 `presetCategoryId` 一起在弹窗 watcher 的 `nextTick` 中应用（避免被类别重置逻辑覆盖；归类与方向不一致时以归类方向为准）。② `FinanceCalendarTab.createFromFilter` 按当前筛选组装预填参数：单一记账类别/方向、且家庭域仅选一个归类时传给 `create`；`FinanceView.openCreate(date, presets)` 统一接收 domain/direction/categoryId/object 且不再覆盖路由预填。③ 修复 `?new=1&domain=...&objectType=...&objectId=...` 深链：改为在调用 `openCreate` 时传入预填对象，不再先赋值再被重置。④ 同步修正 04 中 G-1 的预填描述为实际行为。 | `web/src/views/finance/FinanceCalendarTab.vue:16-20,278-295,479`；`web/src/views/FinanceView.vue:65-74,96-126,299-311,453-456`；`web/src/components/business/FinanceEntryDialog.vue:29-32,165-189` |
| S-15 | 设置页「记账」分区副标题补充「我的常用归类」。 | `web/src/views/SettingsView.vue:262` |

验证：
- 后端：`gofmt -l internal` 无输出；`go test -count=1 ./internal/httpapi -run 'TestFinanceCalendarExchangeDomains|TestFinanceCategoryPrefsEmptyAndDisabled|TestFinanceEntriesExportExcludeTransfer' -v` 全部通过。
- 前端：`npm run typecheck`、`npm run lint`（`--max-warnings 0`）、`npm run build` 通过；`impeccable detect` 扫描 4 个改动 UI 文件无 regex 发现（渲染态元素级扫描仍待补）。

## 未完成/后续可跟进
- 设置页「记账」分区当前合并展示通知偏好、成员授权、档案类别与审计；预算金额与排除归类的设置仍在 `FinanceView` 预算页，未迁移到设置页。
- 前端组件级/E2E 测试未执行；impeccable 已完成源码与检测器走查，真实浏览器渲染态（窄屏/深浅主题/元素级对比度扫描）待有运行环境与种子数据时补做。
- 其余财务路由（如分类/偏好/模板/预算子路径的完整 schema）尚未逐条写入 OpenAPI，已覆盖核心路径与主要 schema。
- R-11：G1 的 A1–A7 已于 2026-12-18 获领域专家确认（均 Yes），R-11 关闭；主 PRD 同步时点仍待产品侧确定。

## 发现但未处理的问题
- `docs/prd/PRD-家庭记账.md` 与主 PRD 的隐私/导航/通知章节同步仍需产品侧落地，代码未涉及。
- 联系人详情页签固定在「资料 / 财务信息」两页签结构，主 PRD 通讯录章节尚未同步该页签描述。
