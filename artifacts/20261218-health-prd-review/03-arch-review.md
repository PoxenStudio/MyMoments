# 评审记录：G2 实现 review（健康信息模块）

- task-id：20261218-health-prd-review
- 评审角色：架构师
- 被审产物：02-tech-design.md、04-impl.md、S0–S6 全部提交（9475863…cb284f4）与 G2 修复提交 7980a57
- 日期：2026-12-18
- 轮次：第 2 轮通过；第 3 轮独立复核需修改 → 第 3 轮定向复审通过（本门第 3 轮，最多 3 轮）

## 结论

第 2 轮：通过；第 3 轮独立复核：需修改；第 3 轮定向复审（R-6/R-7/R-8）：通过（阻塞项全部关闭，见文末）

> 第 1 轮 R-1–R-5 已全部关闭；S-1 已采纳，S-2/S-3 保留为非阻塞后续项。

## 阻塞项

| 编号 | 严重度 | 问题 | 依据（编号/文件:行） | 修改要求 |
| --- | --- | --- | --- | --- |
| R-1 | P1 | 配置写接口成功后未输出 `health.config.updated` 结构化日志，无法按设计定位“谁在何时改了哪类配置”。 | 02-tech-design.md §6.4「每次成功写入…并 slog.Info("health.config.updated", "scope", ..., "actor_id", ..., "revision", ...)」、§10 可观测性；`internal/httpapi/handlers_health_config.go:296-307`（`writeHealthConfigVersion` 只回写响应）及 309-604 各写 handler 均无 slog。 | 在配置写成功路径统一记录 scope、actor_id、configVersion；提醒配置单独记录开关与接收人数量。 |
| R-2 | P1 | 健康设置面板没有“提示话术只读预览”，只展示版本号，未达到设计要求的四区之一。 | 02-tech-design.md §4.5「内部四区：…提示话术只读预览…」、§11 S5「HealthSettingsPanel 四区（含只读话术/标准表来源展示）」；`web/src/components/health/HealthSettingsPanel.vue:407-452` 仅指标/排序/自定义/标准范围/提醒五个标签，无话术模板列表。 | 在面板内以折叠只读列表展示 `config.prompts.preview`（版本 + 模板文本），标注只读，不提供编辑。 |
| R-3 | P2 | 优先级保存未限定四个固定分组：请求只要凑满 4 组且组内键合法即可通过，未知 group 的 UPDATE 影响 0 行，仍返回 200，导致该组未保存却无报错。 | 02-tech-design.md §5「年龄分组优先级配置…四组默认顺序」、§7.1「不合法参数 400/422 不落库」；`internal/store/health_config_write.go:161-190` 只校验 `len(groups)==4` 与组内键集合，未校验 `group` 取值与四组齐全。 | 事务内校验 group 只能是 child/young/middle_aged/general 且四组各出现一次，否则返回 `ErrHealthPriorityInvalid`；补对应测试。 |
| R-4 | P2 | 配置写与提醒配置写的管理员角色只在路由层校验，store 事务内没有二次校验，不符合设计的安全约束。 | 02-tech-design.md §6.4「在 handler 入口与 store 事务内双重校验管理员角色」；`internal/store/health_config_write.go:63-89` 等方法只接收 actorID，未查询用户角色；`internal/store/health_reminders.go:139-168` 同样未校验。 | 在 store 事务入口统一校验 actor 为 active 管理员，非管理员返回可映射为 403 的错误；保持 handler 路由校验不变。 |
| R-5 | P2 | 存在未被调用的权限谓词，属于死代码。 | docs/CodingStandards.md §3「删除死代码，不保留…」；`internal/httpapi/health_permissions.go:66-72` `canEditMemberHealthProfile` 仅在定义处出现，未在成员 PATCH 中使用。 | 删除该函数；成员资料权限仍由 `handleMemberPatch` 的 self/admin 判断承担。 |

## 非阻塞建议

| 编号 | 建议 | 依据 |
| --- | --- | --- |
| S-1 | 体重异常提醒的摘要目前显示“体重 xx kg 偏高”，但方向来自 BMI 判定；建议追加 BMI 数值，避免用户误解为体重本身超范围。 | PRD §7.4 体重按 BMI 判定（`docs/prd/PRD-健康信息.md:428-429`）；`internal/health/reminder.go:34-75`、`internal/health/evaluator.go:364-396`。 |
| S-2 | 成员资料补全当前由健康页“去补全”跳到成员编辑弹窗完成，功能可用，但与设计写的 `HealthMemberCard` 内弹窗不一致；可在后续统一为同一弹窗，避免入口绕行。 | 02-tech-design.md §6.1「统一走 HealthMemberCard 的补全资料弹窗」；`web/src/views/HealthView.vue:209`。 |
| S-3 | OpenAPI 未列出通知 `sourceType` 的 `health_reminder` 枚举，前端联调需读代码确认。 | 02-tech-design.md §3.6/§11 S6「OpenAPI 完整」；`internal/httpapi/openapi.yaml` 通知相关 schema。 |

## 复核记录

- 第 1 轮：结论“需修改”，阻塞项 5 个（2 个 P1、3 个 P2），均为可执行的小范围修改，不涉及架构调整。
- 第 2 轮：结论“通过”。R-1 配置写成功统一输出 `health.config.updated`（scope/actor_id/config_version），提醒配置输出 `health.reminder.config_updated`；R-2 设置面板指标区补折叠式话术只读预览（29 条模板，含版本与条件标签），浏览器环境不可用时以接口数据、类型检查与构建验证；R-3 优先级保存校验四组固定键并补未知分组测试；R-4 store 事务入口新增 `requireHealthAdmin`，配置与提醒写方法均二次校验并映射 403，补 store 层测试；R-5 删除未使用的 `canEditMemberHealthProfile`。S-1 已采纳：体重提醒摘要追加 BMI 数值并有单测覆盖。全量 `go test ./...`、`vue-tsc --noEmit`、`eslint --max-warnings 0`、`npm run build` 与 `impeccable detect` 均通过。

## 第 3 轮：独立复核（2026-12-18）

- 输入：PRD `docs/prd/PRD-健康信息.md` v0.5、02-tech-design.md v1.2、04-impl.md、HEAD `7980a57` 全部代码
- 方式：不沿用前两轮结论，逐条对照 DS-1…DS-14 与 PRD §7/§8/§11 阅读实现，并独立执行验证命令
- 独立验证：`go test ./...`（internal/health 0.6s、internal/httpapi 13.3s 全部 ok）、`vue-tsc --noEmit`、`eslint --max-warnings 0`、`npm run build`、`gofmt -l`（无输出）均通过

### 结论

需修改（第 3 轮独立复核）

### 阻塞项

| 编号 | 严重度 | 类别 | 问题 | 依据（编号/文件:行） | 修改要求 |
| --- | --- | --- | --- | --- | --- |
| R-6 | P1 | 其他（实现与已确认口径不符） | 自定义指标正常范围生成规则参数时把上限设为「不含」，值等于上限即判偏高·需关注并触发超范围提醒；与已确认的「两端包含」相反。 | 02 §1.3 A2、§3.5「`[min,max] -> normal`、`>max -> attention/high`」；PRD §7.5「两端包含」；`internal/store/health_config_write.go:549-586`（563 行 `maxInclusive:false`；577-580 行高值 band 从 `max` 起含）；`internal/health/evaluator_test.go:393` 仅用手写 `maxInclusive:true` 的参数，未覆盖写入路径 | 正常 band 改 `maxInclusive:true`，高值 band 改 `minInclusive:false`；补「写入规则→保存→评估」的边界测试（min、max、max+0.1） |
| R-7 | P1 | 完整性缺失（异常分支） | 判定为 `unjudged` 的值被当作异常写入超范围提醒：成人身高（≥19 岁 `no_rule`）、资料不全、年龄不适用、标准表不可用都会发出「需关注」通知，违反「全部不判定不触发」。 | PRD §7.2（`docs/prd/PRD-健康信息.md:467`）、§8.2（`:582`）、AC §11.7（`:779`）；02 §7.3（`:748`「不参与提醒」）；`internal/health/reminder.go:32-41` 只过滤 `normal` 与空等级 | `ReminderAbnormalItems` 过滤 `LevelUnjudged`；补单测：成人身高、缺生日/性别、`age_not_applicable` 不触发，真实异常仍触发 |
| R-8 | P1 | 其他（可观测性缺失） | 设计 §10 事件表中的记录类与拦截类日志整批缺失（`health.record.created/updated/deleted`、`health.record.conflict`、`health.assess.invalid`、`health.metric.unit_locked_rejected`/`delete_rejected`、`health.member_profile.invalid`），D9 的「审计降级靠结构化日志」无法兑现。 | 02 §10（`:807-826`）、D9（`:561`、`:699`）；`internal/httpapi/handlers_health_write.go:463-772` 与 `handlers_health_read.go:30-90` 无 slog；`grep slog\\."health\\.` 仅命中 config/reminder 事件 | 在记录创建/编辑/删除成功、版本冲突、单位锁定与有值删除拒绝、成员健康资料非法处按 §10 字段补 slog（不记录原始数值） |

### 非阻塞建议

| 编号 | 建议 | 依据 |
| --- | --- | --- |
| S-4 | 血糖合理输入范围实现为 1–40，PRD 为 0.5–40，0.5–0.9 的严重低值会被拦下。 | PRD §7.1 合理输入范围（`:452`）；`internal/health/metrics.go:93` |
| S-5 | 提醒投递在 `attempts>=2` 且部分送达时被标为 `failed`，按设计应为 `partial`（状态分支顺序问题）。 | 02 §4.3（`:599`）；`internal/store/health_reminders.go:286-297` |
| S-6 | OpenAPI 未声明通知 `sourceType` 的 `health_reminder` 枚举（第 2 轮 S-3 仍未关闭）。 | 02 §3.6（`:536`）；`internal/httpapi/openapi.yaml:865-896` |
| S-7 | PRD「≥19 岁身高相邻两条下降 ≥1 cm 提示复测」在设计 §4.2.1 H2 与实现中均未落地，需产品确认是否首期做。 | PRD §7.1（`:427`）；02 §4.2.1（`:571`）；`internal/health/evaluator.go:415-443` |
| S-8 | 成员卡片聚合状态把「三项全部未判定」显示为绿色「正常」，PRD 要求未判定不显示状态色点。 | PRD §7.2（`:467`）；`web/src/views/HealthView.vue:131-137` |
| S-9 | 计算上一条记录等级时用的是「当前记录日期前最近身高」，身高变化大时可能误判 improved/consecutive 话术。 | 02 §7.2（`:735`）；`internal/health/evaluator.go:624-643` |
| S-10 | 话术只读预览缺占位符说明与示例，且折叠在「指标」分区内，未按 PRD §7.6 的第 3 区域独立呈现。 | PRD §7.6（`:541`）；02 §4.5、§11 S5；`web/src/components/health/HealthSettingsPanel.vue:467-478` |
| S-11 | 图表话术后端返回空串时仍渲染空段落，成人身高、偏高上等等场景会留一段空白。 | `web/src/views/HealthView.vue:250` |
| S-12 | 04-impl.md 章节编号重复（12/14/15/16），末尾「下一步」仍写 S5/S6 未做，16.5 的条目 2/3 错位到 16.6 之后，与当前实现不一致。 | `artifacts/20261218-health-prd-review/04-impl.md:322-444` |

### 复核记录

- 第 3 轮：结论「需修改」。R-1–R-5 在 7980a57 已修复且本轮复核无回归（配置写日志、话术预览、优先级四组校验、store 管理员二次校验、死代码删除均确认到位）；S-1 已修复；S-2 仍保留（资料补全入口走成员编辑弹窗）。
- 本轮新增阻塞项 R-6/R-7/R-8 均未被现有 44 个健康相关测试覆盖：evaluator 单测使用手写规则参数绕过了写入路径；提醒单测只覆盖摘要格式；日志缺失无测试可断言。
- 交付物完整性说明：`artifacts/20261218-health-prd-review/` 缺 01-prd.md，PRD 实际位于 `docs/prd/PRD-健康信息.md` v0.5，本轮按该文件复核；建议补齐 01 产物或链接以保持阶段产物可追溯。
- 轮次：本门第 3 轮仍未通过，按 `references/workflow.md` 停止，等用户决定：a) 修复 R-6/R-7/R-8 后做定向复审；b) 仅修 R-6/R-7 并把 R-8 降级为后续项；c) 接受现状进入 G3（不建议，R-7 违反 AC §11.7）。

## 第 3 轮定向复审：R-6 / R-7 / R-8（2026-12-18）

- 复审范围：04-impl.md §17 与工作区 diff（`internal/store/health_config_write.go`、`internal/health/reminder.go`、`internal/health/reminder_test.go`、`internal/httpapi/health_s5_test.go`、`internal/httpapi/handlers_health_write.go`、`internal/httpapi/handlers_health_config.go`、`internal/httpapi/handlers_family.go`）
- 复审方式：逐项核对实现、边界条件与测试覆盖；独立执行 `go test ./... -count=1`（全部 ok）与 `gofmt -l internal cmd migrations`（无输出）

### 结论

通过（第 3 轮定向复审；R-6/R-7/R-8 全部关闭）

### 逐项复核

| 编号 | 复核结果 | 证据与核验要点 |
| --- | --- | --- |
| R-6 | 关闭 | `customRangeParams` 同时填写上下限时正常 band 为 `maxInclusive:true`、偏高 band 为 `minInclusive:false`；仅填上限时正常 band 同样 `maxInclusive:true`、偏高 band `minInclusive:false`，等于上限归正常，符合 02 §1.3 A2、§3.5 与 PRD §7.5「两端包含」。`TestHealthCustomMetricRangeIncludesBounds` 覆盖创建/写入规则→`/health/assess` 路径的 60.0、100.0 正常与 59.9、100.1 需关注（方向 low/high）四个边界点，通过。 |
| R-7 | 关闭 | `ReminderAbnormalItems` 过滤 `LevelUnjudged`，与 PRD §7.2/§8.2/AC §11.7「全部不判定不触发」及 02 §7.3「不参与提醒」一致。`TestReminderAbnormalItemsSkipsUnjudged` 验证成人身高 `no_rule` 不进入提醒、真实 `recheck/low` 仍保留，通过。 |
| R-8 | 关闭 | 补齐 §10 事件：`health.record.created/updated/deleted`（actor_id、member_id、record_id、record_date、version、changed_keys、duration_ms）、`health.record.conflict`（base_version、latest_version、overlap_keys，覆盖版本冲突、同日已存在与删除冲突）、`health.assess.invalid`、`health.metric.unit_locked_rejected`、`health.metric_delete_rejected`、`health.member_profile.invalid`；字段名与 §10 对齐，未记录原始健康数值；幂等重放命中缓存时不执行写闭包，不会重复打印 created/updated 日志。 |

### 非阻塞建议与非本轮项

- S-4…S-12 未在本轮修复，不影响 G2 结论；建议在测试阶段或后续迭代按产品优先级排期，其中 S-7 需领域专家确认首期是否实现。
- 本次变更均为后端与测试文件，未触及 Web UI，不触发 `impeccable` 检查。

### 下一步

G2 通过，进入测试专家阶段：编写 `05-test-plan.md`、执行测试并产出 `06-test-report.md`，随后由领域专家做 G3 终验。
