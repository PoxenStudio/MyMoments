# 健康信息模块实现记录（S0）

- task-id：20261218-health-prd-review
- 角色：开发工程师
- 日期：2026-12-18
- 输入：`docs/design/11-health-info.md` v1.2（G1 已通过）、`docs/prd/PRD-健康信息.md` v0.5
- 本阶段：S0 数据与基础（§11.1）

## 1. 实施范围

| DS | 本阶段内容 | 状态 |
| --- | --- | --- |
| DS-1 | 成员性别/公历出生日期字段、成员接口扩展、旧生日档案唯一回填 | 完成 |
| DS-2 | 9 张健康表、唯一约束与索引、1e6 定点约定 | 完成（表结构与种子） |
| DS-3 | 定点小数、周岁/月龄/年龄分组、三张只读标准表加载与查表 | 完成（评价器留待 S1） |
| DS-5 | 配置版本状态表与提醒配置单行种子 | 完成（缓存与写接口留待 S1） |
| DS-7 | 通用幂等封装抽取、错误 `details` 承载冲突差异 | 完成（记录读写留待 S2） |
| DS-13 | Session/Token 字段边界、成员资料权限 | 完成（健康接口权限留待 S2） |

不属于本阶段：`internal/health/evaluator.go`、配置/记录/提醒 store、`/health/*` 路由与前端健康页（S1–S6）。

## 2. 变更清单

| 文件 | 变更要点 |
| --- | --- |
| `migrations/0006_health_info.sql`（新增） | `users` 增加 `gender`、`birth_date` 及 CHECK；新增 `health_metrics`、`health_standard_rules`、`health_priority_configs`、`health_records`、`health_record_values`、`health_reminder_settings`、`health_reminder_recipients`、`health_reminder_logs`、`health_config_state`；种子 6 个内置指标、18 行规则矩阵（§4.2.1）、4 组优先级、提醒与配置单行；按唯一「公历 + 年份已知 + 合法日期」回填 `users.birth_date` |
| `internal/model/model.go` | `User` 增加 `Gender`、`BirthDate`，JSON tag 为 `-`，避免任务/通讯录等接口被动暴露 |
| `internal/store/users.go` | `userColumns`/`scanUser`/`CreateUserTx`/`UpdateUser` 读写新列 |
| `internal/httpapi/handlers_family.go` | 成员创建/修改支持 `gender`、`birthDate`（含清空与校验）；新增 `memberView` 扩展 DTO，`memberViewFor` 在 Bearer Token 请求下省略两项；成员列表/创建/修改响应统一使用该 DTO |
| `internal/httpapi/respond.go` | `ErrorDetail`、`APIError` 增加 `Details any`（`details,omitempty`），`writeError` 透传 |
| `internal/httpapi/idempotency.go`（新增） | 从 `handlers_finance_common.go` 抽出幂等查找/保存/请求 hash/请求体暂存/写封装；新增 `writeIdempotentWithErrorCode`，财务用 `writeIdempotent` 包装并保持 `finance_idempotency_conflict` 行为 |
| `internal/httpapi/handlers_finance_common.go` | 移除已抽取的幂等代码及不再使用的导入，财务调用点不变 |
| `internal/health/decimal.go`（新增） | 1e6 定点解析/格式化、half-up 舍入、小数位检查 |
| `internal/health/age.go`（新增） | `AgeAt`、`MonthsAt`、`AgeGroup`；2 月 29 日生日在非闰年按 2 月 28 日满岁 |
| `internal/health/standards.go`（新增） | `go:embed standards/*.json`；校验清单、SHA-256、性别齐全、年龄连续覆盖、阈值顺序、血压身高区间连续；提供身高/BMI/儿童血压查表 |
| `internal/health/prompts.go`（新增） | `PromptVersion = "prompt.1"` 占位，话术矩阵留待 S1 |
| `internal/httpapi/openapi.yaml` | 错误信封补充 `fields`、`details`；`User` 增加 `gender`/`birthDate`（说明 Token 省略）；成员创建/修改请求补充两项 |
| `web/src/types.ts`、`web/src/stores/family.ts` | `User` 增加 `gender`/`birthDate`；成员创建/修改 payload 支持两项，修改允许空字符串清空 |
| `web/src/views/FamilyView.vue` | 新增/编辑成员表单增加「性别」「公历出生日期」；成员卡片副信息展示性别与出生日期；创建/编辑提交携带两项 |
| `internal/health/*_test.go`、`internal/store/health_migration_test.go`、`internal/httpapi/health_s0_test.go`（新增） | 定点/年龄/标准表/迁移回填/种子矩阵/成员资料接口测试 |

## 3. 需求映射与自测

| 需求/设计 | 代码位置 | 自测方式与结果 |
| --- | --- | --- |
| PRD §3.3 性别与公历出生日期、边界年龄 | `age.go`、`handlers_family.go` | `TestAgeAt`（含 2/29 非闰年 2/28）、`TestMonthsAt`、`TestAgeGroup` 通过；HTTP 测试覆盖本人可改、改他人 403、非法性别/未来日期 400、空字符串清空 |
| PRD §3.3 旧生日档案回填口径（DS-1） | `0006_health_info.sql` 末尾 UPDATE | `TestHealthMigrationBackfill`：唯一公历已知回填、两条候选/农历/年份未知/非法 2-30 不回填、已有值不被覆盖 |
| PRD §7.1 / §4.2.1 规则种子矩阵 | 迁移 INSERT | `TestHealthSeedRulesAndPriority`：6 指标、18 规则、height 18/19、weight 17/18、BP 17/18 切换点、4 组优先级与 revision=0 |
| PRD §3.4 数值一致性与精度（DS-2） | `decimal.go` | `TestParseDecimal`、`TestFormatDecimal`、`TestRoundHalfUpTo`、`TestDecimalDigits` 通过 |
| §4.4 只读标准表加载与校验（DS-3） | `standards.go` | `TestLoadStandards` 校验清单版本与 SHA-256；`TestLookupHeight`（7 岁 2 位小数、18 岁行）、`TestLookupBMI`（83→84 月、216 月退出）、`TestLookupBloodPressure`（首/中/末身高区间、<3 与 ≥18 返回 false） |
| §3.6 Session/Token 字段边界（DS-13） | `handlers_family.go` | Session 请求返回 `gender`/`birthDate`；Bearer Token 省略由 `memberViewFor` 保证，集成测试留待 S2（依赖 family Token 创建辅助） |
| §3.6 幂等 helper 抽取（DS-7） | `idempotency.go` | 财务既有测试 `go test ./internal/httpapi` 全部通过，错误码与响应体行为未变 |
| §3.6 错误 `details` | `respond.go` | 字段为 `omitempty`，既有响应不变；健康冲突写入留待 S2 |

## 4. 规范遵循

- `docs/CodingStandards.md` v1.1：不写注释（仅导出类型/函数说明）、SQL 关键字大写与 2 空格缩进、Go 以 gofmt 输出为准、日期与数值集中封装、无死代码。
- 未新增第三方依赖；前端复用 `AppField`/`AppInput`/`AppButton` 与既有 `.family__select` 样式。
- 未执行 git 操作。

## 5. UI 检查（impeccable）

- 已调用 `impeccable` skill 并执行上下文加载；项目无 PRODUCT.md，按“既有代码的局部修改”处理，未进入新视觉世界流程。
- 按 `reference/craft-floor.md` 对本次两个字段做静态审查：
  - 复用 `AppField` 的 label/for-id/hint 结构，label 与控件 id 对应；`AppInput type="date"` 已由基础组件支持。
  - 系统性状态：空值以「未填写」占位保留可清除路径，编辑态清空后提交空字符串；日期上限为家庭本地今天。
  - 文案：说明「用于健康标准判定/健康年龄计算，与生日提醒档案分开」，避免与既有生日提醒混淆。
  - 问题与处理：编辑弹窗原提示引用「下方生日提醒」，非管理员不可见该区块，已改为「与生日提醒档案分开」。
- 结论：本次改动通过静态审查；渲染级视觉验收随 S3/S4 健康页 UI 一并执行。
- 说明：`docs/DESIGN.md` 内容为 ElevenLabs 设计分析，未覆盖本应用组件与 token；本次以仓库现有组件与 CSS 变量为实际视觉基线。

## 6. 运行与验证

```bash
go test ./...
cd web && npm run typecheck && npm run lint && npm run build
```

- 结果：Go 全量测试通过；`vue-tsc --noEmit` 通过；ESLint `--max-warnings 0` 通过；Vite 构建通过。
- 迁移在 `store.Open` 时自动执行，无需额外命令。

## 7. 调试日志

- 迁移执行沿用 `slog` 的 `migration applied`（`internal/store/db.go`）。
- 成员资料非法提交由 handler 返回 400，未额外打日志；`health.member_profile.invalid` 结构化日志按设计 §10 在 S2 健康接口权限层补充。
- 健康领域包为纯函数，无外部调用与状态变更，未添加日志。

## 8. 已知问题与偏离说明

1. **内置指标 DTO 字段隔离**：设计要求「不修改全局 `model.User.Public()`」。实现将 `Gender`/`BirthDate` 标为 `json:"-"`，仅家庭成员接口的扩展 DTO 输出；任务、通讯录等既有接口不受影响。`/me` 与登录会话响应暂不返回两项，健康页所需资料由后续 `/health/*` 接口提供。
2. **成人血压参数结构**：设计仅写「成人组合阈值」，未固定 JSON。种子采用 `bands[].conditions[]`（`match: "any"`，按严重度降序，末条为兜底正常），S1 评价器按该结构实现；如需调整需架构师确认。
3. **成人 BMI 参数**：按设计 `bands` 形式落库（18.5/24.0/28.0，左闭右开），与 PRD §7.1 一致。
4. **`prompts.go` 仅版本占位**：话术矩阵 `templates.json` 与渲染在 S1 实现，符合 S0「prompts 占位」。
5. **成员停用清理提醒接收人**：`handleMemberPatch` 的 `RemoveHealthReminderRecipient` 调用依赖 `store/health_reminders.go`，该文件属 S2，本阶段未接入；迁移已建接收人表，不阻塞成员停用。
6. **迁移可重放性**：`ALTER TABLE users ADD COLUMN` 与既有迁移一致，依赖 `schema_migrations` 防重复执行；清空迁移记录后重跑会失败，与 0001–0005 行为相同。

## 9. 发现但未处理

1. `docs/DESIGN.md` 是 ElevenLabs 营销站设计分析，与本应用组件库无对应关系；建议后续替换为家时光自身设计规范，本次不擅自改文档。
2. `handlers_family.go` 的成员创建接口只允许管理员；成员本人补全资料通过 PATCH 自身实现，未新增专用接口，符合设计 §3.6。
3. 现有 `docs/design/11-health-info.md` 中 `internal/health/defaults.go`、`reminder.go` 尚未创建，属后续阶段范围。

## 10. 下一步

1. 交架构师做 G2 实现 review（重点：迁移种子矩阵、幂等抽取对财务的影响、Session/Token 字段边界）。
2. Review 通过后进入 S1：`evaluator.go`、配置快照与 `/health/meta`、`/health/config`、`POST /health/assess`。
