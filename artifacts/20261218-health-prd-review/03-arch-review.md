# 评审记录：G2 实现 review（健康信息模块）

- task-id：20261218-health-prd-review
- 评审角色：架构师
- 被审产物：02-tech-design.md、04-impl.md、S0–S6 全部提交（9475863…cb284f4）
- 日期：2026-12-18
- 轮次：第 2 轮 / 最多 3 轮

## 结论

通过（第 2 轮复核）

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
