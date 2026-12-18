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

## 10. S1 配置与判定

### 10.1 实施范围

| DS | 本阶段内容 | 状态 |
| --- | --- | --- |
| DS-3 | 五类评价器（`simple_range`/`derived_bmi`/`blood_pressure`/`typed_condition`/`percentile_lookup`）、规则匹配优先级、参考带、话术渲染与补充句 | 完成 |
| DS-5 | 指标/规则/优先级配置快照、`configVersion = {revision}:{standardsVersion}:{promptVersion}`、启动时参数校验与 Engine 缓存 | 完成（配置写接口留待 S5） |
| DS-6 | `POST /health/assess` 预览协议：逐指标字段错误、`stale`、判定/话术/BMI；不写库、不触发提醒 | 完成 |
| DS-7 | 只读历史上下文查询（同指标上一值、最近身高），供趋势话术与 BMI 身高回退 | 部分完成（记录读写留待 S2） |
| DS-14 | `/health/meta`、`/health/config`（只读）与 OpenAPI 路径 | 部分完成（写接口与收尾留待 S5/S6） |

不属于本阶段：记录增删改与权限谓词、健康页与图表、打卡对话框、配置写接口、提醒投递与启动补偿。

### 10.2 变更清单

| 文件 | 变更要点 |
| --- | --- |
| `internal/health/config.go`（新增） | 指标/规则/优先级/配置快照类型与 `Version`、`EnabledMetrics`、`RulesFor`、`PriorityFor`；规则参数结构（bands/lookup/extreme）、`ParseRuleParams` 阈值与方向校验、`NormalRange`、血压条件匹配 |
| `internal/health/metrics.go`（新增） | 输入小数位与合理范围校验（身高按年龄 30/100–250、体重 1–300、视力 3.0–5.3、血压 50–260/30–160 且收缩压 > 舒张压、血糖 0.5–40、体脂 3–60、自定义 0–1,000,000）、`ComputeBMI`（大整数精确计算后 half-up 1 位） |
| `internal/health/evaluator.go`（新增） | `Engine`、`AssessAll`、规则匹配（性别/条件/年龄段更窄优先）、五类评价器、成人血压参考带反推、儿童血压极端值兜底、BMI 身高回退、趋势条件与话术拼装、`unjudged` 原因 |
| `internal/health/prompts.go`、`prompts/templates.json`（新增） | `prompt.1` 话术矩阵（4 年龄组 × 等级/方向）、占位符白名单校验、连续偏离后缀、指标补充句、自定义指标补充句；儿童身高带上次差值模板 |
| `internal/health/standards.go` | 新增 `TableKeys()`，供配置接口返回可用标准表 |
| `internal/store/db.go` | `Store` 增加配置快照缓存字段与锁 |
| `internal/store/health_config.go`（新增） | 按 revision 缓存加载指标/规则/优先级，`InvalidateHealthConfig`、指标历史值计数 |
| `internal/store/health_records.go`（新增） | `PreviousHealthValue`（按指标 + 可选血糖条件取更早最近一条）、`LatestHealthValueBefore`（按指标键） |
| `internal/store/health_reminders.go`（新增） | 提醒开关与接收人只读读取（写接口留待 S6） |
| `internal/httpapi/server.go` | 启动加载标准表与配置快照并构造判定引擎；`/health/meta`、`/health/assess`、`/health/config` 路由（配置仅管理员） |
| `internal/httpapi/handlers_health_read.go`（新增） | `GET /health/meta`：`configVersion`、`today`、`self`、启用指标、四组优先级、年龄分组 |
| `internal/httpapi/handlers_health_write.go`（新增） | `POST /health/assess`：成员/日期校验、草稿指标可用性、历史上下文、`stale`；日期与历史查询助手 |
| `internal/httpapi/handlers_health_config.go`（新增） | `GET /health/config`：指标与规则（含 `currentParams/defaultParams`）、优先级、标准表元信息、话术预览、自定义指标（正常范围/单位锁定/历史值）、提醒设置 |
| `internal/httpapi/health_permissions.go`（新增） | 有效成员加载（停用/不存在统一 404）、字段级 400 错误构造 |
| `internal/httpapi/openapi.yaml` | 增加 `health` tag 与三个路径的请求/响应摘要；说明 Bearer Token 不可访问健康接口 |
| `internal/health/evaluator_test.go`、`internal/httpapi/health_s1_test.go`（新增） | 见 10.3 |

### 10.3 需求映射与自测

| 需求/设计 | 代码位置 | 自测方式与结果 |
| --- | --- | --- |
| PRD §7.1 身高 0–<7 岁 P3/P97、7–18 岁 -2SD/+2SD、19 岁退出 | `evaluator.go: evalPercentile` | `TestHeightStandards`：84 月 113.5/113.6/137.4/137.5、81 月 114.4/114.5/132.6、19 岁 `unjudged(no_rule)` 通过 |
| PRD §7.1 体重 BMI 全年龄分组与边界 | `evaluator.go: evalDerivedBMI`、`metrics.go: ComputeBMI` | `TestWeightBMI`：7 岁 12.5/15.3/17.4/20.8 四档、成人 16.5/18.7/29.4、非法草稿身高回退历史身高日期、缺身高 `missing_height`、缺性别 `missing_sex`、成人无性别仍判定通过；`TestComputeBMIHalfUp` 校验 half-up |
| PRD §7.1 视力年龄阈值与 <3 岁不判定 | `evaluator.go: evalSimpleRange` | `TestVisionAgeRules`：3/5/6 岁边界、2 岁 `age_not_applicable`、未填生日按 6 岁以上规则通过 |
| PRD §7.1 血糖分条件五档 | 同上 | `TestBloodGlucoseSubtypes`：空腹/餐后全部边界、沿用上次条件、非法条件字段错误通过 |
| PRD §7.1 成人血压分级与偏低 | `evaluator.go: evalBloodPressure` | `TestBloodPressureAdult`：正常/正常高值/偏高/明显偏高/偏低、舒张压不小于收缩压字段错误、参考带 120/80 与 90/60 通过 |
| PRD §7.1 儿童血压查表、极端值兜底、3/17/18 岁切换 | `evaluator.go: evalChildBloodPressure` | `TestBloodPressureChild`：3 岁身高 95 的 P90/P99、偏低、无身高时 145/70 复查、无身高/无性别原因、17 岁身高 182、18 岁转成人通过 |
| PRD §7.1 体脂成人/儿童与参考带 | `evaluator.go: evalSimpleRange` | `TestBodyFatRules`：儿童 10/25 边界与无参考带、成人女 18/28/32 与参考带、缺性别通过 |
| PRD §7.5 自定义指标正常范围与补充句 | `rule_type=simple_range`、`prompts.go: metricSupplement` | `TestCustomMetricRange`：偏低/正常/偏高、补充句、参考带、小数位超限、无范围 `no_rule` 通过 |
| PRD §3.3 资料缺失口径 | `evaluator.go: needsAge/matchRule` | `TestHeightProfileGaps`、`TestProfileGaps`：未填生日身高/体重/体脂 `missing_profile`，视力/血压/血糖按成人；缺性别儿童标准 `missing_sex`、成人 BMI 与视力正常判定通过 |
| PRD §7.2 趋势话术 first/consecutive/improved/diff | `evaluator.go: trendCondition`、`prompts.go` | `TestPromptConditions`：首次记录、恢复正常、连续同向、儿童身高差值、首次异常补充句通过 |
| 设计 §2.4 规则参数与话术启动校验 | `config.go: ParseRuleParams`、`prompts.go: checkPromptTemplate` | `TestRuleParamsValidation`：非法等级/方向/上下界/原因/JSON 与坏规则导致 `NewEngine` 失败通过 |
| 设计 §3.3 `GET /health/meta` | `handlers_health_read.go` | `TestHealthMeta`：`today`、`configVersion` 前缀 `0:` 与 `prompt.1` 后缀、6 指标、4 组优先级、3 个年龄分组、血糖两个条件通过 |
| 设计 §3.4 `POST /health/assess` | `handlers_health_write.go` | `TestHealthAssess`：身高/体重/血压判定、BMI 与 `usedHeightDate`、`stale` 重算；`TestHealthAssessValidation`：未知成员 404、未知指标 400、未来日期 400、血压双值错误进 `fieldErrors` 通过 |
| 设计 §3.5 `GET /health/config` | `handlers_health_config.go` | `TestHealthConfigPermission`：普通成员 403、管理员 200、身高两条规则、标准表三张只读、话术预览、提醒默认关闭、自定义指标为空通过 |
| 设计 §1.2 D3 服务端唯一判定源 | `POST /health/assess` | 前端未实现，S3/S4 复用该接口 |

### 10.4 偏离说明

1. **身高规则参数为平铺 `{"tableKey":"height_for_age"}`**：迁移种子 H1 使用平铺写法，`percentile_lookup` 评价器同时兼容平铺与 `lookup.tableKey` 两种结构（`RuleParams.LookupTable`），不修改 S0 迁移。
2. **成人血压参考带由 bands 反推**：B2 的 normal 档为兜底条件，无法直接给出区间；`pressureNormalLimits` 从「偏高方向最小阈值」与「偏低方向最大阈值」反推 120/80 与 90/60，管理员改阈值后参考带自动跟随，不加额外参数。
3. **血压空 bands 判定顺序调整**：B1 有 `lookup` 且无 `bands`，评价器先判查表再判空档，避免被 `unjudgedReason` 误判为不适用。
4. **儿童身高高于 +2SD**：按 PRD「仅记录不做异常提示」返回 `level=normal`、`direction=high`，图表可显示方向但不计入异常与提醒。
5. **历史上下文为只读查询**：`PreviousHealthValue`/`LatestHealthValueBefore` 在 S1 提供，供预览与 BMI 回退；记录写入相关查询在 S2 扩展，未提前实现。
6. **话术矩阵以「年龄组 × 等级/方向」为主**：`condition` 细分正常首次/正常/恢复，连续偏离用后缀追加；仅儿童身高增加 `metricKey` 精确模板以带出差值，其余沿用通用模板 + 指标补充句。
7. **配置读接口提前返回提醒设置**：`health_reminder_settings`/`recipients` 只读查询在 S1 落地，保证 `/health/config` 响应结构完整；写接口与投递逻辑仍在 S6。
8. **`/health/config` 未含 `PUT/PATCH`**：按阶段拆分留待 S5，OpenAPI 同步只登记三个只读/预览路径。

## 11. 下一步

1. S2：记录读写与权限（`overview`、`self/today`、`summary`、`records`、`checkin-context`、create/patch/delete、冲突差异、幂等、Token 拒绝）。
2. S3–S6 按 §11.1 继续；每阶段结束运行 Go/前端测试并提交。
3. 全部阶段完成后交架构师 G2 review。

