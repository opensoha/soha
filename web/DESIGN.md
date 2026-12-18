# OpenSoha Web 前端设计系统与架构规范 (`DESIGN.md`)

> 本文档为 OpenSoha 控制台前端（`soha/web/`）的权威视觉与交互设计规范，由 OpenDesign 系统参数、锁定交互原型与 OpenSoha 真实代码架构合并裁定而成。开发与视觉重构须同时遵循 [AGENTS.md](./AGENTS.md)、[soha-design](../.agents/skills/soha-design/SKILL.md) 与 [soha-frontend](../.agents/skills/soha-frontend/SKILL.md) 协作边界。

---

## 00. 文档定位、现状基线与实施边界

1. **技术基线**：`soha/web` 基于 React 18 + Vite + **Ant Design 6** 构建，由 [main.tsx](./src/main.tsx) 挂载单一 `ConfigProvider`，并以 [app-theme.ts](./src/theme/app-theme.ts) 作为 Ant Design Theme Token 与 `--soha-*` CSS 变量的唯一真源（`package.json` 不引入 Tailwind CSS、Framer Motion 或外部图标动画脚本库）。`@ant-design/x`、`XRequest`、`@ant-design/x-markdown` 与 `@ant-design/charts` 已彻底从依赖清单与源码中移除：AI/Markdown 复用 `packages/chat-ui`（`@opensoha/chat-ui`，基于 `@base-ui/react`，零 `antd` 依赖，由 Web 与桌面端共享，含 `ChatMarkdown` 替代原 Helm `ChartReadme`）与 [stream.ts](./src/features/copilot/workbench/stream.ts) 等原生 `fetch`/SSE 流，概览与计算指标图表统一采用 `@visactor/react-vchart`。`antd` 6 为当前保留基线，任何脱离 `antd` 的依赖迁移均需单独授权。
2. **基线落地状态**：
   - [app-theme.ts](./src/theme/app-theme.ts) 与 `web/DESIGN.md` 已对齐为 **`28 × Antd 6`（Geist 28 极简锐灰阶梯/文字/边框 + 阿里云 / Ant Design 6 官方蓝主色）** 色彩体系（Light 画布 `#F4F4F4` / 卡片 `#FFFFFF` / 主色 `#1677FF`；Dark 画布 `#000000` / 卡片 `#0A0A0A` / 主按钮 `#1668DC` / 链接 `#3C89E8`）与**六栏全悬浮不透明卡片网格**；[app-layout.tsx](./src/layouts/app-layout.tsx) 与 [dual-rail-sidebar.tsx](./src/layouts/dual-rail-sidebar.tsx) 锁定为第 1/2 栏永久收起双轨（`collapsedWidth={128}`、`54px + 54px` 悬浮卡，已内建 `is-immersive-fullscreen` 与 `.soha-immersive-exit-pill`），全局 CSS 已清零非 `none` `backdrop-filter: blur(...)` 与历史 `#364fc7` 兜底，第 4 栏统一使用声明式 `<SplitInspector>`（`openSplitCard`/`closeSplitCard` 指令式兼容壳已移除）。
   - 所有业务功能改动保持既有 API、DTO、Query/Mutation 契约、权限守卫、路由参数与分页契约不变。`web/DESIGN.md` 为**唯一视觉真源**（色彩、字体字号、六栏尺寸与断点）；`soha-design` 负责交互语义与数据真实性，`soha-frontend` 负责工程架构与组件边界。
3. **组件复用原则**：
   - 所有标准资源列表复用 `AdminTable`（仅在合适场景下复用 `ManagementDataPage`），K8s 全量不分页虚拟滚动列表复用域内 `KubernetesResourceTable`（位于 `src/features/platform/shared/kubernetes-resource-table`），既有的 `ManagementQueryPanel` 维护页保留原有查询行为直至经授权改版迁移，严禁为追求外观手写非受控原生 `<table>`。
   - 第 4 栏分栏与第 5 栏实时会话必须依托既有宿主 `SplitCardDrawerHost` 与 `RealtimeSessionDockProvider` 扩展实现。

---

## 01. 核心设计理念与“全悬浮四卡同色”

1. **六栏全悬浮卡片网格（当前启用 1–5 栏，第 6 栏预留）**：页面按“左双轨 + 中主卡 + 右按需分栏/停靠 + 最右预留工具窄轨”的六栏对称骨架组织。所有可见卡片浮于统一画布之上，依靠 `8px–10px` 画布间隙、细描边与浅层投影自然分隔，避免老式侧栏深色拼接的割裂感：

| 栏位    | 位置                    | 目标宽度 / 形态                                   | 对应宿主 / 组件                                  | 当前状态            |
| :------ | :---------------------- | :------------------------------------------------ | :----------------------------------------------- | :------------------ |
| 第 1 栏 | 最左侧                  | 固定 `54px` 窄轨                                  | `DualRailSidebar`（主工作台轨道）                | 已启用              |
| 第 2 栏 | 左侧内侧                | 固定 `54px` 窄轨（永久收起）                      | `DualRailSidebar`（上下文图标轨道）              | 已启用              |
| 第 3 栏 | 中部主区                | 弹性 `1fr`                                        | `.soha-content` / `<Outlet />`（工作台主内容卡） | 已启用              |
| 第 4 栏 | 右侧内侧                | 默认 `400px`（交付 `440px`）/ 可扩 `56%` / `full` | `SplitCardDrawerHost`（详情分栏）                | 按需启用            |
| 第 5 栏 | 右侧外侧或底部          | 右 `388px` / 底 `300px`（`180px–56vh`）           | `RealtimeSessionDockProvider`（实时会话停靠坞）  | 按需启用            |
| 第 6 栏 | 最右侧（第 4/5 栏之外） | 规划 `54px` 对称工具栏窄轨                        | 暂未实现（预留占位 `0px`）                       | **预留 / 暂未启用** |

2. **四卡同色（Uniform Card Surface，覆盖全部可见顶层悬浮卡片）**：
   - **已锁定默认规范（2026-12-16 确认，`100%` 不透明）**：第 1、2、3 栏、第 4 栏分栏、第 5 栏停靠坞以及**未来启用的第 6 栏右侧工具栏轨道**全部采用 **`100%` 不透明 `--soha-paper`**（Light `#FFFFFF` / Dark `#0A0A0A`），**关闭 `backdrop-filter: blur`**，以确保高密度 K8s YAML、Pod 实时日志与长表格的最高文字对比度，同时避免多块大尺寸高斯模糊面板在低配设备上引发 GPU 合成掉帧。
   - **未启用扩展槽**：`--soha-panel-surface` 仅作为代码内保留的未启用变量扩展槽；若未来特例启用，也必须保证所有可见顶层栏位同参数同步切换，禁止左右轨道与主卡材质不一致。
3. **单色骨架 + Antd 6 官方蓝主交互**：表面、边框、侧栏、全局图标、次级按钮、悬停气泡、Toast 与未展开会话角标均维持 Geist 28 极简中性骨架；**阿里云 / Ant Design 6 官方蓝**聚焦用于实心主按钮（CTA）、品牌 Logo、一/二栏激活导航、键盘聚焦环、关键链接与三色流场；红/琥珀/绿严格限制在状态语义指示。

---

## 02. 色彩系统与 `--soha-*` Token 映射

本规范采用 **Geist 28 极简锐灰表面/边框/文字阶梯** 搭配 **阿里云 / Ant Design 6 官方蓝主色**，并将原本复用 `--primary` 的提示浮层（Tooltip / Toast / 未展开会话角标）拆出独立中性反转色 `--soha-tip-bg` / `--soha-tip-ink`，避免主色切蓝后黑色浮层也跟着染蓝；同时在暗黑模式下将链接与子导航激活文字提亮至 `#3C89E8` / `#65A9F3`，确保深黑底上的可读对比度，全部映射到 [app-theme.ts](./src/theme/app-theme.ts) 的 `--soha-*` 体系：

### 2.1 核心表面与交互色板（`28 × Antd 6`：Geist 28 阶梯边框 + 阿里云/Antd 6 主色）

| 设计语义     | 目标 `--soha-*` 变量         | Light 模式                        | Dark 模式                        | Ant Design / 业务映射用途                                                  |
| :----------- | :--------------------------- | :-------------------------------- | :------------------------------- | :------------------------------------------------------------------------- |
| 画布底层     | `--soha-bg-wash`             | `#F4F4F4`                         | `#000000`                        | 应用全屏底层画布与卡片间隙底色                                             |
| 卡片纯底     | `--soha-paper`               | `#FFFFFF`                         | `#0A0A0A`                        | 四卡同色主表面、弹窗与抽屉背景 (`colorBgContainer` / `colorBgElevated`)    |
| 槽位底色     | `--soha-slot`                | `#FAFAFA`                         | `#161616`                        | 表头、次级统计槽、Segmented 底座 (`colorFillQuaternary`)                   |
| 发丝分割     | `--soha-line`                | `#EAEAEA`                         | `#222222`                        | 表格行分割线、卡片内分隔线 (`colorBorderSecondary`)                        |
| 卡片边界     | `--soha-border`              | `#E5E5E5`                         | `#2E2E2E`                        | 悬浮卡片轮廓与次按钮描边 (`colorBorder`)                                   |
| 强标题字     | `--soha-ink`                 | `#000000`                         | `#EDEDED`                        | 页面标题、主指标、常规选中态文字与图标 (`colorTextHeading`)                |
| 正文文字     | `--soha-text`                | `#444444`                         | `#C2CAD5`                        | 常规正文、表格主单元格 (`colorText`)                                       |
| 辅助说明     | `--soha-muted`               | `#666666`                         | `#A0A9B6`                        | 次要信息、面包屑、占位符、时间戳 (`colorTextSecondary`)                    |
| 主按钮底     | `--soha-primary`             | `#1677FF`                         | `#1668DC`                        | 主操作按钮与 `colorPrimary` 基准背景                                       |
| 主按钮悬停   | `--soha-primary-hover`       | `#4096FF`                         | `#3C89E8`                        | 主操作按钮 Hover (`colorPrimaryHover`)                                     |
| 主按钮按下   | `--soha-primary-active`      | `#0958D9`                         | `#1554AD`                        | 主操作按钮 Active (`colorPrimaryActive`)                                   |
| 主按钮投影   | `--soha-primary-shadow`      | `0 2px 0 rgba(5, 145, 255, 0.12)` | `0 2px 0 rgba(0, 40, 100, 0.28)` | 主按钮微立体底部投影 (`primaryShadow`)                                     |
| 反白文字     | `--soha-inverse`             | `#FFFFFF`                         | `#FFFFFF`                        | 主按钮内前景文字与图标                                                     |
| 品牌/链接    | `--soha-link`                | `#1677FF`                         | `#3C89E8`                        | Logo 主色、第 1 栏激活条/图标、链接 (`colorLink`)、展开态会话徽标          |
| 链接悬停     | `--soha-link-hover`          | `#69B1FF`                         | `#65A9F3`                        | 链接 Hover (`colorLinkHover`)                                              |
| 提示反转底   | `--soha-tip-bg`              | `#171717`                         | `#1F1F1F`                        | Tooltip、Toast 与未展开会话角标底色（保持中性深黑，不随主色泛蓝）          |
| 提示反转字   | `--soha-tip-ink`             | `#FFFFFF`                         | `#EDEDED`                        | Tooltip、Toast 与未展开会话角标前景文字                                    |
| 提示轮廓线   | `--soha-tip-border`          | `transparent`                     | `#2E2E2E`                        | 深色模式下 Tooltip / Toast 细边分隔                                        |
| 二栏选中底   | `--soha-nav-active-bg`       | `#E6F4FF`                         | `#112545`                        | 第 2 栏子导航选中冰蓝底（对齐 Antd 6 `colorPrimaryBg`）                    |
| 二栏选中悬停 | `--soha-nav-active-hover-bg` | `#D9ECFF`                         | `#15325B`                        | 第 2 栏选中项 Hover 背景                                                   |
| 二栏选中色   | `--soha-nav-active-ink`      | `#1677FF`                         | `#65A9F3`                        | 第 2 栏选中图标高亮色（搭配 `stroke-width: 1.8`）                          |
| 二栏选中边   | `--soha-nav-active-border`   | `rgba(22, 119, 255, 0.22)`        | `rgba(101, 169, 243, 0.28)`      | 第 2 栏选中胶囊冷蓝细描边（预留 `border: 1px solid transparent` 避免位移） |
| 成功语义     | `--soha-green`               | `#16805A`                         | `#61D6A5`                        | 运行中 / 就绪 / 成功状态 (`colorSuccess`)                                  |
| 警告语义     | `--soha-amber`               | `#B4690E`                         | `#FFC062`                        | 待审批 / 降级 / 调度中 (`colorWarning`)                                    |
| 危险语义     | `--soha-red`                 | `#CF222E`                         | `#FF7B83`                        | 失败 / 阻塞 / 破坏性确认 (`colorError`)                                    |

### 2.2 主题联动三色流场 Stop（对齐工作台主题色调与可选分模式覆盖）

- 默认按 [app-theme.ts](./src/theme/app-theme.ts) 当前工作台主题色调（`--soha-primary` 与衍生明度阶梯）自动生成 `--soha-sky-c1/c2/c3`（移除总览 3D 空间渐变预设与独立三色混色盘）：
  - **Light 默认流场 Stop**：`['#1677FF', '#4096FF', '#38BDF8']`，工作区基准不透明度 `0.44`，登录页增强为 `0.56`。
  - **Dark 默认流场 Stop**：`['#1668DC', '#3C89E8', '#22D3EE']`，工作区基准不透明度 `0.38`，登录页增强为 `0.48`。
- 在左下角「外观与调色板」弹窗中，支持按 `light` / `dark` 模式分别自定义 `sky1`、`sky2`、`sky3` 三枚流场渐变 Stop 并提供「跟随主色 / Follow accent」一键恢复默认派生。

---

## 03. 品牌标识规范（方案 A 几何对齐）

所有站内矢量徽标与品牌字标已按 **方案 A（等腰六边形精确校准）** 完成几何重绘，参数须严格保持：

- **基准坐标系**：`viewBox="0 0 400 400"`。
- **几何约束**：`T = 34`（外框折臂等宽厚度）、`G = 32`（双臂分离净间隙）、`R = 0`（锐利零圆角转折）；左右对称折臂角度严格遵循 `±30° / 90°` 投影，确保左右外尖角与内折口处于严格水平共线且零重叠（`0 overlap`）。
- **中心同色正六边形核**：中心锚点 `(200, 200)` 嵌入一个与外臂完全同色的正六边形实心核，消除旧版双色徽标中心视觉偏移。
- **仓库实体资产与色值对齐状态**：
  - [opensoha-mark-blue.svg](./public/opensoha-mark-blue.svg)、[opensoha-wordmark-blue.svg](./public/opensoha-wordmark-blue.svg) 与已于 Task151 `B1`（`U11`）同步更新的 [logo.svg](./public/logo.svg) 均统一为 `#1677ff`（已去除旧双色次菱形），与 **`28 × Antd 6`** 主色与 [app-theme.ts](./src/theme/app-theme.ts) 完全一致。

---

## 04. 字体排印、字号阶梯与控件尺寸

| 类别           | 规范标准                                                                                                                                                                                                                  | 来源对齐                       |
| :------------- | :------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ | :----------------------------- |
| **字体家族**   | 无衬线：`Geist`, `-apple-system`, `BlinkMacSystemFont`, `"PingFang SC"`, `"Hiragino Sans GB"`, `"Microsoft YaHei"`, `sans-serif`<br>等宽：`Geist Mono`, `"JetBrains Mono"`, `ui-monospace`, `SFMono-Regular`, `monospace` | OpenDesign + CJK 优化          |
| **正文基准**   | `14px / 22px` 常规阅读基准；低字号表格/列表项允许 `13px / 1.5` 紧凑密度                                                                                                                                                   | `theme-system.md`              |
| **辅助信息**   | `12px / 18px`（表头、时间戳、面包屑、提示文本）；**全站可读文案底线 `12px`**，禁止 `10px–11px` 极小字                                                                                                                     | `theme-system.md` + 原型       |
| **控件尺度**   | 控件文字 `13px`；标准按钮、输入框与选择器高度 **`32px`**（驳回原型临时 `30px` 高度）；第 3 栏主区基准内边距为上下 **`10px`**、左右 **`14px`**                                                                             | `theme-system.md` + OpenDesign |
| **标题与指标** | 分组/弹窗标题 `16px / 24px`（页面顶栏 `h1` 可为 `14px–16px` SemiBold）；核心 KPI 大数字 `--soha-font-size-metric: 34px`，次级摘要 `22px`                                                                                  | `theme-system.md`              |
| **侧栏行高**   | 上下文导航条目高度基准 `--soha-sidebar-item-height: 31px`                                                                                                                                                                 | `theme-system.md`              |
| **分拆圆角**   | 按 `--soha-radius-control`（控件 `6px–7px`）、`--soha-radius-panel`（二级/内嵌面板 `10px`）、`--soha-radius-lg`（顶层悬浮大卡 `12px–14px`）分拆配置                                                                       | `theme-system.md`              |

---

## 05. 双轨悬浮导航框架与 10 个工作台

架构由 [app-layout.tsx](./src/layouts/app-layout.tsx) 与 [dual-rail-sidebar.tsx](./src/layouts/dual-rail-sidebar.tsx) 共同驱动：

1. **第 1 栏主工作台轨道（`54px` 固定宽，整栏单张悬浮圆角卡片，支持收起为贴边呼出槽）**：
   - **全视口零顶栏**：所有常规工作台在桌面、窄屏与移动端均**不渲染**旧版 `.soha-header` 与 `<Breadcrumb>`，第 1–5 栏全部顶底齐平贴合画布；仅独立应用全宽工作区（`/applications/:applicationId/...`）渲染单行平铺悬浮卡 `.soha-application-topbar`（承载应用返回、环境身份与会话/偏好动作）。
   - **可收起贴边凹槽（`⌘B` / 底部图钉按钮）**：收起后第 1 栏退避为屏幕最左侧 `<= 6px` 主题蓝胶囊边缘条（`.soha-dual-rail__left-edge-tab`），鼠标悬停或按 `⌘B` 即悬浮浮出整列工作台切换卡，点击图钉按钮可重新固定回左侧。
   - 采用三段式纵向网格 `grid-template-rows: minmax(44px, 1fr) minmax(0, auto) minmax(min-content, 1fr)`：
     - **顶部槽位**：方案 A 品牌徽标入口（仅图标，跳转工作台首页）。
     - **垂直居中核心组**：`⌘K` 全局命令搜索入口 + 短水平分隔线 + 可滚动作业工作台主导航图标列表，整体垂直居中停靠，避免高屏下图标堆叠在左上角产生大量空白。
     - **底部工具槽位与全壳层图标统一（并入同一 `.soha-dual-rail__dock` 卡片，不再拆出独立头像悬浮卡；六栏壳层、门户/空间第 2 栏导航、右轨 `PlatformScopeToolbar`、`SessionDock`、`AnnouncementBell`、`SplitCardDrawer` 与头像菜单零 `@ant-design/icons`，统一使用 Lucide `AnimatedIcon` 线性动态图标，其余约 330+ 业务页功能图标随 `B4–B11` 工作台重构逐步收口）**：待办收件箱徽章入口（`inbox`，受权限门控）、公告通知铃铛（`bell`，`AnnouncementBell`）、**外观与调色板**入口（`palette`，点击打开居中 `<Modal width={440}>`，集中承载**明暗模式切换** `浅色/深色/跟随系统`、**中英文切换** `简体中文/English`、**全局圆角 R 滑块**、以及 **14 项纯自定义拾色器〔不设预设色板，其中画布/表面/文字/状态/流场按 `light` 与 `dark` 分模式独立持久化〕**：主品牌强调色 `accent`、画布底色 `canvas`、卡片表面 `surface`、描边 `border`、导航选中底 `navActive`、主文字 `ink`、次正文 `text`、弱提示 `muted`、成功 `success`、告警 `warning`、危险 `danger`、流场渐变 `sky1/sky2/sky3` 与单项重置 /「跟随主色」/「恢复默认」；总览 3D 舞台固定跟随工作台色调，已移除纸张微噪点与 3D 渐变调色盘）、沉浸式全屏切换（`maximize`/`minimize`）与合并用户头像下拉入口（帮助文档 `circle-help` `/docs/`、个人设置 `settings` 与退出登录 `log-out`）。
   - **10 个核心工作台标准映射**（须与前端路由及侧栏分组严格一致）：
     `home`（门户）、`chat`（Heya）、`space`（空间工作台）、`platform`（K8s工作台）、`delivery`（持续交付工作台）、`monitoring`（可观测性工作台）、`compute`（计算资源工作台）、`ai`（AI工作台）、`security`（内网工作台）、`settings`（设置中心）。
2. **第 2 栏上下文图标轨道（`54px` 永久收起态）与 K8s 工作台多栏特化**：
   - **锁定永久收起（常规 9 个工作台）**：第 2 栏固定为 `54px` 宽纯图标轨道，不恢复传统 `200px+` 文本展开态，文字名称通过悬停气泡提示（Tooltip）即时展示。
   - **K8s 工作台专属多栏布局（`activeWorkbenchId === 'platform'`）**：第 2 栏转为 Lens 风格 **集群 Hub 轨**（`54px`，直接切换集群 + 健康指示点 + `/clusters` 集群管理 + `/resource-comparison` 差异对比 + 底部应用清单、实时会话和创建资源入口；`/clusters` 与 `/resource-comparison` 隐藏第 3 栏，点击集群块切换到对应集群并进入 `/`）；第 3 栏为默认 **`192px`**（支持右侧边缘拖拽调节并持久化至 **`168px–340px`**，双击分隔条重置为 `192px`）的纯资源导航树（按工作负载 / 配置 / 资源策略 / 调度策略 / 网络 / Gateway API / 存储 / RBAC / Helm 细粒度平铺，集群级条目悬浮标注 `· 集群级`；视口不足时按从右往左原则自动折叠为 Hub 顶部的抽屉开关按钮）；K8s 全量资源列表采用**单行集成顶栏**（命名空间多选与单行点击切换〔默认 `['default']`、`All（全部）` 多选上限 32、按 `(clusterId, resourceKey)` 独立记忆〕+ 支持 `.*` 正则开关的 Lens 式单框搜索〔服务端搜索页 `manifests` / `charts` 仅保留关键词搜索〕+ 数量状态与右侧 `AnimatedIcon` 图标控制，支持定时刷新的资源列表通过状态点 Popover 设置开关和 5、15、30 秒间隔，流式列表保留真实连接状态）；资源主表、第 4 栏详情与第 5 栏实时会话顺延并列排布；`⌘K` 支持 kubectl 短名与最近访问记录。
   - **自上而下结构**：顶部上下文工具槽（承载紧凑**集群/命名空间选择器**、**实时会话停靠坞角标按钮**与**创建资源 `+` 按钮**） → `20px` 水平短分割线 → 当前工作台分组/子模块图标列表与底部固定入口（如「关于」）。
   - **单一挂载原则**：上述高频与低频控件仅在对应轨道（非应用工作区）或 `.soha-application-topbar`（独立应用工作区）单处挂载，任何视口下不双份重复渲染。
   - **会话角标显示数学规则**：
     - 计数为 `0` 时完全隐藏角标；
     - 计数 `1–99` 显示真实数字，`> 99` 显示 `99+`；角标使用 `--soha-primary-active`（默认 Light `#0958D9` / Dark `#1554AD`）与 `--soha-text-inverse` 搭配，停靠坞展开状态通过按钮选中样式标识；
     - 仅在平台/交付等会话关联域展示会话计数，`home` / 应用目录 / 工作流类工作台隐藏实时会话计数。
   - **第 1 栏 vs 第 2 栏选中态层级区分**：
     - **第 1 栏（`36×36` 工作台锚点）**：左侧 `3px` 实心 `--soha-link` 竖向指示条 + 极淡蓝底（`color-mix(in srgb, var(--soha-link) 8%, var(--soha-paper))`）+ `--soha-link` 图标，锚定全局一级域；
     - **第 2 栏（`34×34` 子页面选中）**：无左侧竖条，改用 **Antd 6 官方冰蓝选中胶囊** `--soha-nav-active-bg`（Light `#E6F4FF` / Dark `#112545`）+ `1px solid var(--soha-nav-active-border)` 冷蓝细框 + `--soha-nav-active-ink` 图标与 `stroke-width: 1.8` 光学加粗，并保留 `1px solid transparent` 常驻占位避免选中位移（若后续希望跨栏撞色反差更强，仅需将 `--soha-nav-active-*` 切为 Geist 锐黑胶囊 `#171717` / `#262626` 配白字）。
   - **右侧对称延伸**：最右侧对称的第 6 栏全局工具栏窄轨道详见 `11.3`（当前预留未启用）。

---

## 06. 全屏沉浸模式与 `Esc` 优先序

当用户触发任意工作台全屏沉浸模式（例如看大拓扑、宽表格或全屏 YAML/日志对比）时（[app-layout.tsx](./src/layouts/app-layout.tsx) 已具备 `immersiveFullscreen` / `.soha-shell.is-immersive-fullscreen` / `.soha-immersive-exit-pill` 基础设施）：

1. **双轨及右侧工具轨隐匿与画布重算**：自动隐藏第 1 栏主轨道、第 2 栏上下文轨道以及**未来启用后的第 6 栏最右侧工具栏窄轨道**，主画布容器横向扩展至满屏可用宽度，且同步重算 `#shell` 与 Dock 并排/上下分栏的网格轨道尺寸（保持第 4 栏详情若已打开时的并列分配）。
2. **固定退出浮标**：画布左下角渲染固定轻量浮标按钮 **`退出全屏 · ESC`**。
3. **键盘 `Esc` 逐层退出顺序**：按下 `Esc` 时，**优先退出全屏状态**；若当前非全屏，则依次关闭激活的弹出浮层、第 4 栏详情抽屉或临时浮窗。

---

## 07. 底层三色流场与无点阵规范

1. **三色流场画布**：
   - 底层 Canvas 绘制主题联动的三色斜向流动光带，采用高饱和与轻度柔化滤镜（工作区 `blur(18px) saturate(1.22)`，登录页 `blur(22px) saturate(1.25)`），从卡片 `8px–10px` 间隙以及登录页中心卡背后自然透出。
   - 默认驱动帧率控制在轻量低功耗档（约 `30–36fps` 节流）。
2. **无障碍与功耗门控（必选）**：
   - 检测到 `prefers-reduced-motion: reduce` 时，仅渲染静态首帧流场渐变并停止连续重绘；
   - 复用共享 `useDocumentHidden` 状态，在页面隐藏/失焦时自动暂停绘制循环，切回可见态后平滑恢复，不额外重复挂载全局 `visibilitychange` 监听器。
3. **明确废除登录页点阵背景**：禁止在登录页或工作区使用错位网格圆点阵作为背景纹理，登录背景保持纯净的三色流场 + 居中单卡。

---

## 08. 单色动态图标系统

1. **底层引擎**：统一使用仓库内既有的 Zero-JS 纯 CSS 组件 [animated-icon.tsx](./src/components/animated-icon.tsx) 及其配对样式表（基于 `pathLength="1"` 描边动画与 `.soha-icon-trigger` 交互触发器），严禁引入第三方重量级 JS 图标动效引擎。
2. **单色原则**：全站图标严格保持单色 `currentColor`（跟随 `--soha-ink` / `--soha-muted` / `--soha-link`），不提供“彩色图标开关”；持续交付阶段图标（如 `.cd-mark`）同样遵循单色精细描边（`stroke-width: 1.5`、`overflow: visible`）。
3. **动效降级**：所有 SVG `@keyframes` 仅在 `@media (prefers-reduced-motion: no-preference)` 作用域下触发悬停或激活态微交互动画。

---

## 09. 登录与会话恢复页面规范

以 [login-page.tsx](./src/features/auth/login-page.tsx) 既有的鉴权状态机为准，融合 `28 × Antd 6` 与去点阵极简卡片视觉：

1. **布局与控件尺度**：居中独立卡片浮于三色流场之上；输入控件、滑块与主登录按钮高度强化至 **`44px`**，确保大屏桌面与移动端触控舒适度。
2. **人机滑块无障碍与防误触**：
   - 拖动验证到达 **`>= 98%`** 阈值即判定完成，自动对齐至 `100%` 并锁定；
   - 支持键盘左/右方向键以 **每次 `20%` 步进** 操作滑块；
   - 绑定中文输入法（IME `compositionStart` / `compositionEnd`）防误提交保护；
   - 补全 `role="slider"`、`aria-valuemin`、`aria-valuemax`、`aria-valuenow` 与即时状态播报文本。
3. **完整后端能力保真（严禁裁剪）**：
   - 严格尊重服务端配置标志位 `localPasswordLoginEnabled` 与 `sliderVerificationEnabled`；
   - 完整保留企业单点登录入口矩阵：OIDC、SAML、飞书、钉钉、企业微信（通过 `providerLoginPath` 跳转）；
   - 保留 `checkingExistingSession` 自动会话检测过渡与 `sessionRestoreUnavailable` 回退提示状态；
   - 保留既有品牌标语 _“让人手有限的团队，更轻松地管理、维护和保障业务运行。”_ 与版权声明 _“© 2026 Soha 版权所有，由项目贡献者设计与开发。”_。

---

## 10. 第 3 栏数据列表与 `AdminTable` 规范

1. **组件约束与查询共存策略**：
   - 列表页优先复用 `AdminTable`，保留既有受控分页参数（当前页/页大小变化行为）与稳定唯一 `rowKey`。
   - **新改版悬浮卡页面 vs 既有维护页**：在按本规范重设计的悬浮卡片列表页中，次级字段筛选收敛至紧凑筛选弹出框（Popover）并融入连续的工具栏/表头面板，**不在表头上方强行堆叠多行独立筛选栏**；既有未改版维护页（及确实需要常驻可见字段的多条件复杂管理查询页）继续保留 `ManagementQueryPanel` 既有查询区、字段挂载与重置/分页契约，直至独立授权改版迁移。
2. **表格几何、排序与自适应密度**：
   - 吸顶表头高度固定 **`34px`**（`6px` 纵向内边距），背景采用 `--soha-slot`（Light `#FAFAFA` / Dark `#161616`），底部保留 `1px solid var(--soha-line)`（K8s `[data-workbench='platform']` 含工具头表同步保留顶部 `1px solid var(--soha-line)` 细分割线）；可排序列表头常显弱化 `AnimatedIcon`（空置态 `opacity: 0.28`，激活排序列表头标题加粗至 `600`），可调宽列头保留 `14px` 居中淡描边（`0.42`）分隔拖拽线；
   - K8s 资源全量表统一采用固定 `small`（`40px`）单一紧凑密度，**不再显示 `切换表格密度` 按钮**；单元格去除多余胶囊堆叠（命名空间与健康状态保留无边框文字/`6px` 圆点、告警/错误使用柔和无边框底色、零重启置灰、单调等宽 `IP`/`Age`/`QoS`、精细指针下操作列 `0.38` 悬停显现），行正在第 4 栏检视时渲染 `.soha-table-row-inspected` 左侧 `2px` `--soha-primary` 指示条与 `--soha-nav-active-bg` 底色；包含副标题/多标签堆栈的双行摘要列表保持合理行高与 `13px` 正文；
   - 启用 `columnLayoutKey` 的 K8s 全量表支持按可用容器宽度按比例初始自适应分配默认列宽（`fitColumnWidths`）。
3. **筛选与行操作**：
   - 行内 `···` 溢出菜单触发操作时不得清除用户已勾选的批量选中态。
   - 标准列表统一支持 `10 / 20 / 50 / 100` 分页档位；K8s 全量资源列表通过域内封装 `KubernetesResourceTable`（位于 `src/features/platform/shared/kubernetes-resource-table`）覆盖 `AdminTable` 提供不分页连续虚拟滚动视图与真实 scope/筛选计数，不得将 K8s 不分页默认行为外推到服务端分页目录页。

---

## 11. 第 4 栏详情分栏、第 5 栏停靠坞与第 6 栏预留工具轨道

### 11.1 第 4 栏：详情分栏（映射 `SplitCardDrawerHost` + `<SplitInspector>`）

- 由 [split-card-drawer.tsx](./src/components/split-card-drawer.tsx) 宿主通过声明式 `<SplitInspector>`（`createPortal` 挂载至右侧悬浮栏）独占承载；原 `openSplitCard` / `closeSplitCard` 指令式兼容层已下线，全仓禁止新增命令式分栏调用。
- **默认分栏宽度**：K8s 工作台路由级全量详情 `<SplitInspector>` 默认宽度 **`520px`**（点击 K8s 资源名称直接在第 4 栏就地挂载真实完整详情页路由，同时第 3 栏列表实例保持挂载不卸载；取消各列表行内 `速览` 按钮；`/extensions/apis/:groupName` 等例外独立工作区仍整页打开）；持续交付工作台 **`440px`**；内网工作台及其他常规详情 **`400px`**；当内联分栏会导致主工作区可用宽度低于 **`440px`**（`workspaceWidth - width - 8 < 440`）时，自动降级为右侧浮层 `<Drawer className="soha-split-card-drawer-floating">`（`14px 16px` 头、`16px` 正文内边距；`< 480px` 视口以 `100%` 全宽展示），不再提前折行堆叠到主区下方。
- **扩展与导航控制**：分栏顶栏在多跳关联资源时显示“返回上一项”，并提供“加宽分栏”（扩展至主工作区可用宽度的 **`56%`**）、“打开完整详情页”（`full`）与“关闭右侧卡片”（`Escape` 键受内层 `Modal`/`Dropdown`/`Popover` 避让保护）入口。
- **全局通知避让规范（与六栏及弹窗协同）**：由 [notification-placement.ts](./src/utils/notification-placement.ts)、[main.tsx](./src/main.tsx)、[request-feedback.tsx](./src/components/request-feedback.tsx) 与 [global-api-error-handler.tsx](./src/components/global-api-error-handler.tsx) 统一下发紧凑通知策略——全视口统一采用顶部居中 `top`（`top: 12px`、`maxCount: 2`、`stack: false`、`320px` 紧凑宽、`10px 12px` 内边距、折叠详细诊断），避开左侧双轨、第 3 栏首列与第 4 栏分栏；支持路由切换自动清理历史只读兜底与按集群合并失败通知。

### 11.2 第 5 栏 / 底部：实时会话与资源创建停靠区（映射 `RealtimeSessionDockProvider`）

- 支持会话类型 `RealtimeSessionKind = 'logs' | 'terminal'`，作用域严格限定在 [types.ts](./src/features/platform/session-dock/types.ts) 所规定的授权工作台 `'platform' | 'delivery'` 内并执行相应权限守卫。
- **停靠方位与尺寸**：
  - K8s 工作台的创建资源与实时会话默认按可用空间停靠。同侧按打开或移入顺序排列，先到的卡片在底部靠左，右侧或窄屏靠上。拖动右上角六点手柄可交换同侧卡片或分别停靠到底部和右侧，松手前预览落点。拖动卡片外沿短条调整所在侧的尺寸，拖动分隔短条调整同侧卡片比例。每张卡片可分别最大化、还原和收起。切换布局保留草稿和已连接的会话。草稿不计入会话数量。
  - 右侧并排停靠时，会话默认宽度 **`388px`**，创建面板默认宽度 **`560px`**。向左拖动分隔条可加宽。
  - 底部停靠时，会话默认高度 **`300px`**，创建面板默认高度 **`48vh`**。向上拖动分隔条可增高，范围为 **`180px` 至 `56vh`**。停靠区与主内容左边缘对齐，列表和详情同步让出空间。
- **自动停靠退避阈值（`auto` 模式）**：
  - 检测第 3 栏主区剩余可用宽度不足时自动切往底部：持续交付工作台预留阈值 **`660px`**，其他工作台 **`600px`**；
  - 用户手动从底部切回右侧停靠时，主区必须保有至少 **`440px`** 安全最小宽度（且 Dock 自身不少于 `300px`），否则拒绝切右并保留底停靠；
  - 右停靠受可用主区宽度与最小 Dock 宽度共同约束（净工作区扣除 `8px` 间隙后需同时保有至少 **`440px`** 主区与 `300px` Dock，即 `>= 748px`），不再设置固定 `965px` 硬断点；宽度不足时自动退避至底部并禁用切右按钮。

### 11.3 第 6 栏：最右侧工具栏窄轨道（预留 / 暂未启用）

- **对称形态**：与左侧第 1、2 栏窄轨道保持镜像对称，规划为固定宽 **`54px`** 的纵向纯图标悬浮窄轨道卡片，位于布局网格最右端（第 4 栏分栏与第 5 栏 Dock 之外），完全复用同一 `--soha-paper`（或同步开启时的 `--soha-panel-surface`）、`--soha-border`、`--soha-radius-lg`、画布间隙、单色 `AnimatedIcon` 与悬停 Tooltip 规范。
- **当前状态**：因当前版本尚无明确落地的右侧常驻工具需求，本轮**暂不设计具体图标项与交互面板，亦不渲染或占用默认桌面视口宽度（占位 `0px`）**。
- **潜在用途（仅作架构占位，非已批准需求）**：后续如需收编全局常驻轻量工具（例如全局 AI 浮动助手触发器、快捷通知/任务抽屉入口、草稿或插件快捷工具条等），应统一收口至第 6 栏，避免在业务区四角散落浮动气泡或过度拥挤顶栏。
- **空间预算与联动约定**：未来启用第 6 栏时，第 3 栏主内容区可用宽度与第 5 栏自动退避阈值（`660 / 600 / 440px`）必须基于**扣除第 6 栏 `54px` 宽度与单条画布间隙后的净剩宽度**计算；全屏沉浸模式下须随第 1、2 栏同步隐藏；窄屏沿从右往左次序优先折叠第 6 栏，始终优先保留左侧双轨可见。

---

## 12. 持续交付工作台规范（Delivery Workbench）

1. **默认首屏：业务概览（Business Overview）**：
   - 按照 `soha-design` 密度优先原则，持续交付工作台默认呈现运维态业务概览，确保研发/发布值班首屏即可直达核心动作：
     - 顶部 **`4` 个状态指标磁贴**（当前版本/待发布/运行中/成功失败统计）；
     - **正在运行（Running）** 内联多阶段步进流程条；
     - **待处理（Pending Approvals / Blocked）** 人工卡点与一键审批列；
     - **最近执行（Recent Executions）** 紧凑发布流水历史。
2. **可选高阶视图：流线拓扑视图（Stream View）**：
   - 在工作台页头提供轻量分段开关切换至“流线视图”，可使用仓库已包含的 `three` 引擎（按需动态懒加载，不阻塞首屏包体）或轻量 SVG 绘制构建 → 制品 → 环境推广流向。
   - 遵循单环境视图隔离规范：阶段流转严格体现当前选中环境实例状态，成功/审批/阻塞/失败语义色一一对应。

---

## 13. 内网与身份工作台模块清单

内网安全域交互必须严格对应前端实际拆分的 `network-access/` 与 `identity/` 路由模块，按两大分组组织上下文导航与页签切换：

1. **内网接入与策略（`network-access/`）**：**设备**、**站点**、**用户入网**、**网络资源**、**网关**、**访问授权**。
2. **身份与访问审计（`identity/`）**：**身份提供商**、**应用目录**、**登录记录**。

所有表格详情、策略编辑与审计追踪均接入统一悬浮卡片、第 4 栏分栏详情与 `AdminTable` 分页规范。

---

## 14. 从右往左宽度预算自适应矩阵与落地核对清单

### 14.1 容器查询（`@container`）与宽度预算级联（Right-to-Left）

卡片内部优先响应自身容器宽度；全局外壳遵循 **`resolveShellLayout` 与实时宽度测量（由右向左逐步收口）**，在保证主区最小可用宽度（`>= 440px`；单轨场景 `>= 400px`）的前提下尽可能长期保留左侧双轨：

| 维度                  | 触发阈值 / 预算条件                               | 布局自适应行为                                                                                        |
| :-------------------- | :------------------------------------------------ | :---------------------------------------------------------------------------------------------------- |
| **主卡容器查询**      | `@container <= 810px`                             | 概览多栏卡片网格从 3/4 列降维为 2 列                                                                  |
| **主卡容器查询**      | `@container <= 650px`                             | 页头标题与右侧操作按钮组自动折行对齐，统计磁贴转为 `2x2`                                              |
| **主卡容器查询**      | `@container <= 540px`                             | 详情摘要键值栅格由双列切为单列纵向流                                                                  |
| **主卡容器查询**      | `@container <= 440px`                             | 工具栏筛选与次按钮折叠收纳，单列通栏展示卡片内容                                                      |
| **第 5 栏 Dock**      | `净宽 < 600+8+388`（交付 `660+8+388`）→ `< 748px` | 从 `388px` 右停靠收缩至最低 `300px`，低于 `748px` 时自动切至底部，左侧双轨保持完整                    |
| **第 4 栏分栏**       | `workspaceWidth - width - 8 < 440px`              | 保持并排主区 `>= 440px`，否则切换为右侧悬浮 `<Drawer>` 覆盖层                                         |
| **K8s 第 3 栏**       | 视口 `< 780px`（第 1 栏收起态 `< 720px`）         | K8s 资源浏览卡折叠为集群 Hub 顶部抽屉按钮（`.soha-k8s-nav-toggle`），第 1/2 栏保持可见                |
| **第 1 栏主工作台轨** | 视口 `< 580px`                                    | 第 1 栏自动收起为最左侧 `5–6px` 贴边呼出条（悬停 / 点击 / `⌘B` 浮出），**第 2 栏依然常驻可见**        |
| **超窄移动端双轨**    | 视口 `< 480px`                                    | 第 1、2 栏共同收纳至贴边呼出条，点击或 `⌘B` 以双轨浮层并排滑出，背景遮罩 / `Esc` 关闭，始终零旧版顶栏 |

### 14.2 视觉修改与验收核对清单

- [ ] **Theme 真源一致性**：Light `#FFFFFF`/`#F4F4F4`/`#1677FF`（悬停 `#4096FF`、按下 `#0958D9`）与 Dark `#0A0A0A`/`#000000`/`#1668DC`（链接 `#3C89E8`）均通过 [app-theme.ts](./src/theme/app-theme.ts) 与 `--soha-*` 变量统一下发；`--soha-tip-bg`（`#171717` / `#1F1F1F`）独立于主色蓝，`--soha-nav-active-*`（`#E6F4FF` / `#112545`）准确区分第 1/2 栏层级，无硬编码散落色值。
- [ ] **四卡同色与六栏占位验证**：第 1、2、3 栏、第 4 栏分栏、第 5 栏 Dock 及未来启用后的第 6 栏表面颜色与模糊策略完全一致，不存在左侧深灰+右侧纯白混搭；所有可见顶层悬浮卡通过 flex 高度继承保持底边齐平（严禁硬编码 `calc(100dvh - Npx)`），第 6 栏未启用前保持 `0px` 无多余空白间隙。
- [ ] **方案 A Logo 验证**：[opensoha-mark-blue.svg](./public/opensoha-mark-blue.svg) 与 [opensoha-wordmark-blue.svg](./public/opensoha-wordmark-blue.svg) 保持 `#1677ff` 与主色一致，[logo.svg](./public/logo.svg) 在主题切换时从 `#364fc7` 同步为 `#1677ff`，且在深/浅及任意缩放倍数下尖角共线、中心正六边形无偏色。
- [ ] **控件尺度与可访问性**：常规按钮 `32px`、登录页控件与统一拖拽验证滑块 `44px`、全站字号 `>= 12px`；滑块支持 `20%` 键盘步进与 IME 防误触；已完全移除全局纸张微噪点肌理；`prefers-reduced-motion` 下所有流场与图标动画正确静默。
- [ ] **核心功能零回归**：验证常规桌面与窄屏全视口零 `.soha-header`/零面包屑（仅应用全宽工作区使用 `.soha-application-topbar`）、从右往左 5 级渐进退避、双轨 10 工作台与全壳层/第 2 栏/头像菜单统一 Lucide `AnimatedIcon`（含「外观与调色板」弹窗内明暗/语言/14 项分模式自定义拾色器/圆角切换）、登录 SSO/滑块/会话恢复、`AdminTable` 分页与 `rowKey`、Split Card + Dock 自动退避与全屏 `Esc` 优先退出均保持完整功能。
