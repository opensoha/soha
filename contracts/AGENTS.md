# Soha Contracts 组件入口

## 所有权与规则入口

- 本目录是主仓 `contracts/` workspace，也是公开 OpenAPI、JSON Schema、生成 SDK 和兼容性基线的真实源；源契约先于生成物，不手改 `gen/` 下生成 DTO。手维护例外以本组件 skill 为准，不扩大例外范围。
- 先读取主仓 `../AGENTS.md`；已确认外层 OpenSoha 工作区时按实际位置读取其协作入口，不假定隔离 worktree 的父目录就是工作区。开发技能真实源位于主仓 `.agents/skills/`；发现链接不代表已加载，按需读取对应技能，不初始化额外源码仓库或规划工具。
- 实现或实质审查前读取 [soha-contracts](../.agents/skills/soha-contracts/SKILL.md)，再按任务读取 README、COMPATIBILITY、相关源契约、fixtures 和实际生成/兼容性入口。只读查询按需定位；已读且未变化的内容可复用，交接缺少关键约束时补读。

## 变更边界

- 修改前明确公开行为、数据所有者、副作用、权限/范围、错误/状态和直接消费者。字段兼容不等于分页、删除、取消或重试语义兼容。
- 私有实现接口与页面展示模型留在所属组件；消费者局部视觉或内部重构不自动要求修改 contracts。不得复制业务逻辑或依赖其他组件的私有内部包。
- 先改 OpenAPI/Schema 源，再按现有入口生成、检查差异和兼容性，最后按依赖方向更新受影响消费者。计划和技能不等于额外发布或跨仓修改授权。
- 现状证据与目标规范分别核对；历史快照不自动证明新契约有效。兼容性基线、consumer 固定版本与公开版本只有明确原因及验证证据时才调整，不能为消除失败重写基线。

## 验证与交付

- 依赖从主仓根目录以唯一根 `pnpm-lock.yaml` 执行 `pnpm install --frozen-lockfile`，不创建子目录 lockfile。组件主入口为 `pnpm --filter @opensoha/contracts run test`（在根目录执行）；公开契约修改执行兼容性和[根 CI](../.github/workflows/contracts-ci.yml)的完整 consumer 矩阵，不在本文件复制一个可能过期的消费者数量。
- 同提交源码验证使用 `pnpm --filter @opensoha/contracts run check:consumers --internal-source`，分别检查 Core 根、`web/`、`cli/`、`agent/` 与 `skills/`，不证明 SDK 已发布。六个固定消费者保留原 manifest/lock 的 `--declared` 结果；候选阶段 Core/CLI/Agent 使用已迁移的 Root `internal-source`，Web/App/Skills 使用固定外部源码的 `candidate-source`。Go 新旧 module identity 不同，不能将同提交结果记成固定旧消费者加新 SDK 的兼容证明；外部 checkout 必须位于源码 workspace 之外。
- 固定组合从 `compat/consumer-revisions.json` 选择提交，缺少或无效版本必须失败；手动选择 latest 的集成检查独立报告，不替代固定组合验收。记录实际 contracts/consumer SHA，而非只记录分支名。
- 缺少 consumer、工具或发布依赖时报告验证缺口，不用临时替换掩盖缺失。区分通过、失败、跳过、未运行；生成成功、编译成功、运行行为及发布验收不是同一结论。
- 协作说明修改仅检查元数据、引用、内容一致性和差异，不无故重新生成 SDK 或运行 consumer。工作流/脚本修改执行相关正反例与适用 CI；相关代码、依赖和环境不变时复用成功证据。
- 保留用户未提交改动，仅提交任务所属变更；不自动合并 PR、发布包或移动公开标签。

- 测试与审查的证据边界见 [testing reference](../.agents/skills/soha-contracts/references/testing.md)；安全/OCR专项按需读取[主仓 soha-security](../.agents/skills/soha-security/SKILL.md)；组件共用主仓源码，外部消费者的原有门禁仍独立保留。

## Graphify

- 本组件使用[主仓图谱与工作区协作入口](../AGENTS.md#graphify)，图谱位于主仓 `graphify-out/`，不维护组件独立图。
- 结构变化稳定后按主仓入口显式刷新；普通文案、局部样式不自动建图。缺少图谱或工具时查源码并说明缺口，不要求恢复旧仓目录；失败先诊断，不默认 `--force`。
