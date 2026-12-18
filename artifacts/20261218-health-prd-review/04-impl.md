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

## 11. S2 记录读写与权限

### 11.1 实施范围

| DS | 本阶段内容 | 状态 |
| --- | --- | --- |
| DS-7 | 记录创建/patch/删除的版本 CAS 事务、分页游标、汇总/当前值/最近记录查询；冲突差异 `details` | 完成 |
| DS-8 | `overview`、`self/today`、`members/{id}/summary`、`records`、`checkin-context` 读接口 | 完成 |
| DS-9 | 记录新建/字段级 patch/删除、幂等、`record_exists`/`version_mismatch`/`record_deleted`/`empty_record_use_delete` | 完成 |
| DS-10 | 健康权限谓词与 Bearer Token 403、家庭 Token 省略 gender/birthDate（S0 已实现，本阶段补测试） | 完成 |
| DS-13 | 停用成员清理提醒接收人 `RemoveHealthReminderRecipient` | 完成 |

不属于本阶段：健康页与图表组件、打卡对话框与导航、配置写接口、提醒投递与启动补偿（S3–S6）。

### 11.2 变更清单

| 文件 | 变更要点 |
| --- | --- |
| `internal/health/metrics.go` | 新增 `ParseMetricValue`，供写接口复用输入校验与定点解析 |
| `internal/store/health_records.go` | `HealthRecord/HealthRecordValue/HealthRecordDetail/HealthValueChange`；`GetHealthRecordDetail`、`HealthRecordByDate`、`LatestHealthRecordBefore`、`HasHealthRecord`、`HealthRecordExists`、`Earliest/LatestHealthRecordDate`、`LatestHealthValues`、`HealthSeriesValues`、`ListHealthRecords`（游标分页）、`Create/Patch/DeleteHealthRecord` 事务与 `ErrHealthRecordExists/Deleted/VersionConflict/EmptyRecord` |
| `internal/store/health_reminders.go` | `RemoveHealthReminderRecipient` |
| `internal/httpapi/health_permissions.go` | `canViewHealth`、`canCheckinForMember`、`canEditHealthRecord`、`canDeleteHealthRecord`、`canManageHealthConfig`、`canEditMemberHealthProfile` |
| `internal/httpapi/handlers_health_read.go` | `overview`、`self/today`、`checkin-context`、`summary`、`records`；DTO、时间范围解析（month/3m/6m/12m/year/all，月末截断）、优先级顺序、共享记录/评估 DTO、`healthAssessRecord` |
| `internal/httpapi/handlers_health_write.go` | `POST/PATCH/DELETE records`；字段级 patch、幂等键 `idempotency.conflict`、冲突差异（`record_exists`/`version_mismatch`/`record_deleted`/`empty_record_use_delete`） |
| `internal/httpapi/server.go` | 注册六个读路由与三个写路由 |
| `internal/httpapi/handlers_family.go` | 停用成员时清理提醒接收人（失败只记 warn） |
| `internal/httpapi/openapi.yaml` | 补充 6 个 S2 路径的请求/响应摘要与错误码 |
| `internal/httpapi/health_s2_test.go`（新增） | 见 11.3 |

### 11.3 需求映射与自测

| 需求/设计 | 代码位置 | 自测方式与结果 |
| --- | --- | --- |
| 设计 §3.3 `GET /health/overview` | `handlers_health_read.go` | `TestHealthRecordWriteAndRead`：成员年龄 7、`profileComplete`、身高当前值/日期、体重 `bmi`、无视力时为 `null` 通过 |
| 设计 §3.3 `GET /health/self/today` | 同上 | 同上：管理员无记录 `false`、成员当天有记录 `true` 通过 |
| 设计 §3.3 `checkin-context` 带出优先级 | 同上 | 同上：`source=none`（空值、6 项顺序、`canEdit=true`）→ `existing`（`recordId/version`、4 项值、血糖条件）通过 |
| 设计 §3.3 `summary` 范围与图表 | 同上 | 同上：`range=12m`、4 张图（身高/体重/血压/血糖）、身高 `bandNote`、血压点双值、`rangeHasData` 通过 |
| 设计 §3.3 `records` 分页与行级权限 | 同上 | `TestHealthRecordsPagination`：3 条记录按日期倒序，`limit=2` 首页 2 条 + `nextCursor`，次页 1 条且游标为空，非法 range 400 通过 |
| 设计 §3.4 新建记录与同日冲突 | `handlers_health_write.go` | 同上：201、4 项值与判定、重复新建 409 `record_exists`（`latestVersion=1`）通过 |
| 设计 §3.4 字段级 patch + 停用值保留 | 同上 | `TestHealthRecordPatchConflictAndDelete`、`TestHealthDisabledMetricValuePreserved`：只改身高、体重保留；停用体脂值仍在库、响应不展示；清空可见值后返回 0 项通过 |
| 设计 §3.4 版本冲突差异 | 同上 | 同上：`version_mismatch`、`latestVersion=2`、`otherChangedKeys` 非空、`overlapKeys=[height]`、`latestRecord.updatedBy` 通过 |
| 设计 §3.4 清空走删除、删除 CAS/已删除 | 同上 | 同上：清空最后一个值 422 `empty_record_use_delete`；旧版本删除 409；删除成功 204；重复删除 409 `record_deleted`；删除后 `source=none` 通过 |
| 设计 §3.4 校验与跨成员记录 | 同上 | `TestHealthRecordValidationAndCrossMember`：未来/早于生日/未知指标/重复指标/新建 clear/baseVersion≠0/空 changes/小数位/血压双值 400；跨成员 recordId 404 通过 |
| 设计 §3.1 幂等键 | `writeIdempotentWithErrorCode` | `TestHealthRecordIdempotency`：同键同体重放返回同一记录、同键不同体 409 `idempotency.conflict` 通过 |
| 设计 §1.2 D10 权限与 Token | `health_permissions.go`、`tokenAccessRule` | `TestHealthRecordValidationAndCrossMember` 权限矩阵（他人 403、本人/管理员/创建者可改）；`TestHealthTokenDeniedAndFamilyProjection`：Token 访问 health 403、family Token 响应不含 `gender/birthDate` 通过 |
| 设计 §2.2 停用成员清理接收人 | `handlers_family.go` | `TestHealthDisabledMemberAndRecipientCleanup`：停用后接收人表清空、summary/context/create 均 404 通过 |

### 11.4 偏离说明

1. **事务未显式 `BEGIN IMMEDIATE`**：沿用 `store.Tx` 的 `BeginTx`，靠 `UNIQUE(member_user_id, record_date)` 与 `UPDATE ... WHERE version=?` 的行数校验保证并发正确；SQLite 单写者下与 `BEGIN IMMEDIATE` 等价，未改 DSN 或引入独立连接。
2. **DELETE 未包幂等键**：DELETE 返回 204 无响应体，复用 `writeIdempotent` 会写入 JSON body；当前按路径版本 CAS 语义处理，重复删除返回 `health.record_deleted`，前端据此提示重新新建。
3. **同一记录内的隐藏指标值计数**：清空后“记录没有任何值”的判断按 `health_record_values` 全量计（含停用指标）。若记录仅剩隐藏值，PATCH 返回 200 且 `values` 为空，符合“停用值服务端保留、前端不展示”的设计口径。
4. **`overview` 当前值判定复用整条记录**：为避免体重同一天有身高时 BMI 回退到旧身高，按该值所在记录整体判定后取对应指标，最多 3 次记录查询/成员。
5. **`summary` 点判定使用累计历史状态**：区间内逐记录累计上一值/身高/血糖条件，区间首点用区间前基线，避免逐点查询历史。

## 12. S3 健康页与趋势图

### 12.1 实施范围

| DS | 本阶段内容 | 状态 |
| --- | --- | --- |
| DS-11 | 健康页成员卡片、统一时间范围、趋势图区、记录明细、空状态与异常态 | 完成 |
| DS-12 | 自建 `HealthTrendChart` SVG 折线图（单系列/双系列/参考带/键盘聚焦/空数据隐藏） | 完成 |
| DS-14 | `/health` 路由；API 封装、页面 Store、级别与单位展示工具 | 完成（导航入口留待 S4） |

不属于本阶段：打卡对话框、全局悬浮入口、导航分组、配置写接口、提醒（S4–S6）。

### 12.2 变更清单

| 文件 | 变更要点 |
| --- | --- |
| `web/src/api/health.ts`（新增） | meta/overview/self-today/summary/records 的类型与请求封装 |
| `web/src/api/client.ts` | `ApiError` 增加 `details`，供 S4 冲突面板读取差异 |
| `web/src/stores/health.ts`（新增） | meta、overview、选中成员（localStorage 恢复、默认本人）、时间范围/year、summary、records 分页、独立加载与错误态、请求序号防抖 |
| `web/src/utils/health.ts`（新增） | 级别/方向文案、级别 tone、范围选项、年龄/性别/数值格式化 |
| `web/src/components/health/HealthTrendChart.vue`（新增） | 640×220 viewBox 自建 SVG：时间横轴、4 条网格、参考带、主/次折线、按级别着色的点、点击/键盘聚焦 tooltip、aria 描述 |
| `web/src/views/HealthView.vue`（新增） | 成员卡片区（当前身高/体重/视力、BMI、资料提示）、详情区（范围筛选、图表、记录明细、加载更多、空/错状态） |
| `web/src/router/index.ts` | 新增 `/health` 路由 |

### 12.3 需求映射与自测

| 需求/设计 | 代码位置 | 自测方式与结果 |
| --- | --- | --- |
| 设计 §4.3 成员卡片与当前值 | `HealthView.vue` | 浏览器实测：4 位成员卡片展示性别/年龄/身高/体重/视力、体重附带 BMI、未填资料显示「资料未填全」、无记录卡片显示空提示与「待记录」通过 |
| 设计 §4.3/§5.4 时间范围 | `stores/health.ts`、`HealthView.vue` | 切换 month/3m/6m/12m/year/all 后重拉 summary 与 records；`year` 追加年份选择；范围由服务端回传 label 通过 |
| 设计 §4.3 趋势图与参考带 | `HealthTrendChart.vue` | 身高/体重/视力/血压/血糖 5 张图渲染；血压双折线与图例、视力参考带、按级别着色点通过 |
| 设计 §4.3 记录明细与分页 | `HealthView.vue` | 7 条记录按日期倒序展示指标、单位与级别；`nextCursor` 出现「加载更多记录」通过 |
| 设计 §4.3 空状态与异常态 | 同上 | 本人无记录（还没有健康记录）、范围无数据、summary/records 独立错误重试通过 |
| 设计 §4.4 自建 SVG 与可访问性 | `HealthTrendChart.vue` | 点可 Tab 聚焦并按日期/数值朗读，聚焦显示 tooltip；`role="img"` 汇总点数与最新值；成员卡片改为 `role="button"` + 键盘 Enter/Space 选择通过 |

### 12.4 UI 检查（impeccable）

- 已运行 `impeccable context`（无 PRODUCT.md，按既有代码局部新增处理），并读取 `reference/craft-floor.md` 后审查/修改。
- 浏览器验收（后台 + Vite 开发服务，admin 登录）：桌面 1311px 与窄屏 654px 均无横向滚动、无文字重叠，图表标签与状态标签可读；成员卡片选中态、空状态正常。
- 根据首轮截图修复：
  1. SVG 坐标文字按 viewBox 缩放后过小：轴文字 11→18、折线 2→3、点半径 4→5、左留白 46→64。
  2. X 轴最右日期被裁切：首末刻度改为 start/end 对齐并向内偏移 4。
  3. 成员卡片由 `<button>` 改为 `role="button"` 的 `<article>`，避免块级内容嵌套在按钮内，并补 `:focus-visible` 轮廓。
- 说明：浏览器环境无法精确设为 390px，以 654px 验证移动端单列与侧边栏折叠；`docs/DESIGN.md` 仍为 ElevenLabs 分析，视觉基线取仓库现有 token 与组件。

### 12.5 偏离说明

1. **导航入口延后**：按分阶段口径，侧边栏「家庭」分组与健康入口在 S4 与打卡入口一起加入；S3 通过 `/health` 路由直接访问。
2. **图表不做入场动画**：Operate 场景以扫描与稳定为先，未加入逐图入场动效；参考带用低透明度色块，避免抢过数据线。
3. **刷新恢复选中成员**：使用 `localStorage` 键 `mymoments:health:selected-member`，成员不存在或停用时回退本人。

## 14. S4 打卡对话框与入口

### 14.1 实施范围

| DS | 本阶段内容 | 状态 |
| --- | --- | --- |
| DS-11 | 全局打卡对话框：日期选择、已有/上次记录带出、kg/斤切换、字段级保存、预览、冲突面板、删除、空记录改删除、已删除重建 | 完成 |
| DS-12 | 首页「健康打卡/今日已打卡」、全站悬浮入口新增「健康打卡」、健康页打卡与记录行编辑/删除 | 完成 |
| DS-14 | 侧边栏「家庭」分组（成员/健康信息，展开状态记忆、收起态悬浮菜单）、`/family` 标题改为「成员」、健康页深链 `?member=&date=&checkin=` | 完成 |

不属于本阶段：配置写接口与自定义指标、提醒投递与通知深链（S5/S6）。

### 14.2 变更清单

| 文件 | 变更要点 |
| --- | --- |
| `web/src/stores/healthCheckin.ts`（新增） | 全局对话框开关、成员/日期、保存后 `revision` 供首页刷新 |
| `web/src/components/health/HealthCheckinDialog.vue`（新增） | 上下文加载、字段状态与初始值、脏字段计算、300ms 防抖预览、字段错误、冲突/已删除/清空提示、保存与删除 |
| `web/src/api/health.ts` | checkin-context、assess、create/patch/delete 记录的类型与请求；PATCH 携带幂等键 |
| `web/src/api/client.ts` | `patch/del` 支持幂等键与查询参数 |
| `web/src/components/AppShell.vue` | 家庭分组导航与收起态悬浮菜单、悬浮入口「健康打卡」`dialog` 动作、全局挂载对话框 |
| `web/src/views/HomeView.vue` | 首页「健康打卡/今日已打卡」按钮、保存后刷新今日状态 |
| `web/src/views/HealthView.vue` | 页面打卡按钮、记录行编辑/删除与确认、深链参数应用后清理 |
| `web/src/router/index.ts` | `/family` 标题改为「成员」 |

### 14.3 需求映射与自测

| 需求/设计 | 代码位置 | 自测方式与结果 |
| --- | --- | --- |
| 设计 §4.2 入口与本人模式 | `AppShell.vue`、`HomeView.vue` | 浏览器实测：首页「健康打卡」打开本人当天对话框，填写身高 170/体重 65/视力 5.1 保存，对话框关闭、按钮变「今日已打卡」、toast「今日健康记录已保存」通过 |
| 设计 §4.2 日期选择与带出 | `HealthCheckinDialog.vue`、`checkin-context` | 日期上限为今天；`existing` 载入原记录并进入编辑；`previous` 带出上次值并提示来源；`none` 空表单通过 |
| 设计 §4.2 单位与条件 | 同上 | 体重 kg/斤切换（保存仍为 kg）、血压双输入、血糖测量条件下拉、视力范围提示通过 |
| 设计 §4.2 字段级保存 | 同上 + `PATCH records` | 编辑态仅提交脏字段；清空字段发 `clear`；未改动时提示「没有需要保存的改动」通过 |
| 设计 §4.2 预览 | 同上 + `POST /health/assess` | 300ms 防抖、请求中断保护、逐字段级别/话术/BMI；失败降级为「保存后显示判定」不阻塞保存通过 |
| 设计 §4.2 冲突与删除 | 同上 | `version_mismatch`/`record_exists` 展示他人改动与重叠指标，可选「查看最新记录」或「保留我的修改」；`record_deleted` 提供「按当前内容重新新建」；`empty_record_use_delete` 引导删除；删除二次确认通过 |
| 设计 §4.1/§4.5 导航与深链 | `AppShell.vue`、`HealthView.vue` | 家庭分组展开/收起、收起态悬浮菜单、当前路由自动展开；`?member=&date=&checkin=` 应用后 `router.replace` 清理通过 |

### 14.4 UI 检查（impeccable）

- 延续 S3 已加载的 `impeccable` 上下文与 `craft-floor.md` 质量底线；本阶段仅新增对话框与导航局部样式，未引入新视觉体系。
- 浏览器验收：首页打卡流程完整走通，无控制台级错误；对话框日期/成员信息层级清晰，保存按钮与取消/删除位置符合操作预期。
- 细节处理：字段容器使用 `bg-canvas-soft` 与现有卡片区分；错误文案使用 danger；冲突提示使用 warning-soft；重量单位切换为 pill 分段控件；移动端头图与双输入降为单列。

### 14.5 偏离说明

1. **成员选择不在对话框内切换**：入口已确定成员（本人或健康页选中成员），对话框只允许改日期，避免跨成员误记；如需为他人记录从健康页发起。

## 15. S5 配置写接口与健康设置面板

### 15.1 实施范围

| DS | 本阶段内容 | 状态 |
| --- | --- | --- |
| DS-09 | 指标启停、年龄分组排序与默认展开数量、可编辑规则阈值覆盖、恢复默认、自定义指标 CRUD/排序/停用/删除保护 | 完成 |
| DS-13 | 健康设置面板：指标、排序、自定义指标、标准范围四个分区；健康页与设置页管理员入口 | 完成 |

不属于本阶段：提醒配置写入、提醒投递/通知深链（S6）。

### 15.2 变更清单

| 文件 | 变更要点 |
| --- | --- |
| `migrations/0007_health_metric_updated_by.sql`（新增） | `health_metrics.updated_by` 审计列 |
| `internal/store/health_config_write.go`（新增） | 指标启停、规则覆盖、恢复默认、优先级、自定义指标 CRUD/排序与输入校验、revision 递增 |
| `internal/health/config.go` | 规则 bands 区间重叠校验（边界一开一闭不算重叠） |
| `internal/httpapi/handlers_health_config.go` | 8 个配置写 handler、错误码映射、配置版本回写 |
| `internal/httpapi/server.go` | 配置写路由（均 `requireAdmin`） |
| `internal/httpapi/health_s5_test.go`（新增） | 指标启停/核心保护、规则覆盖与只读/重叠、恢复默认、优先级合法与非法、自定义指标全生命周期、上限与权限 |
| `internal/httpapi/openapi.yaml` | 补齐 S5 的 8 条路径 |
| `web/src/api/health.ts` | 配置类型与 8 个写接口封装 |
| `web/src/stores/health.ts` | 设置面板开关与关闭 |
| `web/src/components/health/HealthSettingsPanel.vue`（新增） | 四分区设置面板、保存/恢复默认/删除确认、加载与错误态 |
| `web/src/components/AppShell.vue` | 全局挂载设置面板 |
| `web/src/views/HealthView.vue` | 管理员「健康设置」入口 |
| `web/src/views/SettingsView.vue` | 家庭设置内「健康信息 → 打开健康设置」入口 |

### 15.3 需求映射与自测

| 需求/设计 | 代码位置 | 自测方式与结果 |
| --- | --- | --- |
| 设计 §3.7 指标启停 | `SetHealthMetricEnabled`、`PATCH /health/config/metrics/{key}` | 测试：血糖停用成功且配置刷新；身高停用返回 422 `health.metric_not_toggleable`；未知指标 404；浏览器实测停用/启用血糖 toast 与按钮状态通过 |
| 设计 §3.7 规则覆盖 | `SaveHealthRuleOverride`、`PUT /health/config/standard-rules/{ruleId}` | 测试：视力 6 岁+ 规则改为 5.1 后 `isOverride=true`；bands 重叠返回 400；查表规则返回 422 `health.rule_not_editable`；恢复默认后 `isOverride=false` |
| 设计 §3.7 恢复默认 | `RestoreHealthDefaults`、`POST /health/config/restore-defaults` | 测试：`scope=rules` 生效，非法 scope 400 |
| 设计 §4.5 排序 | `SaveHealthPriorities`、`PUT /health/config/priority` | 测试：反转 child 顺序保存后回读一致；展开数量 9 或未知分组返回 400 |
| 设计 §3.7 自定义指标 | `Create/Update/Delete/ReorderHealthMetrics` | 测试：创建腰围、重名 409、单位超长 400、已有历史值后改单位 409、删除 409、停用后从 meta 消失、排序生效、不完整排序 400、超过 20 个返回 422 |
| 设计 §4.5 设置面板 | `HealthSettingsPanel.vue` | 浏览器实测：四个分区均渲染与切换，指标列表、排序分组、自定义指标表单、标准范围输入可用；无横向溢出（671px 视口） |
| D10 权限 | `requireAdmin` | 测试：成员读取配置、启停指标、创建自定义指标均 403 |

### 15.4 UI 检查（impeccable）

- 已运行 `impeccable context --target web/src/components/health/HealthSettingsPanel.vue`，沿用仓库既有 token 与基础组件；编辑前读取 `reference/craft-floor.md`。
- `impeccable detect` 对面板与两个入口文件返回空数组（无机械问题）。
- 浏览器验收：对话框内四个分区切换正常；指标停用/启用提示与状态同步；窄屏无横向滚动。修复项：停用失败时明确提示后端错误，不静默。

### 15.5 偏离说明

1. **成人血压组合阈值只读**：bands 由 `match:any` + 收缩压/舒张压 conditions 组成，当前面板展示级别与方向并标注「组合阈值只读」，避免用单值输入破坏组合语义；后续如需可编辑将补双字段条件编辑器。
2. **分组顺序不开放拖拽**：四个年龄分组本身固定，仅开放组内指标顺序与默认展开数量，避免无意义的组间移动。
3. **恢复默认不弹确认**：与设计一致，恢复默认可再次编辑覆盖；通过 toast 即时反馈结果。

## 16. S6 超范围提醒与通知深链

### 16.1 实施范围

| DS | 本阶段内容 | 状态 |
| --- | --- | --- |
| DS-10 | 超范围提醒开关/接收人、保存后评估与原子占位、逐收件人站内通知幂等投递、启动补偿、通知点击目标解析 | 完成 |
| DS-14 | 设置面板「提醒」分区、通知面板 `health_reminder` 点击解析并跳转健康页 | 完成 |

### 16.2 变更清单

| 文件 | 变更要点 |
| --- | --- |
| `internal/health/reminder.go`（新增） | 异常项快照、摘要格式化（最多 3 项、≤200 字）、日期与单位处理 |
| `internal/store/health_reminders.go` | 提醒配置事务保存、日志原子占位、投递/补投状态机、启动补偿扫描、通知目标解析 |
| `internal/httpapi/handlers_health_config.go` | `PUT /health/config/reminder`：接收人去重/有效性校验、开启必须选人、返回最新 reminder |
| `internal/httpapi/handlers_health_write.go` | 保存成功后 best-effort 评估并投递提醒，失败仅记 `slog.Warn` |
| `internal/httpapi/handlers_health_read.go` | `GET /health/reminder-logs/{id}/target` |
| `internal/httpapi/server.go` | 提醒配置与目标解析路由 |
| `cmd/server/main.go` | 启动后 5 秒超时执行一次 `ReconcileHealthReminders`，不注册周期任务 |
| `internal/httpapi/health_s6_test.go`（新增） | 提醒配置校验/权限、投递与操作者排除、同日去重、正常记录不提醒、启动补偿幂等 |
| `internal/httpapi/openapi.yaml` | 提醒配置与提醒目标路径 |
| `web/src/components/health/HealthSettingsPanel.vue` | 新增「提醒」分区：开关、接收成员复选、暂停提示 |
| `web/src/components/NotificationPanel.vue` | `health_reminder` 点击先解析目标，再跳 `/health?member=&date=`；失效/停用提示 |
| `web/src/views/HealthView.vue` | 深链日期定位：切换全部范围并高亮当天记录 |
| `web/src/api/health.ts` | 提醒配置保存与目标解析封装 |

### 16.3 需求映射与自测

| 需求/设计 | 代码位置 | 自测方式与结果 |
| --- | --- | --- |
| 设计 §3.8 提醒配置 | `SaveHealthReminderConfig`、`PUT /health/config/reminder` | 测试：开启未选人 422；不存在/停用接收人 400；重复 ID 去重；成员调用 403；保存不改变判定 `configVersion` |
| 设计 §3.8 触发与占位 | `dispatchHealthReminder`、`OccupyHealthReminderLog` | 测试：成员本人打卡视力 4.0，日志 `delivered`、接收人仅管理员；摘要含「视力」「偏低」；同日冲突不产生第二条日志；正常记录不写日志 |
| 设计 §3.8 投递幂等 | `DeliverHealthReminder`、`insertHealthNotification` | 测试：`inbox_notifications` 幂等键唯一；操作者不收自己的提醒；目标解析返回成员与日期 |
| 设计 §3.8 启动补偿 | `ReconcileHealthReminders`、`cmd/server/main.go` | 测试：手工 pending 日志经补偿变 `delivered`、`attempts=1`、通知写入；第二次扫描为 0 |
| 设计 §4.6 通知点击 | `NotificationPanel.vue`、`HealthView.vue` | 浏览器实测：点击「木木 视力提醒」跳到健康页并选中木木，当天记录高亮；提醒分区开启并保存出现成功 toast |
| D10 权限 | `requireAdmin` / `requireAuth` | 提醒配置仅管理员；目标解析任意有效成员可读，Token 继续按现有规则拒绝 `/health/*` |

### 16.4 UI 检查（impeccable）

- `impeccable detect` 对设置面板、通知面板与健康页返回空数组。
- 浏览器验收：提醒分区开关、成员复选、保存提示正常；五个分区标签在窄屏仍单行显示，无横向滚动。

### 16.5 偏离说明

1. **保存后同步投递**：按设计采用同步 best-effort，投递失败不回滚打卡、不影响响应；失败状态由启动补偿兜底。
2. **同一成员同一天只提醒一次**：即使后续编辑首次出现新的异常指标，也受唯一占位约束不再发送，符合 PRD 的合并口径。
3. **通知深链高亮当天记录**：除跳转与选中成员外，额外把记录范围切到全部并高亮当天行，避免用户还需手动翻找。

### 16.6 G2 review 修复

| 评审项 | 修复内容 |
| --- | --- |
| R-1 配置写日志 | `writeHealthConfigVersion` 统一输出 `health.config.updated`（scope/actor_id/config_version）；删除自定义指标与提醒配置分别补 `custom_metric_delete`、`health.reminder.config_updated` |
| R-2 话术只读预览 | 指标分区底部新增可展开的「话术预览（只读）」，展示模板版本、年龄分组/等级/方向/条件与模板文本；接口类型由 `unknown[]` 收紧为 `HealthPromptTemplate[]` |
| R-3 优先级分组校验 | `SaveHealthPriorities` 限定 child/young/middle_aged/general 且四组必须齐全，新增未知分组测试 |
| R-4 store 管理员二次校验 | 新增 `ErrHealthAdminRequired` 与 `requireHealthAdmin`，8 个配置写方法与提醒配置保存在事务入口校验 actor；错误映射 403，补 store 层测试 |
| R-5 死代码 | 删除未使用的 `canEditMemberHealthProfile`、`canManageHealthConfig` |
| S-1 体重提醒文案 | 体重异常项追加 `（BMI x.x）`，避免把 BMI 方向误解为体重本身；新增摘要单测覆盖 3 项上限、BMI 文本与 200 字截断 |

验证：`go test ./...`、`vue-tsc --noEmit`、`eslint --max-warnings 0`、`npm run build`、`impeccable detect` 均通过；浏览器环境复验时不可用，话术预览以接口数据（29 条模板）与构建产物验证，其余面板交互沿用 S5/S6 已通过的浏览器验收。
2. **删除不包幂等键**：与后端 DELETE 语义一致，重复删除提示「已被家人删除」并刷新。
3. **冲突二次确认**：选择「保留我的修改」后会以最新版本重新载入，仅保留与最新值不同的我的字段，用户再次点击保存即完成二次确认。

## 15. 下一步

1. S5：自定义指标与设置面板（管理员配置读写）。
2. S6：提醒/通知/启动补偿、OpenAPI 收尾与通知深链。
3. 全部阶段完成后交架构师 G2 review。

## 17. G2 第 3 轮审核修复

| 评审项 | 修复内容 | 涉及文件 |
| --- | --- | --- |
| R-6 自定义正常范围两端包含 | `customRangeParams` 正常 band 上限改 `maxInclusive:true`，偏高 band 下限改 `minInclusive:false`；新增 `TestHealthCustomMetricRangeIncludesBounds` 覆盖 60.0/100.0 正常与 59.9/100.1 需关注 | `internal/store/health_config_write.go`、`internal/httpapi/health_s5_test.go` |
| R-7 unjudged 不参与提醒 | `ReminderAbnormalItems` 过滤 `LevelUnjudged`；新增 `TestReminderAbnormalItemsSkipsUnjudged` 覆盖成人身高无规则场景 | `internal/health/reminder.go`、`internal/health/reminder_test.go` |
| R-8 结构化日志补齐 | 记录创建/更新/删除成功补 `health.record.created/updated/deleted`（actor_id/member_id/record_id/record_date/version/changed_keys/duration_ms）；版本冲突与同日已存在补 `health.record.conflict`；预览字段错误补 `health.assess.invalid`；单位锁定与有值删除拒绝补 `health.metric.unit_locked_rejected`/`health.metric_delete_rejected`；成员资料非法补 `health.member_profile.invalid`；均不记录原始健康数值 | `internal/httpapi/handlers_health_write.go`、`handlers_health_config.go`、`handlers_family.go` |

验证：`go test ./...` 全部通过（含新增 2 个测试），`gofmt -l` 无输出；本次未改前端，未新增 UI 变更。非阻塞建议 S-4…S-12 本轮未纳入修复，留待后续或产品确认。

