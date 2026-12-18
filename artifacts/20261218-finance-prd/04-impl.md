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

## 验证结果
- 后端：`go build ./...` 通过；`go test ./...` 全部通过（含既有测试与新增测试）。
- 前端：`npm run typecheck` 通过；新增/改动文件 `eslint` 无告警；`npm run build` 成功（产出 `FinanceView` 分包）。
- OpenAPI：YAML 解析通过（69 个 paths）。
- UI 检查：已加载 impeccable 项目上下文，新增页面样式统一使用现有设计令牌（`--at-bg-surface/--at-bg-canvas-soft/--at-color-primary/--at-color-muted/--at-color-ink/--at-color-danger/--at-color-success/--at-text-*`），保留深浅主题适配。

## 与方案的偏差与说明
1. `DELETE /finance/savings-goals/{id}` 采用软归档（`status=ended` 保留期次与存入），与 PRD“历史可查”一致；与设计里“提示先解除/归档”流程相比不要求用户先清空存入。
2. 幂等复用 `idempotency_keys` 表，仅按 Key 重放首次响应，未校验同一 Key 的不同请求体冲突（表无请求哈希列）。
3. “最近使用账本/支付方式/归类偏好”中，归类偏好走后端 `finance_category_prefs`；最近账本/支付方式暂未落库，由前端默认值/本地状态处理。
4. 预算设置扩展了 `favorInStats` 字段（“人情往来计入收支”开关），对应表列 `favor_in_stats`。
5. 无权限读取他人个人账目统一返回 404（不泄露存在性），删除/编辑同样以 404/403 拒绝；管理员查看会传 `viewingOtherPersonal=true`。
6. 搜索/通知面板仅做跳转，不深度定位到具体档案/成员财务页签。

## 未完成/后续可跟进
- 设置页（SettingsView）内嵌的预算/分类管理/成员财务授权/通知偏好/审计日志/档案类别管理 UI 尚未做成独立页签，目前通过接口与 `FinanceView` 预算设置可用；管理员授权成员“可看家庭账目”需调用 `PATCH /family/members/{id}/finance-permission`。
- 成员详情/联系人详情内的“财务”页签 UI 尚未嵌入（后端 `GET /finance/parties/{type}/{id}/finance` 与成员/联系人财务页签接口已就绪）。
- 前端组件级/E2E 测试与真实浏览器视觉走查未执行。
- 其余财务路由（如分类/偏好/模板/预算子路径的完整 schema）尚未逐条写入 OpenAPI，已覆盖核心路径与主要 schema。
