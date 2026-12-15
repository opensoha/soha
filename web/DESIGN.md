# OpenSoha Web 前端设计系统与架构规范 (`DESIGN.md`)

> 本文档为 OpenSoha 控制台前端（`soha/web/`）的权威视觉与交互设计规范，由 OpenDesign 系统参数、锁定交互原型与 OpenSoha 真实代码架构合并裁定而成。开发与视觉重构须同时遵循 [AGENTS.md](./AGENTS.md)、[soha-design](../.agents/skills/soha-design/SKILL.md) 与 [soha-frontend](../.agents/skills/soha-frontend/SKILL.md) 协作边界。

---

## 00. 文档定位、现状基线与实施边界

1. **技术基线**：`soha/web` 基于 React 18 + Vite + **Ant Design 6** 构建，由 [main.tsx](./src/main.tsx) 挂载单一 `ConfigProvider`，并以 [app-theme.ts](./src/theme/app-theme.ts) 作为 Ant Design Theme Token 与 `--soha-*` CSS 变量的唯一真源（`package.json` 不引入 Tailwind CSS、Framer Motion 或外部图标动画脚本库）。`@ant-design/x` 与 `XRequest` 已彻底移除，由 `packages/chat-ui`（`@opensoha/chat-ui`，底层基于 `@base-ui/react`，零 `antd` 依赖，由 Web 与桌面端共享）及 [stream.ts](./src/features/copilot/workbench/stream.ts) 等原生 `fetch`/SSE 流替代；目前全仓仅余 `@ant-design/x-markdown` 1 处引用（[readme.tsx](./src/features/platform/extensions/helm/charts/readme.tsx)），`@ant-design/charts` 仅余 2 个源码文件（[summary-chart.tsx](./src/features/compute/overview/summary-chart.tsx)、[overview-mini-chart.tsx](./src/components/overview/overview-mini-chart.tsx)，另加 1 个测试文件）。`antd` 6 为当前保留基线，任何脱离 `antd` 的依赖迁移均需单独授权。
2. **现状 vs 目标迁移声明**：
   - **当前代码基线**：运行时默认 `DEFAULT_ACCENT_COLOR` 仍为 `#364fc7`，浅色画布底色为 `#f6f8fb`；[app-layout.tsx](./src/layouts/app-layout.tsx) 当前 `Sider` 使用 `collapsedWidth={115}` / `width={244}`（已内建 `is-immersive-fullscreen` 与 `.soha-immersive-exit-pill`），[globals.css](./src/styles/globals.css) `.soha-shell` 仍采用 `--soha-shell-recessed` 内凹底色与 `18px` 磨砂侧栏岛。
   - **本规范目标态**：采用 **`28 × Antd 6`（Geist 28 极简锐灰阶梯/文字/边框 + 阿里云 / Ant Design 6 官方蓝主色）** 色彩体系（Light 画布 `#F4F4F4` / 卡片 `#FFFFFF` / 主色 `#1677FF`；Dark 画布 `#000000` / 卡片 `#0A0A0A` / 主按钮 `#1668DC` / 链接 `#3C89E8`）与**六栏全悬浮卡片网格**作为视觉升级目标；在尚未切换 [app-theme.ts](./src/theme/app-theme.ts) 源码前，所有业务功能改动不得破坏既有 API、DTO、Query/Mutation 契约、权限守卫、路由参数与分页契约。`web/DESIGN.md` 为**唯一视觉真源**（色彩、字体字号、六栏尺寸与断点）；`soha-design` 负责交互语义与数据真实性，`soha-frontend` 负责工程架构与组件边界。
3. **组件复用原则**：
   - 所有标准资源列表复用 `AdminTable`（仅在合适场景下复用 `ManagementDataPage`），K8s 全量不分页虚拟滚动列表复用域内 `KubernetesResourceTable`（位于 `src/features/platform/shared/kubernetes-resource-table`），既有的 `ManagementQueryPanel` 维护页保留原有查询行为直至经授权改版迁移，严禁为追求外观手写非受控原生 `<table>`。
   - 第 4 栏分栏与第 5 栏实时会话必须依托既有宿主 `SplitCardDrawerHost` 与 `RealtimeSessionDockProvider` 扩展实现。

---

## 01. 核心设计理念与“全悬浮四卡同色”

1. **六栏全悬浮卡片网格（当前启用 1–5 栏，第 6 栏预留）**：页面按“左双轨 + 中主卡 + 右按需分栏/停靠 + 最右预留工具窄轨”的六栏对称骨架组织。所有可见卡片浮于统一画布之上，依靠 `8px–10px` 画布间隙、细描边与浅层投影自然分隔，避免老式侧栏深色拼接的割裂感：

| 栏位 | 位置 | 目标宽度 / 形态 | 对应宿主 / 组件 | 当前状态 |
| :--- | :--- | :--- | :--- | :--- |
| 第 1 栏 | 最左侧 | 固定 `54px` 窄轨 | `DualRailSidebar`（主工作台轨道） | 已启用 |
| 第 2 栏 | 左侧内侧 | 固定 `54px` 窄轨（永久收起） | `DualRailSidebar`（上下文图标轨道） | 已启用 |
| 第 3 栏 | 中部主区 | 弹性 `1fr` | `.soha-content` / `<Outlet />`（工作台主内容卡） | 已启用 |
| 第 4 栏 | 右侧内侧 | 默认 `400px`（交付 `440px`）/ 可扩 `56%` / `full` | `SplitCardDrawerHost`（详情分栏） | 按需启用 |
| 第 5 栏 | 右侧外侧或底部 | 右 `388px` / 底 `300px`（`180px–56vh`） | `RealtimeSessionDockProvider`（实时会话停靠坞） | 按需启用 |
| 第 6 栏 | 最右侧（第 4/5 栏之外） | 规划 `54px` 对称工具栏窄轨 | 暂未实现（预留占位 `0px`） | **预留 / 暂未启用** |

2. **四卡同色（Uniform Card Surface，覆盖全部可见顶层悬浮卡片）**：
   - **已锁定默认规范（2026-12-16 确认，`100%` 不透明）**：第 1、2、3 栏、第 4 栏分栏、第 5 栏停靠坞以及**未来启用的第 6 栏右侧工具栏轨道**全部采用 **`100%` 不透明 `--soha-paper`**（Light `#FFFFFF` / Dark `#0A0A0A`），**关闭 `backdrop-filter: blur`**，以确保高密度 K8s YAML、Pod 实时日志与长表格的最高文字对比度，同时避免多块大尺寸高斯模糊面板在低配设备上引发 GPU 合成掉帧。
   - **未启用扩展槽**：`--soha-panel-surface` 仅作为代码内保留的未启用变量扩展槽；若未来特例启用，也必须保证所有可见顶层栏位同参数同步切换，禁止左右轨道与主卡材质不一致。
3. **单色骨架 + Antd 6 官方蓝主交互**：表面、边框、侧栏、全局图标、次级按钮、悬停气泡、Toast 与未展开会话角标均维持 Geist 28 极简中性骨架；**阿里云 / Ant Design 6 官方蓝**聚焦用于实心主按钮（CTA）、品牌 Logo、一/二栏激活导航、键盘聚焦环、关键链接与三色流场；红/琥珀/绿严格限制在状态语义指示。

---

## 02. 色彩系统与 `--soha-*` Token 映射

本规范采用 **Geist 28 极简锐灰表面/边框/文字阶梯** 搭配 **阿里云 / Ant Design 6 官方蓝主色**，并将原本复用 `--primary` 的提示浮层（Tooltip / Toast / 未展开会话角标）拆出独立中性反转色 `--soha-tip-bg` / `--soha-tip-ink`，避免主色切蓝后黑色浮层也跟着染蓝；同时在暗黑模式下将链接与子导航激活文字提亮至 `#3C89E8` / `#65A9F3`，确保深黑底上的可读对比度，全部映射到 [app-theme.ts](./src/theme/app-theme.ts) 的 `--soha-*` 体系：

### 2.1 核心表面与交互色板（`28 × Antd 6`：Geist 28 阶梯边框 + 阿里云/Antd 6 主色）

| 设计语义 | 目标 `--soha-*` 变量 | Light 模式 | Dark 模式 | Ant Design / 业务映射用途 |
| :--- | :--- | :--- | :--- | :--- |
| 画布底层 | `--soha-bg-wash` | `#F4F4F4` | `#000000` | 应用全屏底层画布与卡片间隙底色 |
| 卡片纯底 | `--soha-paper` | `#FFFFFF` | `#0A0A0A` | 四卡同色主表面、弹窗与抽屉背景 (`colorBgContainer` / `colorBgElevated`) |
| 槽位底色 | `--soha-slot` | `#FAFAFA` | `#161616` | 表头、次级统计槽、Segmented 底座 (`colorFillQuaternary`) |
| 发丝分割 | `--soha-line` | `#EAEAEA` | `#222222` | 表格行分割线、卡片内分隔线 (`colorBorderSecondary`) |
| 卡片边界 | `--soha-border` | `#E5E5E5` | `#2E2E2E` | 悬浮卡片轮廓与次按钮描边 (`colorBorder`) |
| 强标题字 | `--soha-ink` | `#000000` | `#EDEDED` | 页面标题、主指标、常规选中态文字与图标 (`colorTextHeading`) |
| 正文文字 | `--soha-text` | `#444444` | `#C2CAD5` | 常规正文、表格主单元格 (`colorText`) |
| 辅助说明 | `--soha-muted` | `#666666` | `#A0A9B6` | 次要信息、面包屑、占位符、时间戳 (`colorTextSecondary`) |
| 主按钮底 | `--soha-primary` | `#1677FF` | `#1668DC` | 主操作按钮与 `colorPrimary` 基准背景 |
| 主按钮悬停 | `--soha-primary-hover` | `#4096FF` | `#3C89E8` | 主操作按钮 Hover (`colorPrimaryHover`) |
| 主按钮按下 | `--soha-primary-active` | `#0958D9` | `#1554AD` | 主操作按钮 Active (`colorPrimaryActive`) |
| 主按钮投影 | `--soha-primary-shadow` | `0 2px 0 rgba(5, 145, 255, 0.12)` | `0 2px 0 rgba(0, 40, 100, 0.28)` | 主按钮微立体底部投影 (`primaryShadow`) |
| 反白文字 | `--soha-inverse` | `#FFFFFF` | `#FFFFFF` | 主按钮内前景文字与图标 |
| 品牌/链接 | `--soha-link` | `#1677FF` | `#3C89E8` | Logo 主色、第 1 栏激活条/图标、链接 (`colorLink`)、展开态会话徽标 |
| 链接悬停 | `--soha-link-hover` | `#69B1FF` | `#65A9F3` | 链接 Hover (`colorLinkHover`) |
| 提示反转底 | `--soha-tip-bg` | `#171717` | `#1F1F1F` | Tooltip、Toast 与未展开会话角标底色（保持中性深黑，不随主色泛蓝） |
| 提示反转字 | `--soha-tip-ink` | `#FFFFFF` | `#EDEDED` | Tooltip、Toast 与未展开会话角标前景文字 |
| 提示轮廓线 | `--soha-tip-border` | `transparent` | `#2E2E2E` | 深色模式下 Tooltip / Toast 细边分隔 |
| 二栏选中底 | `--soha-nav-active-bg` | `#E6F4FF` | `#112545` | 第 2 栏子导航选中冰蓝底（对齐 Antd 6 `colorPrimaryBg`） |
| 二栏选中悬停 | `--soha-nav-active-hover-bg` | `#D9ECFF` | `#15325B` | 第 2 栏选中项 Hover 背景 |
| 二栏选中色 | `--soha-nav-active-ink` | `#1677FF` | `#65A9F3` | 第 2 栏选中图标高亮色（搭配 `stroke-width: 1.8`） |
| 二栏选中边 | `--soha-nav-active-border` | `rgba(22, 119, 255, 0.22)` | `rgba(101, 169, 243, 0.28)` | 第 2 栏选中胶囊冷蓝细描边（预留 `border: 1px solid transparent` 避免位移） |
| 成功语义 | `--soha-green` | `#16805A` | `#61D6A5` | 运行中 / 就绪 / 成功状态 (`colorSuccess`) |
| 警告语义 | `--soha-amber` | `#B4690E` | `#FFC062` | 待审批 / 降级 / 调度中 (`colorWarning`) |
| 危险语义 | `--soha-red` | `#CF222E` | `#FF7B83` | 失败 / 阻塞 / 破坏性确认 (`colorError`) |

### 2.2 主题联动三色流场 Stop（对齐 `OVERVIEW_GRADIENT_PRESETS`）

- 与 [app-theme.ts](./src/theme/app-theme.ts) 中既有的 `OVERVIEW_GRADIENT_PRESETS`（三元组 `stops: [string, string, string]`）对齐：
  - **Light 默认流场 Stop**：`['#1677FF', '#4096FF', '#38BDF8']`，工作区基准不透明度 `0.44`，登录页增强为 `0.56`。
  - **Dark 默认流场 Stop**：`['#1668DC', '#3C89E8', '#22D3EE']`，工作区基准不透明度 `0.38`，登录页增强为 `0.48`。

---

## 03. 品牌标识规范（方案 A 几何对齐）

所有站内矢量徽标与品牌字标已按 **方案 A（等腰六边形精确校准）** 完成几何重绘，参数须严格保持：

- **基准坐标系**：`viewBox="0 0 400 400"`。
- **几何约束**：`T = 34`（外框折臂等宽厚度）、`G = 32`（双臂分离净间隙）、`R = 0`（锐利零圆角转折）；左右对称折臂角度严格遵循 `±30° / 90°` 投影，确保左右外尖角与内折口处于严格水平共线且零重叠（`0 overlap`）。
- **中心同色正六边形核**：中心锚点 `(200, 200)` 嵌入一个与外臂完全同色的正六边形实心核，消除旧版双色徽标中心视觉偏移。
- **仓库实体资产与色值对齐状态**：
  - [opensoha-mark-blue.svg](./public/opensoha-mark-blue.svg) 与 [opensoha-wordmark-blue.svg](./public/opensoha-wordmark-blue.svg) 当前已为 `#1677ff`，与 **`28 × Antd 6`** 主色完全一致，**无需改色**；
  - 仅 [logo.svg](./public/logo.svg) 当前仍为 `#364fc7`（已去除旧双色次菱形）；**已确认（2026-12-16）在 Task151 `B1` 实施时同步统一为 `#1677ff`**，与 [app-theme.ts](./src/theme/app-theme.ts) 主色切换一同落地。

---

## 04. 字体排印、字号阶梯与控件尺寸

| 类别 | 规范标准 | 来源对齐 |
| :--- | :--- | :--- |
| **字体家族** | 无衬线：`Geist`, `-apple-system`, `BlinkMacSystemFont`, `"PingFang SC"`, `"Hiragino Sans GB"`, `"Microsoft YaHei"`, `sans-serif`<br>等宽：`Geist Mono`, `"JetBrains Mono"`, `ui-monospace`, `SFMono-Regular`, `monospace` | OpenDesign + CJK 优化 |
| **正文基准** | `14px / 22px` 常规阅读基准；低字号表格/列表项允许 `13px / 1.5` 紧凑密度 | `theme-system.md` |
| **辅助信息** | `12px / 18px`（表头、时间戳、面包屑、提示文本）；**全站可读文案底线 `12px`**，禁止 `10px–11px` 极小字 | `theme-system.md` + 原型 |
| **控件尺度** | 控件文字 `13px`；标准按钮、输入框与选择器高度 **`32px`**（驳回原型临时 `30px` 高度） | `theme-system.md` + OpenDesign |
| **标题与指标** | 分组/弹窗标题 `16px / 24px`（页面顶栏 `h1` 可为 `14px–16px` SemiBold）；核心 KPI 大数字 `--soha-font-size-metric: 34px`，次级摘要 `22px` | `theme-system.md` |
| **侧栏行高** | 上下文导航条目高度基准 `--soha-sidebar-item-height: 31px` | `theme-system.md` |
| **分拆圆角** | 按 `--soha-radius-control`（控件 `6px–7px`）、`--soha-radius-panel`（二级/内嵌面板 `10px`）、`--soha-radius-lg`（顶层悬浮大卡 `12px–14px`）分拆配置 | `theme-system.md` |

---

## 05. 双轨悬浮导航框架与 10 个工作台

架构由 [app-layout.tsx](./src/layouts/app-layout.tsx) 与 [dual-rail-sidebar.tsx](./src/layouts/dual-rail-sidebar.tsx) 共同驱动：

1. **第 1 栏主工作台轨道（`54px` 固定宽）**：
   - 采用三段式纵向网格 `grid-template-rows: 1fr auto 1fr`：
     - **顶部槽位**：方案 A 品牌徽标入口与明暗主题切换入口。
     - **垂直居中核心组**：`⌘K` 全局命令搜索入口紧邻 **10 个工作台主导航图标**，整体垂直居中停靠，避免高屏下图标堆叠在左上角产生大量空白。
     - **底部工具槽位**：帮助文档、系统消息与当前账户头像菜单。
   - **10 个核心工作台标准映射**（须与前端路由及侧栏分组严格一致）：
     `home`（门户）、`chat`（Heya）、`space`（空间工作台）、`platform`（K8s工作台）、`delivery`（持续交付工作台）、`monitoring`（可观测性工作台）、`compute`（计算资源工作台）、`ai`（AI工作台）、`security`（内网工作台）、`settings`（设置中心）。
2. **第 2 栏上下文图标轨道（`54px` 永久收起态）**：
   - **锁定永久收起**：第 2 栏固定为 `54px` 宽纯图标轨道（`10px 0` 纵向内边距），不恢复传统 `200px+` 文本展开态，文字名称通过悬停气泡提示（Tooltip）即时展示。
   - **自上而下结构**：集群/环境选择器按钮 → `20px` 水平短分割线 → 实时会话停靠坞开关角标 → 当前工作台子模块图标列表。
   - **会话角标显示数学规则**：
     - 计数为 `0` 时完全隐藏角标；
     - 计数 `1–99` 显示真实数字，`> 99` 显示 `99+`；未展开停靠坞时采用中性反转色 `--soha-tip-bg`（`#171717` / `#1F1F1F`）配 `--soha-tip-ink`，展开/激活态切换为 `--soha-link`（`#1677FF` / `#3C89E8`）配纯白字；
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
   - 保留既有品牌标语 *“让人手有限的团队，更轻松地管理、维护和保障业务运行。”* 与版权声明 *“© 2026 Soha 版权所有，由项目贡献者设计与开发。”*。

---

## 10. 第 3 栏数据列表与 `AdminTable` 规范

1. **组件约束与查询共存策略**：
   - 列表页优先复用 `AdminTable`，保留既有受控分页参数（当前页/页大小变化行为）与稳定唯一 `rowKey`。
   - **新改版悬浮卡页面 vs 既有维护页**：在按本规范重设计的悬浮卡片列表页中，次级字段筛选收敛至紧凑筛选弹出框（Popover）并融入连续的工具栏/表头面板，**不在表头上方强行堆叠多行独立筛选栏**；既有未改版维护页（及确实需要常驻可见字段的多条件复杂管理查询页）继续保留 `ManagementQueryPanel` 既有查询区、字段挂载与重置/分页契约，直至独立授权改版迁移。
2. **表格几何与密度**：
   - 吸顶表头高度固定 **`36px`**，背景采用 `--soha-slot`（Light `#FAFAFA` / Dark `#161616`），底部保留 `1px solid var(--soha-line)`。
   - 常规资源列表单行高度 **`48px`**；包含副标题/多标签堆栈的双行摘要列表行高 **`60px`**。
3. **筛选与行操作**：
   - 行内 `···` 溢出菜单触发操作时不得清除用户已勾选的批量选中态。
   - 标准列表统一支持 `10 / 20 / 50 / 100` 分页档位；K8s 全量资源列表通过域内封装 `KubernetesResourceTable`（位于 `src/features/platform/shared/kubernetes-resource-table`）覆盖 `AdminTable` 提供不分页连续虚拟滚动视图与真实 scope/筛选计数，不得将 K8s 不分页默认行为外推到服务端分页目录页。

---

## 11. 第 4 栏详情分栏、第 5 栏停靠坞与第 6 栏预留工具轨道

### 11.1 第 4 栏：详情分栏（映射 `SplitCardDrawerHost`）
- 与 [app-theme.ts](./src/theme/app-theme.ts) 定义的 `DrawerPresentationMode = 'floating' | 'split-card'` 对接，并轨默认启用 `split-card` 右侧悬浮分栏卡片。
- **默认分栏宽度**：持续交付工作台 **`440px`**；K8s 工作台、内网工作台及其他常规详情 **`400px`**。
- **扩展模式**：分栏顶栏提供“加宽分栏”（扩展至主工作区可用宽度的 **`56%`**）与“打开完整详情页”（`full`）双级渐进入口。

### 11.2 第 5 栏 / 底部：实时会话停靠坞（映射 `RealtimeSessionDockProvider`）
- 支持会话类型 `RealtimeSessionKind = 'logs' | 'terminal'`，作用域严格限定在 [types.ts](./src/features/platform/session-dock/types.ts) 所规定的授权工作台 `'platform' | 'delivery'` 内并执行相应权限守卫。
- **停靠方位与尺寸**：
  - 右侧并排停靠：默认宽度 **`388px`**；
  - 底部上下停靠：默认高度 **`300px`**，支持拖拽调整，范围限定 **`180px` 至 `56vh`**。
- **自动停靠退避阈值（`auto` 模式）**：
  - 检测第 3 栏主区剩余可用宽度不足时自动切往底部：持续交付工作台预留阈值 **`660px`**，其他工作台 **`600px`**；
  - 用户手动从底部切回右侧停靠时，主区必须保有至少 **`440px`** 安全最小宽度（且 Dock 自身不少于 `300px`），否则拒绝切右并保留底停靠；
  - 视口宽度 `<= 965px` 时强制停靠底部并锁定右侧停靠开关。

### 11.3 第 6 栏：最右侧工具栏窄轨道（预留 / 暂未启用）
- **对称形态**：与左侧第 1、2 栏窄轨道保持镜像对称，规划为固定宽 **`54px`** 的纵向纯图标悬浮窄轨道卡片，位于布局网格最右端（第 4 栏分栏与第 5 栏 Dock 之外），完全复用同一 `--soha-paper`（或同步开启时的 `--soha-panel-surface`）、`--soha-border`、`--soha-radius-lg`、画布间隙、单色 `AnimatedIcon` 与悬停 Tooltip 规范。
- **当前状态**：因当前版本尚无明确落地的右侧常驻工具需求，本轮**暂不设计具体图标项与交互面板，亦不渲染或占用默认桌面视口宽度（占位 `0px`）**。
- **潜在用途（仅作架构占位，非已批准需求）**：后续如需收编全局常驻轻量工具（例如全局 AI 浮动助手触发器、快捷通知/任务抽屉入口、草稿或插件快捷工具条等），应统一收口至第 6 栏，避免在业务区四角散落浮动气泡或过度拥挤顶栏。
- **空间预算与联动约定**：未来启用第 6 栏时，第 3 栏主内容区可用宽度与第 5 栏自动退避阈值（`660 / 600 / 440px`）必须基于**扣除第 6 栏 `54px` 宽度与单条画布间隙后的净剩宽度**计算；全屏沉浸模式下须随第 1、2 栏同步隐藏；视口 `<= 965px` 时须随第 2 栏同步隐藏或收敛至顶栏入口。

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

## 14. 6 档响应式断点矩阵与落地核对清单

### 14.1 容器查询（`@container`）与视口查询（`@media`）

卡片内部必须优先响应自身容器宽度而非仅依赖屏幕总宽，防止打开第 4 栏详情或右侧 Dock 后内部布局崩塌：

| 维度 | 触发阈值 | 布局自适应行为 |
| :--- | :--- | :--- |
| **主卡容器查询** | `@container <= 810px` | 概览多栏卡片网格从 3/4 列降维为 2 列 |
| **主卡容器查询** | `@container <= 650px` | 页头标题与右侧操作按钮组自动折行对齐，统计磁贴转为 `2x2` |
| **主卡容器查询** | `@container <= 540px` | 详情摘要键值栅格由双列切为单列纵向流 |
| **主卡容器查询** | `@container <= 440px` | 工具栏筛选与次按钮折叠收纳，单列通栏展示卡片内容 |
| **桌面窄屏视口** | `@media <= 965px` | 隐藏第 2 栏上下文图标轨道（及未来启用后的第 6 栏右侧工具轨道，均收敛进面包屑/抽屉切换），强制将 `#dock` 停靠于底部 |
| **平板窄屏视口** | `@media <= 735px` | 隐藏第 1 栏主轨道（改由顶栏菜单抽屉呼出工作台切换），主卡占据 100% 宽 |
| **移动小屏视口** | `@media <= 480px` | 第 4 栏分栏转为全屏覆盖滑出层，内边距收敛至紧凑移动端尺度 |

### 14.2 视觉修改与验收核对清单

- [ ] **Theme 真源一致性**：Light `#FFFFFF`/`#F4F4F4`/`#1677FF`（悬停 `#4096FF`、按下 `#0958D9`）与 Dark `#0A0A0A`/`#000000`/`#1668DC`（链接 `#3C89E8`）均通过 [app-theme.ts](./src/theme/app-theme.ts) 与 `--soha-*` 变量统一下发；`--soha-tip-bg`（`#171717` / `#1F1F1F`）独立于主色蓝，`--soha-nav-active-*`（`#E6F4FF` / `#112545`）准确区分第 1/2 栏层级，无硬编码散落色值。
- [ ] **四卡同色与六栏占位验证**：第 1、2、3 栏、第 4 栏分栏、第 5 栏 Dock 及未来启用后的第 6 栏表面颜色与模糊策略完全一致，不存在左侧深灰+右侧纯白混搭；所有可见顶层悬浮卡通过 flex 高度继承保持底边齐平（严禁硬编码 `calc(100dvh - Npx)`），第 6 栏未启用前保持 `0px` 无多余空白间隙。
- [ ] **方案 A Logo 验证**：[opensoha-mark-blue.svg](./public/opensoha-mark-blue.svg) 与 [opensoha-wordmark-blue.svg](./public/opensoha-wordmark-blue.svg) 保持 `#1677ff` 与主色一致，[logo.svg](./public/logo.svg) 在主题切换时从 `#364fc7` 同步为 `#1677ff`，且在深/浅及任意缩放倍数下尖角共线、中心正六边形无偏色。
- [ ] **控件尺度与可访问性**：常规按钮 `32px`、登录页控件 `44px`、全站字号 `>= 12px`；滑块支持 `20%` 键盘步进与 IME 防误触；`prefers-reduced-motion` 下所有流场与图标动画正确静默。
- [ ] **核心功能零回归**：验证双轨 10 工作台切换、登录 SSO/滑块/会话恢复、`AdminTable` 分页与 `rowKey`、Split Card + Dock 自动退避与全屏 `Esc` 优先退出均保持完整功能。
