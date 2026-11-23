# Web 验收入口

先按改动影响选择入口：开发迭代由实现者定向自测，独立测试和只读审查在约定功能批次完成、准备正式提交/合入或用户明确要求时执行。局部文案、样式和页面调整不默认跑全量 Vitest、Playwright 或稳定性重复测试；真实 CI、共享边界、架构、依赖和发布门禁仍按阶段保留。

依赖在主仓根目录执行 `npm ci && npm run check:workspace`（`web/` 通过 `file:../contracts` 使用同提交 SDK）。下表命令在 `web/` 执行（本机统一经 `opensoha-verify run --`）：

| 范围                                                      | 入口与边界                                                                                                                                                                                                                                                                                                                                                                    |
| --------------------------------------------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| Feature Map 定位（口语地标 / 操作流 / 路由 / 规格 / CLI） | `npm run feature-map -- --query <口语控件名\|操作流\|界面名\|路由>` 或 `npm run feature-map -- --changed <path...>`；串联 `docs/feature-playbooks.json`（28 个源码锚点锁定的 UI 地标 + 17 条用户操作流）与 AST 路由索引，变更后执行 `npm run update:feature-map`，CI 由 `npm run check:feature-map` 强制零漂移                                                                |
| 单命令合成浏览器闭环（防旧 `dist` + 证据回执）            | `npm run verify:browser -- --changed <path...>`（或 `--git-changed`、`--query <词>`、`--spec e2e/ui-mock/<spec>.spec.ts`）；自动比对 `.tmp/build-stamp.json`（源码 `HEAD` + `dirtyPatchDigest` 与 `dist` 产物摘要），仅缺失或过期时重编（`--no-build` 遇旧产物直接拒绝），分配隔离 `SOHA_E2E_TASK_ID` 并生成 `evidence-summary.md`                                            |
| 动态交互探针与本机真栈联调（无 `.spec.ts` / 后端日志）    | `npm run probe:browser -- --flow <flowId>`（或 `--url /... --step clickRole:button:...`；真栈传 `--base-url http://127.0.0.1:5173 --api-server http://127.0.0.1:8080 --collect-logs`）；自动串联 `smoke-local-cli.py` 预检、默认拦截写接口与外域请求、脱敏日志，在 `.tmp/probes/<probeId>/` 输出 `probe-summary.md` 与 `.spec.ts` 脚手架（不替代一次性容器 `test:flow:real`） |
| 相关单元/组件行为                                         | `npm test -- <spec-path>`；确认实际收集目标用例，零匹配不算通过                                                                                                                                                                                                                                                                                                               |
| 相关源码 Lint                                             | `npm exec --no -- eslint <changed-path> --max-warnings=0`（单文件触发架构、原生 `Table`、非 UI `.css` 与受限 `antd` 导入守卫）                                                                                                                                                                                                                                                |
| E2E 源码/fixtures 改动                                    | `npm run typecheck:e2e`，再选相关 specs；guard 行为变更加 `npm run test:guards`                                                                                                                                                                                                                                                                                               |
| 适用的完整浏览器回归                                      | `npm run typecheck:e2e && npm run check:feature-map && npm run test:guards && npm run test:e2e`                                                                                                                                                                                                                                                                               |

缺浏览器时从 `web/` 执行一次 `npx playwright install chromium`。`npm run test:e2e:stable`（连续 3 次、`retries=0`）用于建立稳定性证据或排查抖动，非每轮必跑。Vitest 排除 `e2e/**`；普通 Playwright 仅收集 `ui-mock/` 与 `visual/`，不加载 Midscene。

## 并行与环境所有权

所有 npm 浏览器入口经 `scripts/run-e2e.mjs` 在加载配置前申请端口与目录资源：设置 `SOHA_E2E_TASK_ID`（1–64 位字母数字/下划线/连字符，首位字母数字）后自动生成 `SOHA_E2E_EXECUTION_ID` 并动态分配 loopback 端口（也可显式设 `SOHA_E2E_PORT` 1024–65535，占用即失败，`strictPort` 不复用他人服务）。不接受低层 `--config/--reporter/--output` 覆盖；`--list` 仅列用例、不建目录不占端口。

```sh
# 单任务定向执行（或直接使用 npm run verify:browser -- --spec e2e/ui-mock/baseline.spec.ts）
rtk proxy env SOHA_E2E_TASK_ID=task-a opensoha-verify run -- \
  npm run test:e2e -- e2e/ui-mock/baseline.spec.ts

# 单验证租约内双进程并行（最多 2 个浏览器并发，其余排队）
rtk proxy opensoha-verify run -- npm run test:e2e:parallel -- \
  task-a=e2e/ui-mock/baseline.spec.ts task-b=e2e/ui-mock/crd.spec.ts
```

报告根为 `test-results/tasks/<taskId>/<executionId>/`（已存在时拒绝复用；未设 `SOHA_E2E_TASK_ID` 时使用 checkout 独占锁兼容旧 4179 串行路径）。mock 数据与会话在每测试独立 context 内且严格限制访问本次 loopback origin。锁位于系统临时目录 `soha-e2e-<uid>/`；异常残留锁须核实 owner PID 与子进程已结束后按准确路径恢复，严禁按前缀批量删锁或杀进程。修改并行/生命周期入口本身时，定向运行 `node scripts/check-e2e-parallel.mjs` 与 `node scripts/check-e2e-lifecycle.mjs`。

## 浏览器覆盖与证据范围

- **基线与合成交互**：`baseline.spec.ts` 覆盖集群列表、Deployment 命名空间深链、非空 `#root`、fatal console、网络失败与 missing mock 拦截；`guards.spec.ts` 覆盖未知 endpoint、错误 namespace、空 root 与外部 origin 反例。CRD 目录等 **ui-mock** 用例独立验证鼠标/键盘、删除 UID 确认、重试与防重复提交，但不替代服务端真实权限或 Kubernetes 删除验收。
- **几何与多视口**：`visual/catalog.spec.ts` 覆盖 light/dark、多断点宽度（1440/1280/990/714/390/320）、长名称、人工遮挡检测与原生 popup/select 语义；允许局部表格滚动，禁止全页水平溢出与操作遮挡。候选截图不构成自动设计签收。
- **审查回执（`evidence-summary.md`）**：合成 `ui-mock`/`visual` 运行结束后自动在本次报告根生成 `evidence-summary.md`，汇总源码与 `dist` 摘要绑定状态、命中的 Feature Map 路由/中文页面名/权限键、Mermaid 路由与变更/异常 API 状态流转图，以及 `0` fatal/network/missing-mock 统计与截图附件索引，供人工审查直接核对行为与意图。

## 真实目标

`npm run test:api:real` 与 `npm run test:flow:real` 使用 `playwright.real.config.ts`，不启动 mock。`SOHA_E2E_TARGET_FILE` 缺失或校验不通过时写 `BLOCKED` 并失败：

- `mode`: `e2e-direct` / `e2e-agent`；`baseURL` 匹配本次专用 Docker 容器 loopback 端口；`disposable: true`、唯一 `runId`（跨角色/alias 互斥，直连与 Agent 分两次独立环境）、完整 `containerId` / `imageDigest`、`approvalId`。
- `sources.web/core/contracts`（Agent 模式另含 `agent`）：精确 40 位 commit 与 64 位 `artifactDigest`，须与可信环境提供者写入的容器标签 `soha.test.<name>-sha` / `soha.test.<name>-artifact` 一致。
- `role`: `readonly` / `test-writer`，凭据经显式 `SOHA_E2E_*` 环境变量传入，UI 登录后独立读取服务端 permission snapshot 核验；负向删除与 UI 写入另需专用集群预建 CRD `lease: {runId,id,uid}` 及 `SOHA_E2E_MUTATIONS=1`，异常时保留精确 lease 供核验 UID 清理，会话单次使用后注销销毁，无 `storageState` 或认证后门。

## Midscene

仅 `npm run test:e2e:ai` 启动 `playwright.ai.config.ts`。未设 `SOHA_AI_ENABLED=1` 记 `NOT_RUN`；启用时须具备本任务授权的 `SOHA_AI_APPROVAL_ID`、`SOHA_AI_ALLOWED_HOST`、`SOHA_AI_MAX_CALLS`（`1..12`）及 `MIDSCENE_MODEL_BASE_URL/API_KEY/NAME/FAMILY`（缺配置记 `BLOCKED`）。模型端点仅限精确 HTTPS host，经本地预算代理隔离真实 key（单次 60s、上限 12 次/20MiB、缓存关闭、保持原生控件与新 tab 语义），仅操作合成页面并由 locator/API/几何断言独立复核；费用未配置时标 `UNKNOWN`，保留上游依赖审计结论。

## 证据与 CI

`run-manifest.json` 记录 `taskId`/`executionId`、源码 commit/`dirtyPatchDigest`、模式与用例结果。真实模式关闭截图/trace 并在 worker 启动前设置 `PLAYWRIGHT_NO_COPY_PROMPT=1`（由 `npm run check:auth-artifacts` 反例验证失败快照不含密码 canary；升级 Playwright 时须重跑反例）。`test-results/`、`.tmp/`、`.auth/` 不入库，原始认证/trace/HAR 不上传公共 artifact（真实环境可由 Core [quality-lab 入口](../../docs/testing.md) 准备）。增强 `quality-ai.yml` 仅限 `main` 手动 dispatch、受保护 `quality-ai` 环境与匹配 `SOHA_APPROVED_AI_SHA`，无自动收费触发。

来源：[Playwright配置](https://playwright.dev/docs/test-configuration)、[Midscene官方集成](https://midscenejs.com/integrate-with-playwright)。
