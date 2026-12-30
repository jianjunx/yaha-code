# Yaha Code

Yaha Code 是用 **MyGo 原生 UI** 编写的桌面编程助手。可在新任务页选择本机的
Codex、Claude Code 或 DeepSeek Harness。每个会话由创建它的引擎继续处理，消息、
工具调用和审批共用同一套界面。

## 设计语言

界面参考 [Lobe UI Design Tokens](https://ui.lobehub.com/design-tokens)，用 MyGo 原生控件实现。
浅色和深色主题共用一套语义颜色。主操作使用高对比度黑白配色，蓝色标记链接和运行状态，
Git 变更和警告使用独立的状态色。可在设置的「外观」中选择跟随系统、浅色或深色。

[设计说明](docs/design-language.md) 记录了主题、组件和交互细节。

| 界面组件 | 项目里的对应 |
|---|---|
| Prompt Bar | `a.composerWithHeader` — 输入卡内的项目与 Agent 选择器、模型与审批控件、发送按钮 |
| Tool Chips | `compactChip` — 贴合内容的命令/改动/调用芯片，尾部等宽耗时与状态 |
| Thinking | `a.thinkingRow` — 一行折叠轨迹，展开为左侧缩进线的正文 |
| Task Rows | `a.planRow` — 计划卡：34 头部 + 32 行 + 状态标签 |
| Tab Strip | `a.tabBar` — 窗口栏就是标签栏（红绿灯 + 标签 + 右端动作），任务/文件/diff/提交共用一条 |
| File Viewer | `a.fileView` — MyGo 的 `ui/editor`（可编辑、语法高亮、行号、折叠、`⌘S` 保存），我们的配色与折行开关 |
| Diff Viewer | `a.diffTab` / `a.commitTab` — MyGo 的 `ui/editor.DiffView`，整篇文件对比 + 我们的折叠条 |
| Approval Card | `a.approvalCard` — 图标底板 + 标题、命令块、pill 决策按钮 |
| Search | `a.findBody` — 分组结果、等宽行号、分组头底色 |
| Sidebar Nav | `a.sidebar` — 「新建任务」+ 项目分组 + 「最近」、100ms 悬停，项目菜单走右键 |
| File Tree | `a.explorerBody` — 27 行高、11 缩进、连续缩进线、Material 彩色图标、行内改名 |
| Agent Picker | `a.taskAgentChip` / `a.engineRow` — 切换、安装、升级和进度反馈 |
| Context Cards | `a.contextStrip` / `kit.StatusTag` — 来源与状态标签 |
| Diff Table | `a.diffBody` — 对话里的 60 行 diff 卡片（标签里的完整 diff 走 `editor.DiffView`） |
| Chat / Streaming Text | `a.userRow` + `markdown.View/Stream` — Inter 正文、JetBrains Mono 代码 |
| Loading State | `kit.StatusDot` / `kit.Dots` — 1.1s pulse 与三点 loader |
| Code Block | markdown 代码块 + `Inset` 底、12 圆角、发丝描边 |

`internal/design/design.go` 管理两套调色板、圆角、字号、动效和阴影。界面使用随应用分发的 Inter 与 JetBrains Mono，中文沿用系统字体回退。

## 它现在能做什么

**项目与任务**

![侧栏：项目分组，最近展开](docs/recent.png)

- 侧栏按文件夹列出项目，每个项目下面是它的任务（`thread/list`）；置顶的项目、置顶的任务都排在最前
- 项目是切换单位：点开一个任务就进它的项目，标签栏、文件树、Git、搜索、终端一起跟过去；
  每个项目记住自己打开过哪些标签、当前停在哪一个，切回来原样恢复（写进 `state.json`，重启也在）
- 点开任务即 `thread/resume` 恢复上下文，历史轮次从 `thread/turns/list` 读回
- 任务右键：置顶、重命名（`thread/name/set`）、复制任务 ID、中断、归档（`thread/archive`）、
  永久删除（`thread/delete`，会先确认）
- 项目右键：置顶项目、在 Finder 中打开、归档聊天、移除项目——移除只是从侧栏拿掉，聊天还在「最近」里；
  再进入这个文件夹（「切换项目…」）它就回到侧栏
- 「最近」收着所有项目最新的对话，默认折叠；右键它可以连已归档的任务一起列出来
- `⌘[` / `⌘]` 走真实的浏览历史（跨项目也会跟过去）
- 关掉窗口再打开，回来的是合上时的样子：项目、每个项目的标签和当前那一页、侧栏与面板的宽度、
  哪一栏工具开着、终端开没开和多高、文件树展开的目录（`state.json`，原子写，退出前再同步写一次）

**对话**

- 输入框回车发送，首条消息自动开新线程（`thread/start`），带上当前模型、推理强度、
  审批策略和沙盒
- 支持高速模式的 Codex 模型可点击模型菜单中推理强度滑杆左侧的闪电切换速度。空心表示关闭，实心表示开启。默认沿用 Codex 配置，手动选择按项目保存，从下一轮生效。高速模式可能消耗更多额度。
- 助手回答逐字流式渲染 Markdown（`item/agentMessage/delta`），代码块、列表、表格、引用都能画
- 思考摘要可折叠（`item/reasoning/summaryTextDelta`）
- 命令执行显示成终端卡片，输出可展开（`item/commandExecution/outputDelta`）
- 文件改动用 diff 卡片，按行着色并统计 +/−
- 计划清单随 `turn/plan/updated` 更新，每项勾选状态与进行中的高亮
- MCP 工具调用、网页搜索、上下文压缩等条目有统一的行样式
- 底部实时显示 token 用量与上下文窗口

**审批与中断**

- 命令、文件改动、额外权限、需要你选一个选项的问题，都会浮出审批卡片
- 按钮由服务端返回的 `availableDecisions` 决定，不会给出服务端会拒绝的选项
- 审批策略（交互式／步步确认／出错时才问／自动执行）与沙盒（工作区可写／只读／完全访问）
  就在输入框上方，随下一次 turn 生效并记忆
- 运行中可以发新消息 —— 走 `turn/steer` 并入当前这一轮；也可以按停止按钮 `turn/interrupt`

**附件**

- `+` 可以选文件或图片，也可以把剪贴板里的截图贴进来；图片作为 `localImage` 输入发给模型，
  其他文件以 `@路径` 的形式带进消息

**工作区**

- 输入框上方的目录 chip、侧栏「…」菜单、资源管理器根行的右键菜单都能切换工作目录：
  选一个文件夹，整个窗口就搬过去——之后的消息在新目录里开线程，文件树、Git、终端都跟着走
- 目录菜单里列出最近用过的仓库，切换记在 `state.json`，下次启动还在原处

**窗口栏就是标签栏**

![文件和会话并排在标签栏里](docs/panel-file.png)

中间一栏原来那条 44 高的顶栏撤掉了，标题栏换成一排标签，红绿灯、拖拽区、标签都在同一层。
没有地址栏，也没有文件夹面包屑——当前仓库名就在资源管理器根行上。任务、文件、改动 diff、
单次提交都开在同一排标签里：点开一个文件是多开一页，对话还在原来的标签里，来回切不丢上下文。
这条带子**从侧栏右边一直通到窗口右边缘，盖在右侧面板上方**，标签能用到整个宽度；末端固定着
`+`（新建任务）和展开 / 收起右侧面板的按钮，标签再多也不会把它们挤出去。`⌘[` / `⌘]`
前后翻标签，翻到头就停在那儿。

标签是**按项目隔离**的：切到另一个项目就是另一排标签，切回来还是原来那排，停在原来那一页。

- 标签 28 高，激活的那一格是白纸 + 发丝线 + 一级阴影，图标用强调色；运行中的任务标签
  显示脉冲点而不是图标
- 单击文件打开的是**斜体标题的临时标签**：同一时刻只有一个，再点别的文件就把它换掉；双击才真正
  驻留，右键也有「固定标签」。浏览文件不会攒出一排标签
- 标签可以拖着换位置：按住拖 4 DIP 就起拖，松在另一格上就占它的位置，松在空白处排到最后
- 文件标签用跟资源管理器同一套 Material 彩色图标，右侧有折行、复制路径、Finder、外部打开；
  Markdown 还能切预览
- 源码用的是 MyGo 自带的 **代码编辑器**（`ui/editor`）：语法高亮、行号、缩进参考线、
  折叠、多光标选区、`⌘F` 查找，百万行也只排版视口内的行；配色换成我们自己的 token。
  文件标签是**可编辑**的：直接打字、粘贴、`⌘Z` 撤销，`⌘S`（或文件条上的保存按钮）写回磁盘，
  保留文件原来的权限位。改过的标签带一个强调色圆点，文件条上也有；没保存就关标签、
  关全部、切项目或退出，会先问「保存 / 不保存 / 取消」。被外部删掉的文件不会被保存复活，
  保存失败只说失败。文件在磁盘上被改后标签不会自动重载，保存会以标签里的文本为准
  键位按 VSCode：`⌘A` 全选、`⌘F`/`⌘G` 查找、`⌘D` 逐个多选、`⇧⌘L` 全选匹配、`⌘K ⌘0` 折叠、
  `⌘/` 注释开关、`⌘[`/`⌘]` 缩进；标签打开即聚焦，不用先点一下。编辑器持有键盘时，
  `⌘K` 和 `⇧⌘L` 让给编辑器的 chord 与多选，其余位置仍是应用的搜索与明暗切换
- 代码文件默认**不折行**：长行走出编辑器边缘，用底部横向滚动条去看；Markdown（`.md/.mdx/.markdown`）
  默认折行。两种都能用文件条上的「自动折行」随时切换，选择记在标签里
- **自动保存**在设置里选：关闭（只按 `⌘S`）、失焦时（编辑器失去键盘或切走标签就写回）、
  定时（停止打字 1 / 3 / 10 秒后写回）。写盘在后台线程，保存期间继续打字不会丢，
  保存以快照为准。编辑器通过缓冲区版本号判断是否有未保存的改动，无需逐行比较
- 改动用 **差异查看器**（`ui/editor.DiffView`）：整篇文件对比、行内改动按词高亮、未改动行折叠成
  我们样式的胶囊条，还能切成左右并排
- **关闭不用单独的按钮**：指针落在标签上，图标原位变成 `×`（那一格宽度是固定的，所以名字不位移、
  后面的标签也不会被挤动），移开就换回图标；`⌘W` 关当前标签，右键标签可以「关闭其他 / 关闭全部」
- 标签多了横向滚动，不压缩标题；指示条画在标签**上方**的一条轨道里，鼠标离开就隐去，整条轨道
  都能按住拖动；滚轮停在标签上就横向滚，激活的标签（从侧栏、搜索或资源管理器打开的）会自动滑进可视区
- 打开文件的位置会带过去：搜索命中跳行、diff 从 Git 面板打开，都在标签里定位到对应行

**右侧栏：资源管理器 / 搜索 / 源代码管理**

![资源管理器：文件树与 Git 状态](docs/panel-files.png)

左栏与右栏的接缝上各有一条 6 DIP 宽的拖拽带：悬停时出现一条 1 DIP 的强调色竖线，按住拖动就能
改变侧栏或面板的宽度，松手时记进 `state.json`（侧栏 190–420，面板 240–560）。

- **资源管理器**：按真实目录懒加载文件树，行高 27、每层缩进 11，缩进线连通到上一层；
  资源管理器使用 [Symbols](https://github.com/miguelsolorio/vscode-symbols) 原色图标。
  文件树、搜索结果和标签栏共用文件名与扩展名映射，常用目录带有专属标记。
  点文件在标签里打开（单击是临时标签，双击才驻留），选中行有底色，改动的文件在名字右侧
  在行尾标出 Git 字母（`M/A/D/U/!`），和编辑器一样统一贴右边缘，名字不会因为状态跳动。
  根行右侧四个按钮是新建文件、新建文件夹、刷新、折叠全部；新建与重命名都是行内输入框，
  对齐到文件名的起始列。文件可以直接**拖进来**（从 Finder 拖到某一行就导入到那个文件夹，
  重名自动排成「名字 2」），也可以在树里按住拖动换位置——松在文件夹上移进去，松在文件上
  移到它旁边；打开着的标签和展开着的目录都跟着搬到新路径，Git 状态随后刷新。
  键盘跟右键菜单同一套：`⌘C` 复制、`⌘X` 剪切、`⌘V` 粘贴、`⌘⌫` 删除、`F2` 重命名、
  `⌘⌥C` 复制路径、`⌘⌥⇧C` 复制相对路径。删除会先进确认框再移到废纸篓。
  行上右键是完整的菜单：打开、用默认程序打开、新建、在 Finder
  中显示、在终端中打开、在文件夹中查找、添加到聊天、剪切 / 复制 / 粘贴、复制路径、重命名、删除，
  根行另加刷新、折叠全部、显示隐藏文件、切换工作目录
- **搜索**：`⇧⌘F` 打开，边输入边搜（280ms 防抖），用本机的 `rg`（没有就退回 `grep`）；
  支持大小写、全字、正则，以及「包含 / 排除」glob；结果按文件分组、可折叠，命中词单独染色，
  点一条就在标签里打开并定位到那一行。展开替换后可以一次替换整个仓库（先确认）
- **源代码管理**：分支行可以切换本地分支，显示 ahead/behind 与脏点；暂存／未暂存／未跟踪
  三组改动，行内是 +/− 行数，悬停换成暂存与丢弃按钮，组头可以整组暂存或取消；
  点一行在标签里打开 diff（可暂存/取消暂存/打开文件）；下面还有最近提交，点开是这次提交的 patch，
  底部提交框 `⌘↵` 提交

![搜索：命中词高亮、按文件分组](docs/panel-search.png)

![源代码管理：分组、悬停操作、最近提交](docs/panel-git.png)

![深色下的资源管理器：彩色图标照旧](docs/panel-files-dark.png)

![diff 在标签里打开](docs/panel-diff.png)

三个面板共用右侧那一列：没有卡片、没有圆角、没有外边距，和 42 宽的活动栏连成一条从**标签带下沿**
直通底边的平直竖列，两侧各一条发丝线把它和页面、活动栏分开。面板头只有 34 高——一个标题加一个
「…」，刷新、折叠全部这些动作都收进菜单里，不再摆一排按钮；开合面板用标签带最右端那颗按钮。
活动栏上的源代码管理图标右下角挂着**改动文件数**，不用开面板也知道仓库脏不脏。
窗口拉窄时面板先让位（最低 240，给对话列留 300），活动栏 42 始终贴着窗口右边；拉宽回来，
面板自动回到拖拽时记住的宽度。
完整的尺寸、色值、组件结构见 [设计语言](docs/design-language.md)。

**终端**

![终端](docs/terminal.png)

- `` Ctrl+` `` 在对话底部开一个真正的终端：`creack/pty` 起用户的 `$SHELL -l`，程序看到的是 TTY，
  所以颜色、进度条、`git status` 的着色都对
- 输出走一个小型 VT 解析器（SGR 颜色、`\r` 覆盖、擦除、光标回退），能跟上 zsh 的
  提示符重绘；命令**就敲在提示符那一行**（没有独立的输入条）—— shell 最后一行没换行时，
  输入框接在它后面同一行，光标就在真终端里该在的位置；回车送进 shell，`↑`／`↓` 取历史
- **打开就能打字**：抽屉打开、切页签、新建终端、启动时恢复的抽屉都直接拿到键盘，
  光标在提示符后面闪，不用先点一下
- **跟随主题**：浅色白纸深字，深色深底亮字；基础 ANSI 色在两种底上各有一套可读的映射，
  程序自己指定的真彩色不动
- 抽屉有自己的页签条，`+` 可以同时开多个 shell，页签上悬停给关闭位；
  清屏、复制输出、中断、重启收进页签右键菜单，拖动上边缘调高度
- 工作目录一换，里面的 shell 都跟着在新目录重开

## 跑起来

项目在 `go.mod` 中锁定 MyGo `v1.0.0-beta.16`，下列命令使用同一版本的 CLI。

```sh
go tool mygo dev     # 开发：改 .go 文件会重新构建并重启
go tool mygo build   # 打包：build/darwin-arm64/Yaha Code.app 与 dmg
```

安装并配置至少一个引擎。新任务优先使用项目上次选择的引擎，若不可用，依次尝试 Codex、Claude Code 和 DeepSeek Harness。

在 macOS 上，打开「开始新任务」的 Agent 菜单，点击未安装引擎右侧的「安装」。需要本机提供 Node.js 和 npm。安装期间可以关闭菜单，完成后即可选择该引擎。首次使用仍需要按引擎要求登录或配置凭证。

Yaha Code 会复用本机已安装的 CLI。点击「安装」时使用当前 npm 环境执行全局安装，终端和应用可共享同一份程序。全局命令位于 `$(npm prefix -g)/bin`，该目录需在终端 PATH 中。使用 nvm 时，全局安装属于当前 Node.js 环境。

打开菜单时，应用会在后台比较本机 CLI 与 npm 的 `latest` 版本，检查成功后缓存 30 分钟。「升级」会更新全局 CLI，原生安装的 Claude Code 使用 `claude update`。重启应用后使用新版本。ChatGPT 内置的 Codex 由 ChatGPT 管理，跳过版本检查和升级提示。通过 `CODEX_PATH`、`CLAUDE_PATH` 或 `DSH_PATH` 指定的引擎由用户自行管理。

仅当全局安装或升级权限不足时，应用才会回退到用户配置目录的 `yaha-code/engines/`，并提示此次安装仅供应用使用。应用不会自动执行 sudo 或更改 shell 配置。

### Codex

没有指定路径时，macOS 优先使用 `/Applications/ChatGPT.app` 或
`~/Applications/ChatGPT.app` 自带的引擎，无需另外安装终端命令；没有时再查找 PATH、
登录 shell 和编辑器缓存的 Codex CLI。都找不到时，首页会显示 CLI 安装命令、
ChatGPT 账号登录步骤、官方安装指南和「已安装，重新检测」按钮，无需重启应用。
显式传入的路径及环境变量 `CODEX_PATH` 优先于自动查找。

### Claude Code

安装并登录 `claude`，可通过 `CLAUDE_PATH` 指定可执行文件。

### DeepSeek Harness

已联调 [DSH 0.3.0-rc.4 的 ACP profile](https://github.com/deepseek-ai/deepseek-harness/blob/dsh-v0.3.0-rc.4/packages/acp/acp/README.md)。
该版本需要 Node.js `^24.22.3 || >=26.13.1`。

也可以通过终端手动安装。

```sh
npm install -g @deepseek-ai/dsh@0.3.0-rc.4
dsh --version
```

在「设置 → DeepSeek Harness → 模型」管理提供商，或让启动 Yaha Code 的进程继承
`DEEPSEEK_API_KEY`。如自动检测不到 CLI，可设置 `DSH_PATH` 为 `dsh` 的绝对路径。
从 Finder 启动的应用可能无法读取终端导出的环境变量。

#### 提供商和原生配置

- 使用 npm 安装的 Harness 时，点击「添加提供商」可选择内置目录或自定义 API。先单独保存连接，再展开提供商点击「添加模型」，或用「管理模型」批量增删改模型、配置上下文窗口和最大输出 Token。没有模型的自定义提供商会以停用状态保留，添加首个模型后自动启用。自定义 API 支持 OpenAI Chat Completions、OpenAI Responses、Anthropic Messages 和 Gemini。测试连接只访问模型列表接口，部分网关不提供该接口。
- 「添加模型」会自动请求提供商的模型列表。支持搜索名称或 ID、全选搜索结果和跨搜索多选，已配置的模型会自动跳过。直接从提供商展开区点击「批量添加」即可保存。在「管理模型」中点击「加入列表」后可继续编辑，最后统一保存。若网关没有列表接口或需要额外认证，可选择「手动添加」。
- 新增第三方提供商写入 `$DSH_HOME/cordis.patch.yml` 的共享提供商条目。Harness Web 可以使用这些条目，原生 Web 对共享条目的编辑范围有限。已有提供商直接写回原文件。相同 ID 的显示顺序按共享、ACP、Web、TUI 的优先级确定。删除优先级更高的条目会再次显示下一层配置。
- 默认根目录为 `~/.dsh`。各端的配置文件为 `profiles/<profile>/cordis.patch.yml`。Yaha Code 将 Web、TUI 独有的模型配置作为临时补丁传给 ACP，不复制其插件或权限设置。外部修改后重新进入模型页或点击刷新。配置变化后，ACP 空闲时在下一次请求重新连接。
- 密钥保存在 Harness 的 `.credentials.yaml`，不会写入 Yaha Code 的状态文件。留空保留已有凭据。替换共享密钥会影响使用同一凭据的其他配置，删除提供商会保留密钥。请只使用可信的服务地址。

- 网关返回支持的思考档位时会自动导入。未声明的模型可在「管理模型 → 编辑 → 思考档位」中勾选接口支持的等级，保存后从输入框模型菜单切换。仅在接口支持关闭思考时勾选「关闭」。
- 「插件」管理 Harness ACP 的可选插件包及内置工具。可按 npm 包名安装、启停和卸载可移除的插件包。插件会在本机执行，请只安装可信来源的包。更改在 DSH 空闲后下次发送时加载。

#### 会话

- 在「协作」或输入框的图层按钮开启智能体团队协作。默认沿用 Harness 会话设置，手动切换按工作区保存。主智能体按需创建队友，可能增加用量。
- 在「开始新任务」选择 DeepSeek Harness。首次发送时启动 `dsh --profile acp`，
  读取会话支持的模型和推理强度。未选模型或原模型已不可用时，默认使用可用列表中的第一项。列表为空时沿用 Harness 的会话默认值。图片输入取决于握手返回的能力。
- 输入框下方的权限菜单与「设置 → DeepSeek Harness → 权限」同步，按项目保存。默认「请求批准」（工作区可写），另可选「跟随 DSH」「只读」和「完全访问」（需确认）。切换后下次发送时自动重连 ACP，使用临时插件通过 Harness 原生预设服务更新并核对会话权限。切回「跟随 DSH」会恢复原生默认预设。不会修改用户的全局权限配置。
- 如果其他 DSH 会话正在执行，切换到不同权限需要等其完成后重试。客户端响应 DSH 发起的单次审批。可同时运行多个会话，
  同一会话正在执行时可停止任务，或保留草稿等结束后再发送。
- DSH 负责上下文恢复。ACP 不回放历史，所以 Yaha Code 只列出从本应用创建的
  DSH 会话。已结束轮次的消息、思考和工具输入输出以明文 JSONL 保存在系统用户配置目录的
  `yaha-code/deepseek/` 下。移除本地记录不会删除 DSH 自己的会话。

## 测试

```sh
go test ./...                        # 单元测试，用一个假 app-server 驱动协议
go tool mygo vet .                   # 检查原生 UI 的信号绑定和组件生命周期
# 可选，使用本机 DSH 和本地模拟模型服务验证 ACP 与会话恢复
YAHA_TEST_DSH="$(command -v dsh)" go test -count=1 ./internal/deepseek -run TestHarnessLocal
```

终端与仓库读取各有自己的单元测试：`internal/shell` 用喂进解析器的字节流钉住提示符、
覆盖写、擦除与配色，`internal/workspace` 用临时目录和临时仓库钉住文件树、搜索与
`git status` 的解析。

真实 CLI 的集成测试默认跳过，打开后会真的花一点额度：

```sh
MYCODEX_REAL=1 go test ./internal/codex -run TestRealServer -v          # 只读：线程、模型、账号
MYCODEX_REAL_TURN=1 go test ./internal/codex -run TestLiveApproval -v   # 审批 → 执行 → 归档
MYCODEX_REAL_TURN=1 go test ./internal/codex -run TestLiveInterrupt -v  # 中断与 steer
MYCODEX_REAL_TURN=1 go test ./internal/codex -run TestLiveImageInput -v # 图片输入
```

视觉回归不用开窗口：`MYCODEX_RENDER=/tmp/shots go test ./internal/agent -run TestRenderScreens`
会把首页、对话、标签页、文件视图、diff、三个面板、审批、问题卡片、错误态渲染成 2x PNG，
浅色与深色各一份（`*-dark.png`）。

### 界面性能回归

局部交互优先更新对应的 `region`。处理流式事件时，先保存增量，再根据可见内容决定刷新范围。只有行的增删、分组或等待状态发生变化时，才需要重建消息列表。切换整个工作区时可以刷新窗口。

以下测试不连接模型。交互测试检查操作结果、窗口和消息列表是否被意外重建，以及其他面板的滚动条是否闪现。

```sh
go test ./internal/agent -run 'Test(LocalActionsKeepWindowMounted|SidebarFoldsKeepOtherScrollbarHidden|ExplorerBranchRefreshAndSelection|StreamingActivityKeepsTranscriptMounted|GitDirectoryMarksFollowStatus)'
go test ./internal/kit -run 'Test(ActivityClock|ReducedMotion|LoadingState|ThinkingState)'
go test ./internal/agent -run '^$' -bench 'Benchmark(ChatDelta|ChatGroups|SidebarGroups|ExplorerGitMarks)$' -benchmem -benchtime=350ms -count=3
```

在同一台机器上比较改动前后三次运行的中位数，关注耗时、分配字节数和分配次数。`ChatDelta` 测量 300 轮历史下处理一段隐藏思考或折叠命令输出并推进一帧的开销。`ExplorerGitMarks` 测量 1000 个改动文件的标记更新和 500 次目录查询，不含 Git 命令执行时间。

原生窗口可用 `MYGO_FRAME_STATS=1 go run .` 记录耗时超过 8 ms 的帧。保持窗口可见，分别观察空闲、等待回复、连续输出和两侧栏展开收起。计时日志本身有开销，测 CPU 和常驻内存时应关闭它。多次重复相同操作，比较每轮结束后回到空闲时的内存，避免把累计分配量当成常驻内存。

## 代码在哪

```
main.go                   启动
internal/codex            app-server 的传输与协议：JSON-RPC、线程/轮次、条目解析、审批
internal/design           两套调色板、圆角、动效时长、MyGo 主题
internal/brand            应用图标与侧栏 logo 共用的记号与绘制，tools/icon 由它导出 PNG
internal/kit              按钮、标签、卡片、图标等可复用控件
internal/kit/treeicons    Symbols 的 SVG 图标、主题映射和 MIT 授权文件
internal/agent            窗口：状态、事件、侧栏、对话、输入框、审批卡片
internal/agent/tabs.go    标签栏：任务/文件/diff/提交共用一条，开关与切换、拖拽
internal/agent/projects.go 项目：每个项目的标签、置顶、最近、项目菜单
internal/agent/fileview.go 文件视图：行号、折行、图片、Markdown 预览、提交 patch
internal/agent/panel.go   右侧栏的外壳：纯平一列、展开/收起、34 高的面板头与「…」菜单
internal/agent/explorer.go 文件树：懒加载、行内新建/重命名、剪切复制粘贴、右键菜单、Git 装饰
internal/agent/finder.go  仓库搜索：防抖、选项与过滤、分组、替换
internal/agent/gitpanel.go 源码管理：分支、分组、暂存/丢弃、diff、提交、历史
internal/agent/theme.go   外观：三种模式、窗口 chrome、切换入口
internal/agent/settings_modal.go 软件设置与按已安装 Agent 分组的导航
internal/agent/agent_settings.go Agent 专属页签、权限和连接信息
internal/agent/settings_{models,providers,skills,mcp}.go 模型、技能与 MCP 的列表和编辑表单
internal/agent/appmenu.go 应用菜单：文件、显示，加系统的 App/Edit/Window
internal/agent/terminal.go 终端抽屉
internal/shell            pty 上的 shell 与 VT 行缓冲
internal/workspace        目录、搜索、Git 的只读封装，不依赖 UI
```

`internal/codex` 不依赖 UI，可以单独拿来当 Codex app-server 的 Go 客户端用。

## 快捷键

| 键 | 作用 |
|---|---|
| `⌘N` | 新建任务 |
| `⌘K` | 搜索任务（源码编辑器聚焦时让给它的折叠 chord） |
| `⌘B` | 资源管理器 |
| `⇧⌘F` | 仓库搜索 |
| `` Ctrl+` `` | 终端 |
| `⌘W` | 关闭当前标签 |
| `⌘S` | 保存当前文件标签（有未保存修改时） |
| `⌘,` | 设置 |
| `⌘[` / `⌘]` | 上一个 / 下一个标签 |
| `⇧⌘L` | 浅色 / 深色（源码编辑器聚焦时让给「全选匹配」） |
| `⌘↵` | 提交（提交信息框内） |

按 `⌘,` 或点击右侧齿轮打开设置。按 `Esc` 可退出编辑表单，再按一次关闭设置。

### 软件与 Agent 设置

软件设置包含外观、编辑器、工作区和关于。Agent 设置只列出已就绪的引擎。
选择设置页不会切换当前会话。每个项目分别记录各 Agent 的模型选择、推理强度和权限。
模型列表中的自定义条目、显示名称和隐藏状态按 Agent 保存，跨项目生效。

在「设置 → 对应 Agent → 连接 → 对话输入」可单独开关「预测下一条输入」。回复结束且输入框为空时，建议会以灰字显示。按 `Tab` 填入草稿，编辑后按回车发送。按 `Esc` 或直接输入可忽略建议。

- Codex 默认开启，优先使用原生预测。只有 CLI 明确返回不支持该接口时，才会用当前模型额外请求一次预测。原生预测超时、返回空建议或发生其他错误时不会重试。
- Claude Code 默认开启，使用 CLI 的原生预测，可能计入用量。
- DeepSeek Harness 默认关闭。开启后使用当前模型单独请求预测，需要 npm 安装的 Harness 和可识别的提供商配置。

Codex 的备用预测和 DeepSeek Harness 的预测会消耗额外额度。应用最多附带本轮用户消息的前 500 个字符和最后一条回复的末尾 1200 个字符，排除工具输出。预测在会话外运行，不写入聊天记录。

| Agent | Skills 的新建和导入位置 | MCP 生效方式 |
|---|---|---|
| Codex | 项目或用户的 `.agents/skills` | 修改 Codex 用户配置并请求重载，其他配置层只读 |
| Claude Code | 项目或用户的 `.claude/skills` | 下次发送时通过 `--mcp-config` 追加服务 |
| DeepSeek Harness | 项目或用户的 `.dsh/skills` | 新建或重新连接 ACP 会话时附加服务 |

- **模型**在 Codex 和 Claude Code 下支持添加、编辑和删除自定义条目，内置模型可以改显示名称、隐藏和恢复。请填写已配置服务支持的模型 ID。DeepSeek Harness 按[提供商和原生配置](#提供商和原生配置)管理模型，最终可用选项由 ACP 会话决定。
- **Skills** 支持新建、导入目录、编辑本地 `SKILL.md` 和移到废纸篓。插件提供的技能由插件管理。Claude Code 和 DSH 分别遵循 `CLAUDE_CONFIG_DIR`、`DSH_HOME`。DSH 也能发现共享的 `.agents/skills`，编辑共享技能可能影响其他兼容工具。
- **MCP** 支持 HTTP(S) 和本地命令，每个参数单独一行。Claude Code 与 DSH 页管理 Yaha Code 添加的服务，保留 CLI 原有配置。附加服务按 Agent 保存在本机 `state.json`，对所有项目生效。请仅使用可信服务，避免在地址和参数中填写密钥。
- **权限和扩展**按引擎区分。Codex 提供审批策略、沙盒、钩子与插件。Claude Code 提供权限模式及当前会话报告的扩展。DSH 可跟随原生配置或选择项目权限预设。

菜单栏是应用自己的：文件（新建任务 / 打开文件夹 / 保存 / 关闭标签）、显示（资源管理器 / 搜索 /
版本 / 终端 / 切换外观 / 设置）、加上系统的 App 菜单、编辑菜单和窗口菜单（`⌘M` 最小化从这里回来）。
「关闭标签」是普通菜单项而不是系统 Close——原生 Close 走 `performClose:`，会把整个窗口连同应用一起关掉。

资源管理器里另有一套：`⌘C`/`⌘X`/`⌘V` 复制剪切粘贴、`⌘⌫` 删除、`F2` 重命名、
`⌘⌥C`/`⌘⌥⇧C` 复制（相对）路径——先选中一行。

## 一些实现上的取舍

- 界面状态只有一份 `App`，服务端的事件通过 `win.Update` 回到 UI 线程，所以没有锁竞争
- 用户消息先本地插入（`local-*` id），服务端确认后由真实条目替换，输入不会闪
- 审批请求的回包形状由协议决定（命令与文件改动是 `{"decision": ...}`，问题是按 question id
  组织答案），这几处都用真实 CLI 的集成测试钉住了
- 终端没有假装自己是 xterm：它只实现行内需要的 VT 子集（颜色、回车覆盖、擦除），
  所以 `vim`、`htop` 这类直接寻址屏幕的程序不保证能画；普通命令、`go test`、`git` 都正常
- 项目就是文件夹：打开别的项目里的任务会把整个窗口搬过去，所以资源管理器、Git、搜索、终端
  永远和标签栏在同一个项目里；每个项目的标签单独存，切回来接着看
- 外观切换不动组件代码：`design.SetMode` 在 `view()` 最前面换 token，markdown 主题按模式重建，
  窗口底色与 AppKit 外观同步，系统换肤时也会跟着重画

