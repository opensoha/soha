# 后端质量验收

同仓 Go 源码验证使用根 `go.work` 和 `scripts/source-workspace.py` 的整洁性检查，
保留 test/race/vet/复杂度/漏洞/lint/构建入口；对外声明依赖与分发另以 `GOWORK=off` 验证。
Web/Midscene 不成为普通 Go 测试依赖。公开协议仍由 `contracts/` 所有，无协议变更不改 SDK/生成物。

本机 `make test/lint/build` 自动检查容量；工作区 npm 脚本由本机 script-shell 接入。本机按 PATH 直接调用 go/npm/docker 的有限命令同样自动接入；其他工具或临时命令的本机验证通过 `opensoha-verify run -- <原验证命令>` 执行，复用统一工具缓存并在前后检查容量。
本地 Docker 验证使用 `opensoha-verify image -- <原 build 参数和 context>`，由工具管理临时 tag 和清理；
正式发布构建保持原入口。未安装命令时使用 `python3 scripts/local-verify.py`。
处于 OpenSoha 工作区时，操作与保护边界见其 `docs/workspace-checkpoints/local-verification.md`；独立克隆保留本仓验证入口。
`python3 -m unittest discover -s scripts -p "test_local_*.py"` 验证缓存、归属、容量与失败清理保护。

运行 `python3 scripts/test-runner.py plan --json` 查看变更命中的 CI 任务和本地命令。
`python3 scripts/test-runner.py run --jobs 2 --json` 在同一次缓存保护会话内默认并行运行可用的
Go lint、Go 测试、Web lint、类型检查和 Vitest。`--jobs 1` 串行执行同一批命令。
默认使用上游 `main` 和 `HEAD` 的共同基点，依次查找本地的 `opensoha/main`、`origin/main`
和 `main` 引用。可用 `--base HEAD` 仅检查当前工作树，也可用 `--go-package` 和
`--web-test` 缩小本地测试范围，例如
`python3 scripts/test-runner.py run --base HEAD --go-package ./internal/application/... --jobs 2`。
本地 Go lint 沿用该实际基点和与 PR 相同的 gofmt、`golangci-lint --new-from-patch` 规则，
检查已提交、已暂存、未暂存及未忽略的未跟踪 Go 变更，使用已安装的 golangci-lint v2.14.0。
`make lint` 仍是全仓审计。输出列出本地未执行的 CI 任务，完整门禁由 CI 执行。

`python3 scripts/run-deletion-integration.py` 复用已有 deletion-integration 测试，
创建独立 pgvector:0.8.5-pg18-trixie 容器，动态127.0.0.1端口、run label/ID/image验证、
独立 test-only账号，实际 `-race -count=1 -json` 运行父测试及16个必要子场景。
finally只清理核对归属的精确容器，绝不复用/清理开发 PG。
`.tmp/quality/deletion-test.json` 和 manifest 记录实际 core SHA、环境、运行/清理结论。

`python3 scripts/run-deletion-integration.py --identity --output .tmp/quality/identity-test.json`
复用同一隔离环境，执行真实密码登录、两用户/两会话、撤权/刷新、旧版令牌兼容及
Core HTTP 会话/消息/任务读取的六个必要子场景。没有权限的当前身份返回 403；旧授权版本
返回 401；历史仍保留。证据检查使用 `check-go-test-evidence.py --identity`，不接受跳过。

`python3 -m unittest discover -s scripts -p 'test_go_test_evidence.py'` 验证 no-skip 反例；
`check-go-test-evidence.py <json> --exit-code <actual>` 不以包PASS代替目标运行，拒绝空结果、
无run、skip/fail、损坏JSON、缓存、缺子场景、非零退出和不完整结束。CI继续使用既有PG service。

`python3 scripts/run-deletion-integration.py --kubernetes-import --output .tmp/quality/kubernetes-import-test.json`
复用同一归属保护，在tmpfs隔离PG执行workload/CR导入的9个必要子场景：幂等、UID替换回滚、
管理权不升级、保留metadata、授权目标替换竞态、跨namespace、native归属冲突、CRD区分/共享观察、
legacy缺UID冲突。`check-go-test-evidence.py --kubernetes-import`拒绝任何遗漏或skip；
deletion-integration CI同步执行此父测试，上传原始Go JSON。资源读取是替身，不算真实集群接入。

状态机用例位于 `internal/application/execution`，取消需要runtime确认，超时/重试/迟到回调
沿用已有行为。Agent fake runner race 与真实 runner/cluster分别报告；不因假控制平面PASS宣布上线。
HTTP黑盒/真实UI归 Web real入口；数据库与持久化冲突/副作用归本仓，不让Web直接SQL。

安全和OCR的实际用法见 [OCR与信任边界](../.agents/skills/soha-security/references/ocr.md)。

## 真实代理内核隔离门禁

完整 Core 验收取普通 `go test ./...`、`go test -race ./...` 与此必需门禁的并集。
两个真实内核测试文件使用 `soha_native_integration` tag；`make test` 只验证 host unit 层。
CI、同源 consumer 检查和 release 均执行隔离门禁，不能以普通 Go 测试通过代替。

```bash
mkdir -p .tmp/quality
opensoha-verify run -- python3 scripts/run-proxy-native-tests.py --sdk-mode source --out .tmp/quality/proxy-native-source.json
```

输出路径须尚不存在；receipt 和同名前缀的准备日志、原始 Go JSON/错误日志记录本轮源码摘要、
SDK 身份及清理结果。`source` 使用根 `go.work` 的同源 SDK；`declared` 使用 `GOWORK=off`，
验证无 replace 的声明版本及 checksum。release 分别验证两种身份，不相互替代。
固定外部 Core 输入没有这两个测试文件时，consumer 报告明确记录不适用；仅缺一个文件则失败。

helper 在 Linux amd64 Docker 中准备 Go 1.27.4 和固定三内核，下载、编译结束后才执行
`-race -count=1 -json`：TCP/UDP 使用本轮独占 internal `172.16/12` bridge，parser 使用
`network=none`。不发布端口、不使用 host network、不挂载宿主目录或 Docker socket。
测试仍保护 `10.0.0.0/8`，不依赖或改变宿主网络；23 个数据面和3个 parser 终端子测试及其
全部父项必须实际 run/pass，遗漏、skip、缓存、非零退出均失败。

默认仅接受本机 Docker。已授权的远端隔离验证须显式传 `--allow-remote-docker`，并满足既有
远端容量与归属保护；CI/release 不允许此例外。资源按本轮 label 和精确容器、镜像、网络 ID
清理，身份不符会失败并保留交接信息。此用例不证明真实 VPN、硬件、站点或发布验收通过。
离线反例入口为 `test_proxy_native_tests.py`、`test_proxy_test_engines.py` 与
`test_go_test_evidence.py` 的 unittest discover。

## 专用真实验收环境

`scripts/quality-lab.py` 仅用于明确获准的专用 middleware 环境，不复用开发库或用户认证。
工作区 Web 先执行 `npm run build`，再按顺序运行：

```bash
python3 scripts/quality-lab.py build
python3 scripts/quality-lab.py cluster
python3 scripts/quality-lab.py start
python3 scripts/quality-lab.py provision
python3 scripts/quality-lab.py seed
python3 scripts/quality-lab.py test --mode direct --role readonly
python3 scripts/quality-lab.py test --mode direct --role writer
python3 scripts/quality-lab.py test --mode agent --role readonly
python3 scripts/quality-lab.py test --mode agent --role writer
python3 scripts/quality-lab.py test --mode direct --role writer --flow
python3 scripts/quality-lab.py test --mode agent --role writer --flow
```

build 使用 npm pack 的 contracts 产物、临时 modfile 和真实 Core/Agent Dockerfile；
正式依赖 pin 不变。cluster 使用已核实的固定 K3s 镜像、新卷和远端回环动态端口，
middleware 的 SSH 入口需已存在；不修改 SSH、全局工具或 host sysctl。
provision 创建四个角色/用户及精确 cluster 的 scope grant/ABAC 策略，Agent 仅允许 CRD 删除动作，
Kubernetes RBAC 仅授予定义读取/删除及节点/命名空间读取，不挂载 Docker socket。

`.tmp/quality-lab/private.json` 和环境/证书文件仅本机 0600，目录 0700。脚本通过进程环境传入
登录密码，结果 manifest 不含凭据。禁止打印或上传该目录。`seed` 创建本次 CRD/实例并记录 UID；
Git/Docker忽略该私有目录，源码打包另外无条件排除所有`.tmp`，避免认证进入构建输入。
认证API及Kubernetes请求拒绝重定向；测试包装器拒绝缺失、旧结果、skip或身份不符的manifest。
每次 `test` 按 lab runId 的哈希生成合法 `SOHA_E2E_TASK_ID`，并生成新的 `SOHA_E2E_EXECUTION_ID`；
仅消费 Web `test-results/tasks/<taskId>/<executionId>/run-manifest.json`，不删除或读取全局及其他执行的报告。
manifest 的 taskId/executionId 必须匹配本次调用，真实 runId、环境、源码与用例结果校验继续保留；
报告隔离不改变专用 lab 的资源归属或允许共享可变环境并行执行。
同名替换使用 Kubernetes UID precondition，校验 run/id/UID 不符就拒绝。flow 会删除本次 CRD，
所以验收成功后不能直接重跑同一 lease；先核验旧对象已消失，再准备新的专用 lease。
环境保留供后续验收，停止或移除时仍须核对完整容器 ID/run label/镜像和精确卷归属。
`python3 scripts/quality-lab.py stop` 按上述身份校验销毁本次独立环境和隧道；
停止后状态不可复用，新建前仅归档无凭据结果并移除本次私有目录，不清理共享工具缓存。

`python3 -m unittest discover -s scripts -p test_quality_lab.py` 验证状态/归属反例。
这些测试和新环境不证明已发布 SDK 组合或 GitHub CI 通过。

## 外部知识来源的权限上限

`python3 scripts/run-deletion-integration.py --knowledge --output .tmp/quality/knowledge-test.json`
包含原有检索/版本场景，以及 external_import_scope 的缺省 owner、显式 reader 和显式空授权。
证据必须包含 12 个指定父/子项、无跳过且容器清理 PASS；检索和引用分别验证，
远端 public 文档不能越过 Core 保存的 importPolicy。抓取 loader 是替身，数据库与生产
ingestion/检索/引用路径是真实执行；此验证不算外部 fetch、真实 Embedding 或来源编辑撤权验收。

## Inactive environment service reference candidates

`python3 scripts/run-deletion-integration.py --service-reference-candidates --output .tmp/quality/service-reference-candidates.json`
uses this run's disposable tmpfs PostgreSQL, uncached race-enabled Go JSON and
`check-go-test-evidence.py --service-reference-candidates`. All 18 required descendants
(including five context-drift cases) must run and pass without skips. The suite checks
persistence/recovery, binding and candidate CAS, delete/recreate ABA, concurrency,
transactional reauthorization, source deletion/consumer cleanup and application
cascade isolation. Candidate records do not activate references or modify runtime
targets. Database proof is separate from real Kubernetes/Agent or publication acceptance.

## Manifest Plan 任务归属与控制权

`python3 scripts/run-deletion-integration.py --manifest-control --output .tmp/quality/manifest-control.json`
复用 `TestDeliverySnapshotWithPostgres` 的隔离 PG18、无缓存 race 与所有权清理入口，
严格要求 `publication-operation-context` 及其原子回滚、上下文恢复/幂等、约束/歧义拒绝、
旧独立任务兼容四个子场景实际 run/pass，无 skip。父测试还执行原根 CR 与迁移基线场景。
`python3 scripts/check-go-test-evidence.py <log> --exit-code 0 --manifest-control`
只验真实 Go JSON，不以包通过代替场景证据；CI 对同一 Manifest 日志追加此检查。
本检查不代表真实 K8s 发布或混合 Core/Agent 现场验收。
