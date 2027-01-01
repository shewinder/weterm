# WinderShell

Windows x64、WebView2。双击 `dist/WinderShell.exe` 运行，不需要安装开发工具。默认进入「开始」页，可直接填写地址连接 Telnet/SSH。右上角「FTP 服务」用于临时文件交换，MCP 支持 Agent 直接建立 SSH / Telnet 连接，也能接管桌面委托的已有标签。FTP 默认关闭，终端不执行本机命令。

同一 Windows 用户下，重复启动会唤起已有窗口，包括已最小化或隐藏到托盘的窗口，不会重复启动 FTP 或 MCP。数据目录为 `%APPDATA%\WinderShell`。

## 使用工作区

- `Ctrl+Shift+D` 或标签栏 `+` 旁的「复制标签」在同一窗口重新连接当前设备，无需先保存会话。副本在标签栏和侧栏显示为「设备名 (2)」「设备名 (3)」等，关闭标签不会改变其他标签的编号。新标签独立收发，默认人工控制，不复制屏幕、命令历史或 MCP 托管状态。连接时填写的临时凭据仅在标签存续期间加密保留在内存中；在终端内手动输入的登录信息不会重放。终端中的 `Ctrl+D` 仍发给设备。
- `Ctrl+Shift+N` 或标签栏 `+` 打开新的连接表单；点「开始」可回到工作区。真实连接的标签显示会话名称或主机，底栏显示协议、完整地址、编码和回车方式。断开后在终端按 `Enter` 或点底栏「重新连接」即可在原标签重连，保留滚动历史，复用该标签的连接参数，不重放输入或恢复 Agent 托管。
- 默认将终端显示的回显保存为 UTF-8 纯文本，不另记按键、未回显的输入或控制序列。右键标签 →「打开会话日志」直接使用系统默认文本编辑器。标签关闭后可从「最近连接」顶部的文件夹按钮、「设置 → 打开日志目录」或 `%APPDATA%\WinderShell\logs` 按时间、主机和端口找到 `.txt` 文件。复制标签会新建文件，原标签重连后继续写入同一文件。「设置 → 自动记录会话」只影响新建标签。
- `Ctrl+Shift+K` 打开搜索框，可按名称、IP、端口或分组筛选。上下键选择，回车确认。「直接连接（明文）」会直接连接 Telnet；`ssh://host:2222` 会预填 SSH 参数并等待认证。IPv6 带端口示例：`[2001:db8::1]:23`。
- 连接页「更多设置」可填会话名称和分组。点「保存会话」即可保存，不要求先连接。开始页单击侧栏记录载入配置；终端打开时单击只选中记录，不切走终端。双击或按 `Enter` 直接连接。
- 右键已保存的会话或点 `…`，可编辑、复制、重命名、移动到分组、收藏、复制主机地址或删除。侧栏选中会话后可用 `F2` 重命名、`Ctrl+D` 复制、`Delete` 删除。副本使用独立 ID，不复制保存的密码或收藏状态。删除会话不会中断在线连接。
- 会话管理顶部可新建一级分组（可为空），右键分组可在组内新建会话、重命名或删除分组。拖动会话到目标分组即可移动。删除分组只把会话移至「未分组」，不删除会话或密码。分组折叠状态随工作区保存。
- `Ctrl+Shift+B` 切换侧栏，`Ctrl+Shift+F` 查找终端输出，`Enter` / `Shift+Enter` 切换匹配，`Esc` 关闭。焦点在终端时，`Ctrl+K/N/B/F` 直接发送给设备；终端外仍可省略 `Shift`。`Ctrl+Tab` / `Ctrl+Shift+Tab` 切换标签，`Ctrl` 加 `+` / `-` 调整字号，`Ctrl+0` 重置。
- 终端右键默认有选区复制并取消选区，无选区粘贴。`Shift+右键` 打开复制、粘贴和全选菜单，也可在设置中把右键改为显示菜单。`Ctrl+C` 有选区时复制，否则向设备发送中断；`Ctrl+Shift+C` 仅复制。`Ctrl+V` / `Ctrl+Shift+V` 粘贴，包含换行（含末尾换行）需确认。托管及断开时可复制，不能粘贴。
- Go 后端将会话、分组、最近 20 个连接、字号和右键偏好保存在 `%APPDATA%\WinderShell\workspace.json`。文件不存在时自动从旧 WebView 本地存储迁移，写入成功后才清除旧记录。若文件损坏，程序保留原文件，不用空库覆盖。
- 手动 SSH / Telnet 连接默认勾选「记住密码」。填写密码并成功建立连接后，自动保存到会话库，下次双击会话或最近连接即可重连。自动新增的账号仅供桌面使用，不加入 Agent 的 SSH 账号索引。仅保存表单输入的密码，不记录终端内输入或私钥口令。Telnet 以建立网络连接为准，不判断设备登录结果。「保存会话」仍可在连接前主动保存。密码由 Windows DPAPI 加密，单独存放。临时连接可取消勾选；移除已有密码请取消勾选并保存会话，或删除会话。最近记录不包含密码，只有仍与已保存会话的协议、地址、端口和用户名一致时，才会复用其密码。
- Telnet 的用户名和密码都可留空。登录时识别 `Username:`、`User name:`、`Login:`、`Password:` 及常见中文提示，按当前编码和回车方式各填写一次。只提示密码的设备可只填密码。手动输入、委托给 Agent 或超过 30 秒会停止自动填写；未识别的提示可直接在终端操作。Telnet 传输为明文，仅用于可信网络。
- 左下角「设置 → 开发模式」可临时显示 IPC 诊断信息。自动化测试使用隔离的工作区和本机回环服务。

### 终端方案

在「设置 → 管理终端方案」或连接页方案旁的设置按钮中编辑默认方案，或新建、编辑、复制、删除其他方案。默认方案不可改名或删除；新建空白连接时自动采用默认参数。连接页只列出适用于当前协议的方案。选「自定义」可在当前参数基础上单独调整，不改动方案、地址、端口、账号或凭据。重新打开自定义会话时，点方案旁的箭头展开参数。

- 内置「默认」使用 UTF-8、DEL，Telnet 回车为 CRLF，SSH 回车为 CR。SSH 终端类型默认 `vt100`，也可选择 `xterm` 或 `vt220`，用于 SSH 的 PTY 请求。
- Telnet 可补充用户名和密码提示，如 `Account ID:`、`PIN:`。每行一条，包含实际标点，忽略大小写和首尾空白，按整行文本匹配，不是正则表达式。每类最多 12 条，每条最多 80 个 UTF-8 字节。内置提示仍生效。
- 会话和最近连接保存的是当时的参数，不绑定方案。重新打开非默认配置时显示「自定义」。修改或删除方案不影响已有会话；要更新某台设备，重新选择方案并保存会话即可。
- 旧工作区加载时保留已有编码、回车和退格设置，下次保存时写入版本 2。MCP 使用已保存 SSH 账号连接时也会采用该会话的终端参数；直接 `open` 新建 Telnet 仍由 Agent 处理登录。

### 快捷命令

在终端底部点 `＋` 新建，单击执行，悬停预览，右键编辑、复制或删除，拖到其他按钮上排序。底栏「快捷命令」可隐藏或恢复整行。所有标签共享命令和顺序，保存在 `workspace.json`。内容按原文存储，不要写入密码。只运行自己信任的脚本。

**简单命令**每行一条，按当前终端的编码和回车设置发送。「自动回车」默认开启，关闭只影响最后一行。行间延时 0–10000 毫秒，不等待回显。可为每个按钮设置颜色和执行前确认。

- `display interface {{input:接口名}}` 会弹出输入框，同名参数每次执行只问一次。取消或变量不可用时整条快捷命令都不发送。
- `{{host}}`、`{{port}}`、`{{username}}` 来自本次连接；`{{local_ip}}` 是建立这条连接实际使用的本机 IP。
- `{{ftp_ip}}`、`{{ftp_port}}`、`{{ftp_user}}` 取运行中的 FTP 服务信息。监听所有 IPv4 网卡时使用本连接源地址。

**JavaScript** 使用 goja，同步执行，不做 `{{...}}` 替换。例：从设备回显中提取唯一的启动配置文件路径，再查看文件。请根据设备输出调整匹配规则，使用提取结果之前校验允许的字符和匹配数量。

```js
const out = term.exec("display startup");
const files = [...out.matchAll(/^\s*Startup saved-configuration file:[ \t]*(flash:\/[\w.-]+)[ \t]*$/gm)];
if (files.length === 1) term.exec("dir " + files[0][1]);
else term.message("未找到唯一的配置文件");
```

- `term.log("当前视图", term.currentLine())`、`term.warn("检查提示符")`、`term.error("未找到设备")` 在当前标签的底部面板打印信息、警告、错误。支持多个参数，数组和对象按 JSON 显示。打印不等待确认，`term.error()` 不终止脚本；需要终止请用 `throw Error(...)`。`term.message()` 仍是阻塞弹窗。
- 每次运行首次打印时展开面板；点「脚本输出」折叠或展开，拖动上边缘调整高度。可复制、清空，切换标签不串台。输出只在内存中保留到关闭标签，不发送给设备、不写入会话日志。单条超过 16 KiB 截断，每标签最多保留最近 500 条、约 256K 个 UTF-16 码元，高频输出优先保留新记录。请勿打印密码等敏感信息。
- `term.screen()` 返回当前连接已渲染的终端画面（以 LF 分行，不含滚动历史），`term.currentLine()` 返回光标所在的整行，保留缩进及已输入的文字。两者不发送按键，不消费 `wait` 的输出；最多等 2 秒同步**已收到**的回显，超时中止。它们不等待未来输出，发送后请先用 `exec` 或 `wait` 等到目标提示符。
- `term.exec(line, timeoutMs = 10000, endText = "")` 发送单行并回车，返回从发送时起的新回显（含命令回显及结束标记，移除常见 ANSI 转义、统一为 LF）。默认根据末行 `<设备>`、`[设备]`、`#`、`$`、`>` 等提示符和 100 毫秒静默判断结束，并非设备执行成功的保证。特殊提示符可传入确切结束文本。注意避免匹配命令自身的回显。
- `term.send(text)` 不自动回车，`term.sendLine(line)` 自动回车，均不等待。`term.wait(text, timeoutMs = 10000)` 从最近一次发送或等待结束处起，返回直到指定文本首次出现的回显；同批剩余内容可继续等待。`exec` 和 `sendLine` 拒绝换行及控制字符。
- `term.sleep(ms)` 延时；`term.input(title)` 返回单行输入；`term.confirm(text)` 返回布尔值；`term.message(text)` 显示消息。`term.host`、`term.port`、`term.username`、`term.localIP`、`term.ftpIP`、`term.ftpPort`、`term.ftpUser` 对应上述连接和 FTP 信息（FTP 未启动时相关属性为 `undefined`）。
- 单次运行绑定点击时的连接，切换标签不会改变目标。已委托、已断开的连接不可执行。执行期间锁定该连接的手动输入和委托，可点「停止」；停止不会撤回已发出的命令。断开、超时或回显被截断会终止运行。
- 脚本由同一 EXE 的独立子进程执行，不提供 WebView、Node.js、文件或系统命令接口。脚本没有整体时限、累计调用次数、累计发送量或发送频率限制。每个标签可独立运行一个任务；切换标签不会停止后台脚本，返回对应标签点击「停止」即可中断，不会向设备发送 Ctrl+C。后台脚本的交互弹窗等切回该标签再处理。单个脚本进程仍限制为 256 MiB，单次发送最多 65536 字节。高频操作请自行控制节奏。

### 等待回显和发送按键

`term.expect(markers, timeoutMs = 10000)` 与 `term.wait()` 共用读取位置。匹配区分大小写的字面串（1–32 个非空串，合计最多 4096 个 UTF-8 字节），按已收到的文本中最早出现的位置选择，同位置按数组顺序。过滤常见 ANSI 转义，换行归一为 LF，保留缩进。命令本身的回显也会命中，请选择不出现在输入里的标记。

```js
// 示例：按实际设备的提示符调整，并限制翻页次数。
term.sendLine('display interface brief');
for (let page = 1; page <= 20; page++) {
    const r = term.expect(['---- More ----', '<SW1>', 'Error:'], 5000);
    term.log(r.output);
    if (r.timedOut) { term.warn('等待超时，先检查设备状态，不重发'); break; }
    if (r.index !== 0 || page === 20) break;
    term.sendKey('Space');
}
```

- 命中时 `index` 是从 0 开始的下标，`matched` 是命中的字符串，`output` 包含截至匹配结束的文本，`timedOut` 为 `false`。连续等待会读取上次匹配后尚未消费的文本。新的发送动作会从当时的输出位置重新开始。
- 超时返回 `{index: -1, matched: "", output: "已收到的部分回显", timedOut: true}`，本次回显已消费，不自动重发。超时参数为非负整数毫秒，0 只检查已有输出。`term.expect()`、`term.wait()` 和 `term.exec()` 可显式传 `Infinity` 无限等待（省略仍为 10 秒），`term.sleep()` 接受有限毫秒数。断线、手动停止、历史截断或单次等待回显超过 1 MiB 仍会中止运行。`term.wait()` 超时仍中止脚本。
- `term.sendKey(key)` 不额外回车，支持 `Enter`、`Space`、`Tab`、`Backspace`、`Escape`、`Ctrl+C`、`Up`、`Down`、`Left`、`Right`，区分大小写。回车和退格遵循会话设置。

### JavaScript 公共脚本

在「设置 → 打开 JS 脚本目录」中打开 `%APPDATA%\WinderShell\scripts`，用外部编辑器保存 UTF-8 `.js` 文件。打开目录时会补齐缺失的 `windershell.d.ts` 和 `jsconfig.json`，不会覆盖已有文件。用 VS Code 打开整个 `scripts` 文件夹，输入 `term.` 查看中文提示。只导入可信脚本：模块顶层代码会执行，也可以调用当前连接的 `term`。

例如，新建 `huawei.js`，只识别指定设备的系统视图，不把接口子视图或未发送的命令当成系统提示符：

```js
export function isSystemView(name) {
    const line = term.currentLine().trim();
    return [`[${name}]`, `[~${name}]`, `[*${name}]`].includes(line);
}
```

在 JS 快捷命令中显式导入（将 SW1 换成实际设备名）：

```js
import { isSystemView } from './huawei.js';
if (isSystemView('SW1')) term.sendLine('display this');
else term.message('请先进入 SW1 的系统视图');
```

快捷命令从脚本根目录解析相对路径，模块内从自身目录解析。支持静态命名、别名、默认、整库及副作用导入，模块在一次运行中只初始化一次，下次运行重新读取。仅支持目录内普通 `.js` 文件，不支持链接、循环依赖、动态导入、npm 或网络模块。每次最多加载 128 个公共脚本，源码合计最多 1 MiB。运行不需要 Node.js。

## 构建与验证

从源码构建需要 Go 1.27.3+、Node 22.12+、npm。脚本优先使用 .tools/go/bin 下的本地 Go。首次安装依赖需要联网，不需要 Bun。在本目录运行：

```powershell
.\dev.ps1 -BuildOnly  # 生成 TypeScript 绑定、构建前端、运行 Go 测试并生成 dist/WinderShell.exe
.\dev.ps1 -Smoke      # 另以隐藏窗口检查 WebView2、终端缓冲区和双客户端 MCP 链路
.\dev.ps1             # 构建并运行
```

构建只发布 `dist/WinderShell.exe`。新版编译成功后，脚本会结束从该路径运行的旧实例并覆盖文件，当前连接会断开。其他目录的同名程序不受影响。

### GitHub Actions

推送到 `main` 或向 `main` 提交 PR 时，`Windows build` 会在 Windows x64 上运行 `dev.ps1 -BuildOnly` 和 `go vet ./...`。成功后打开 **Actions → Windows build → 对应运行记录 → Artifacts**，下载 `WinderShell.exe`，保留 14 天。也可以点 **Run workflow** 手动构建，按需勾选 WebView2 桌面烟测。

推送 `v主版本.次版本.修订号` 格式的标签会触发正式发布。在要发布的提交上执行（每次使用新版本号）：

```powershell
git tag v0.1.0
git push origin v0.1.0
```

构建和检查通过后，工作流自动创建 GitHub Release，将同一次构建的 `WinderShell.exe` 附到 **Releases → Assets**。普通分支推送、PR 和手动构建不会创建 Release。

手测：连接本机回环 Telnet 服务，检查输入、回显、退格、窗口调整、滚动、中文输入法及选中复制。

internal/live 管理设备连接；cmd/weterm 绑定 Go 服务并推送更新通知；cmd/weterm/frontend/TerminalPane.tsx 按会话串行获取增量并交给 xterm.js。revision 以 Unicode 码点计数，每个会话保留最近 65536 个码点。cmd/weterm/frontend/adapter.ts 由 MyGo 生成。internal/live 与 internal/ftp 分别实现设备连接和独立文件服务。

## 阶段 02：终端快照

xterm.js 是唯一的屏幕解释器。写入回调后读取 active buffer 的 baseY，而不是随手动滚动变化的 viewportY。Go 保存当前网格文本、主/备用屏、零基光标列和行、网格尺寸及 revision。开发模式中可查看已确认的 revision。仅窗口尺寸变化也会更新快照。历史记录含控制字符，屏幕只保留每行可见文本及光标前的空格；两者不可互相替代。

`dev.ps1 -Smoke` 通过本机回环 Telnet 和 MCP HTTP 检查首屏、托管及屏幕回传。

## HTTP API · Agent 直接接入

右上角「MCP / API」→「HTTP API」→「复制给 AI」，将说明粘贴到能访问 WinderShell 的 AI 工具中，再告诉它目标设备和任务。复制使用实际监听端口，不使用未应用的修改。默认选中本机回环地址，无需令牌。远程工具请选择可达的网卡地址，此时「复制给 AI」仅含 Bearer 占位符。「复制（含令牌）」会把当前令牌和说明一起复制，只应粘贴给可信工具。

把 `http://127.0.0.1:18765/api/v1` 交给本机 Agent，让它先 GET 这个地址。`GET /api/v1` 和 `GET /api/v1/help` 直接返回 JSON 使用说明，包含接管流程、接口参数、请求示例和响应字段，不会接管终端。更改过监听端口时请替换 `18765`。

WinderShell 在现有监听端口同时提供普通 JSON API，不需要 MCP 客户端。通过局域网或 VPN 访问时，帮助和操作接口均需 `Authorization: Bearer <令牌>`。API 调用共用一个控制身份，不要求注册 Agent。请求断开不会主动释放已经托管的会话；`release` 保留连接，桌面公开委托的标签恢复等待接管，API 新建的标签恢复人工控制。

| 方法和路径 | 用途 |
| --- | --- |
| `GET /sessions` | 列出 API 自己建立及当前委托给它的会话 |
| `POST /sessions` | 新建 SSH / Telnet 连接并开始托管 |
| `GET /sessions/{id}?since=0&wait_ms=1000&quiet_ms=120` | 读取输出增量和当前屏幕 |
| `POST /sessions/{id}/interact` | 发送动作并读取输出 |
| `POST /sessions/{id}/release` | 释放控制权，保留连接 |
| `DELETE /sessions/{id}` | 关闭 API 建立且仍由 API 控制的连接 |

例如，创建 Telnet 会话：

```http
POST /api/v1/sessions
Content-Type: application/json

{"host":"192.0.2.10","protocol":"telnet","port":23,"wait_ms":1000}
```

交互动作格式与 MCP 相同：`{"actions":[{"line":"display version"}],"wait_ms":1000}`。返回值包含 `session_id`、`new_output`、`screen`、`revision`、`screen_pending` 等字段。读取时把上次的 revision 作为 `since`；如果 `screen_pending` 为 true，稍后继续 GET，不要重发输入。错误统一返回 `{"error":{"code":"...","message":"..."}}`。未知 JSON 字段会忽略。

## MCP · 桌面会话接入

先启动 `dist/WinderShell.exe`，点击右上角「MCP」确认服务已就绪。同一 Windows 用户只运行一个正常实例。WinderShell 内置 MCP Streamable HTTP 服务，默认只监听本机回环地址 `http://127.0.0.1:18765/mcp`。Agent 配置直接使用 URL：

```json
{
  "mcpServers": {
    "windershell": { "url": "http://127.0.0.1:18765/mcp" }
  }
}
```

在「MCP → 监听端口」输入 1–65535 的整数，点击「应用端口」即可切换，无需重启。即使启动时端口被占用也可在此修改或重试。本机与远程共用同一端口，设置保存在 `%APPDATA%\WinderShell\mcp.json`。新端口被占用时保留原监听。切换成功后请更新 Agent 的 URL 并重新连接，原远程令牌不变。旧版本未保存端口，升级后使用新默认值 `18765`。

升级后请重新连接 Agent 并刷新工具列表。MCP 服务 `0.11.0` 支持在 `actions` 中使用 `expect` 等待回显。`open` 直接建连，不公开会话库、未共享连接、FTP 或保存的凭据。一个进程只能占用一个监听端口。

### 使用已有终端

1. **连接设备 → 点击「完全托管」**。登录完成后即可在 SSH / Telnet 标签上操作，不需要先启动 Agent。
2. 默认「任意客户端」：可访问 MCP 的客户端都能看到等待接管的标签，先接管者独占。也可以先选择已连接的客户端编号（如 `HTTP-01`），只委托给它一次。**托管会共享当前整个终端画面及之后的设备输出**，历史增量从委托时开始。请先检查画面，不要在共享状态下输入凭据。等待接管时人工输入也锁定，取消委托后即可手动输入。
3. Agent 调用 `list_sessions` 找到 `offered: true` 的标签，用它的 `id` 直接调用 `interact`。首次有效交互（包括只读）自动独占接管，列出会话不会接管。请保留同一个 MCP 会话。
4. `interact` 参数 `{"session_id":"net-01","actions":[],"wait_ms":0}` 读取实时画面。`screen_pending=true` 表示渲染尚未追上输出，稍后只读续查。后续传 `since` 为上一轮 `revision`，可读取期间新输出；`truncated` 表示游标早于委托或超出保留范围。滚动查看历史不会改变共享画面。
5. 接管后 `interact` 直接发送输入。`wait_ms` 默认 1000（含 `expect` 时为 10000），`quiet_ms` 默认 120，范围均为 0–30000 毫秒。输出停顿和超时均不表示命令已完成。不要重发不确定的输入。
6. 「暂停」停止 Agent 读写，「恢复」不会重放输入。「收回控制」恢复人工输入。`release_session` 或 HTTP 会话结束后，默认委托重新等待接管，暂停状态也保留；指定客户端的委托则恢复人工操作。设备断开、关闭标签或主动收回都会结束托管。网络中断未发送 DELETE 时，要等服务判定会话结束才会重新开放，也可手动收回。已经发出的输入不能撤销。

### 单行命令和组合输入

调用 `interact` 时，`{"session_id":"net-01","actions":[{"line":"status"}]}` 等价于 `{"session_id":"net-01","actions":[{"text":"status"},{"key":"Enter"}]}`。`line` 只接受单行可打印文本，末尾自动按一次 Enter，遵循标签的回车设置。`{"line":""}` 表示只按回车；只读请省略 `actions` 或传空数组。

`actions` 中每项只能填 `line`、`text`、`key`、`expect` 之一。例如 `{"session_id":"net-01","actions":[{"line":"status"},{"line":"help"},{"text":"dis"},{"key":"Tab"}]}`。整组先校验再按顺序发送，只有 `line` 自动加回车，相邻输入合并发送，不隐式等待。

`text` 只接受可打印字符；`key` 支持 `Enter`、`Space`、`Tab`、`Backspace`、`Escape`、`Ctrl+C`、`Up`、`Down`、`Right`、`Left`。每次输入上限为 4096 字节（按键展开后、设备编码及回车转换前）。

### 在动作之间等待回显

MCP `interact` 示例（HTTP `POST /sessions/{id}/interact` 省略 `session_id`）：

```json
{
  "session_id": "net-01",
  "actions": [
    {"line": "display version"},
    {"expect": ["<SW1>"]},
    {"line": "display clock"},
    {"expect": ["<SW1>", "Error:"]}
  ],
  "wait_ms": 10000
}
```

- `expect` 接受 1–32 个非空、区分大小写的字面串，整批匹配串合计不超过 4096 字节。按回显中最早出现的位置匹配，同位置取数组靠前项。**任一命中都会继续执行**；如果下一步取决于结果，应把等待放在最后，检查 `matched` 后再发起下一次调用。命中不等于执行成功。
- 发送后只匹配本次发送起的新输出；以 `expect` 开头时从 `since` 开始，省略则从当前位置开始。例：`{"session_id":"net-01","since":42,"actions":[{"expect":["ready>"]}]}` 只等待，不发送。连续等待会消费同一批回显中前一个匹配之后的内容。匹配时去除常见 ANSI 转义、统一换行为 LF，保留缩进；`new_output` 仍返回原始增量。
- 整批共用 `wait_ms`，设为 0 时只检查已有输出。等待不受 `quiet_ms` 影响；若末项是输入，则用剩余时间按静默规则观察。末项等待命中时 `stop_reason` 为 `expect`，`matched` 是命中的字符串。屏幕可能仍在渲染。
- 含等待的批次返回 `completed_actions`（已完成动作数）。等待超时（`timeout`）或等待所需的历史丢失（`truncated`）会停止后续动作；例如上例第一次等待超时返回 `completed_actions: 1`，只发出了第一条命令。检查 `new_output` 并按 `revision` 续读，切勿重发已执行的动作。

**避免命令回显提前触发 `expect`。** 终端可能在命令执行完之前就把输入原样显示出来，这也算新增输出。如果匹配串出现在命令行里，`expect` 可能立即命中并放行后续动作。请选择只会出现在目标输出中的字面串。

例如，在支持 `printf` 的 Shell 中，`echo WinderShell_OK` 的命令回显就包含 `WinderShell_OK`。可以将标记拆成格式串和参数，让完整标记只在输出中出现：

```json
{"actions":[{"line":"printf 'WinderShell_%s\\n' OK"},{"expect":["WinderShell_OK"]}]}
```

如果设备的退格键表现不正确，在连接页「更多设置」里将「退格方式」从默认 `DEL` 改为 `BS` 后重新连接。该选项同时影响桌面键盘和 Agent 的 `Backspace` 动作，并随保存的会话保留。Agent 直接调用 `open` 时可传 `"backspace":"BS"`；省略时沿用匹配的 SSH 会话设置，否则用 `DEL`。

### Agent 直接连接设备

WinderShell 运行时，Agent 可直接调用 `open`，不用你先建标签或点击委托。每次调用都会建立新的连接。`host` 和 `protocol` 必填；`port` 可省略。

- SSH（默认 22）：`{"protocol":"ssh","host":"192.0.2.10"}` 自动匹配主机、端口相同且有用户名的已保存 SSH 会话，不需要逐个授权。多个账号时传 `username`，仍有重名时不自动选择。登录使用该会话记住的密码或私钥；未指定私钥文件时按桌面规则尝试默认私钥。最近连接和自动新增的桌面账号不参与匹配，删除保存的会话不关闭已建立的连接。
- 也可以显式传 `username` 和 `password`，此时只使用本次密码。所有能访问 MCP 的客户端都可以使用匹配的已保存会话登录，包括本机客户端和通过令牌鉴权的远程客户端。MCP 不提供密码、私钥或配置列表的读取接口，也不接受本地私钥路径。工具参数可能被 Agent 记录，远程使用时应通过加密通道。
- Telnet（默认 23）：`{"protocol":"telnet","host":"192.0.2.10"}`。连接后返回设备的初始画面，不猜测厂商登录提示。

成功后桌面出现真实标签，发起方独占完全托管。`open` 返回 `session_id`、`new_output`、`screen`、`revision` 等，格式同 `interact`。`wait_ms` 控制建连成功后等待首屏的时间（默认 1000 ms）；画面尚未同步时用 `interact` 续读，不要重发 `open`。

`close` 断开并移除当前客户端自行建立且仍在控制的标签（`can_close: true`）。`release_session`、MCP 会话结束或桌面收回则保留连接，转为人工操作。桌面已有的委托标签只能释放，不能由 Agent 关闭。

### 远程 Agent

右上角「MCP → 远程接入」默认关闭，重启后恢复上次的开关状态。开启时在所有 IPv4 网卡监听指定端口（默认 `0.0.0.0:18765`），直连 `127.0.0.1` 无需令牌，使用局域网或 VPN 地址（即使是本机网卡）仍需 Bearer 令牌。显式提供的令牌仍会校验。请勿将本机免认证端口通过代理或隧道转发给其他设备。在面板中选择远端能访问的网卡地址，点击「显示 Bearer 令牌」。支持自定义请求头的客户端可参考以下配置（替换示例地址和令牌，勿提交到版本库）：

```json
{
  "mcpServers": {
    "windershell": {
      "url": "http://192.0.2.10:18765/mcp",
      "headers": { "Authorization": "Bearer <令牌>" }
    }
  }
}
```

切换监听会断开现有 MCP 会话。关闭后恢复仅本机访问。首次开启生成令牌，之后开关和重启均复用该令牌；Windows DPAPI 加密的令牌与开关保存在 `%APPDATA%\WinderShell\mcp.json`。仅在手动「重置令牌」后需要更新 Agent 配置。令牌只用于鉴权，HTTP 不加密；只在受保护的网络或 VPN 内使用，防火墙仅允许指定 Agent 的源地址。程序不会自动放行端口。授权的远程客户端也可以从本机直接建连，已有标签仍需桌面委托。不要把 HTTP 端口直接暴露到公网。

### 测试

FTP 面板的「监听网卡」可选择本机 IPv4 地址，或选择「所有 IPv4 网卡」让设备经任一本机网卡连接。全网卡模式显示可供设备使用的地址及 FTP 命令；需按设备实际网络选择可达地址。

`./dev.ps1 -Smoke` 验证 WebView2 界面、本机回环 Telnet 与 MCP HTTP 的完全托管和屏幕回传。`go test -run TestLiveHTTP ./cmd/weterm` 使用本机临时 Telnet 和 SSH 服务验证组合输入，不访问外部设备。正式 HTTP 接入只需要 `WinderShell.exe`。

## P6 · 手动连接（Windows）

SSH 主机地址可填写 `%USERPROFILE%\.ssh\config` 中的 `Host` 别名。WinderShell 连接时读取首个匹配的 `HostName`，会话和最近连接仍显示别名。用户名、端口和私钥按 WinderShell 的连接设置处理，不导入 `User`、`Port`、`IdentityFile`，也不展开 `Include` 或执行 `Match`、代理命令。直接填写 IP 和 Telnet 连接不读取此配置。

技术栈：MyGo + Go + React + TypeScript + xterm.js。在「开始」页输入获准使用的主机和端口，选择 UTF-8 / GBK，及 CRLF / CR / LF。Telnet 默认为 23、CRLF；SSH 默认为 22、CR。Telnet 只用于可信隔离管理网络，登录信息明文传输。SSH 支持密码和本地私钥登录，首次自动记录主机密钥，后续连接自动校验；可按需保存密码。暂不支持跳板机或交互式二次认证。远端断开后保留当前回显，点 × 释放。点窗口关闭按钮会把 WinderShell 隐藏到系统托盘，终端和 Agent 接入继续运行；从托盘选择「退出」才会关闭应用和连接。

真实连接由 `internal/live` 包管理；标签栏加号打开新连接表单。点标签上的 `×` 关闭该标签。右键设备标签可复制标签、关闭其他标签或关闭右侧标签；批量关闭涉及 Agent 托管会话时会要求确认。回环测试使用 127.0.0.1 随机端口，不连接外部设备。

## P7 · 临时 FTP 文件交换

从资源管理器把一个或多个普通文件拖到 FTP 面板即可复制到共享目录，原文件不移动。未选目录时会先弹出目录选择框；未启动服务也能添加和查看文件，不会自动开启监听。已在目录中的同一文件会跳过；同名时可选择覆盖或跳过，并可应用于本批次剩余冲突。文件夹和链接不支持。复制完成后文件列表刷新，服务运行时无需重启。

1. 点击顶部「FTP 服务」，填写用户名、密码和专用共享目录，点击「保存设置」即可预设，不需要先连接设备或启动服务。用户名和密码可分别留空，留空的项目每次启动随机生成。设置保存在 `%APPDATA%\WinderShell\ftp.json`，密码用 Windows 当前用户的 DPAPI 加密。勾选「打开 WinderShell 时启动 FTP」并保存后，下次打开软件会使用预设网卡、端口和目录启动 FTP。该选项默认关闭；要取消自动启动，请停止服务、取消勾选并保存。仅点击「启动 FTP 服务」不会覆盖预设。
   选择设备能回连的本机 IPv4，控制端口默认 21。已连接设备时可点「使用当前会话地址」；回程路由可能不同，请核对。预设网卡不可用时请切换或刷新，不会自动改为全网卡监听。
2. 选择共享目录。顶层普通文件可下载，子目录、符号链接及点开头的名称不提供。服务运行期间新放入目录的普通文件也会被共享。设备可下载文件，也可用 `put` 上传新文件或直接覆盖同名文件。文件传输完成后才发布；不接受断点上传，不提供远程删除或改名。
3. 启动服务后，在设备上用面板显示的账号登录。可复制连接命令和文件名，常见英文数字文件名还可直接复制 `get image.bin` 下载命令。上传时在设备端输入 `put device.log`。按实际设备语法调整，建议使用 binary 模式。新收到的文件会自动刷新，外部修改可点「刷新」。
4. 「传输」显示设备地址、方向、字节数与平均速度。下载有总大小，上传未知总量时不显示百分比。「记录」显示本次启动后的连接、登录和传输结果。**收起侧栏不停止服务**；点「停止服务」会断开 FTP 连接。已复制的密码仍可能在系统剪贴板上，请主动清除。

**网络与安全**：普通 FTP 明文传输，仅用于可信的隔离管理网络。控制连接只监听所选 IPv4；被动模式按需使用 TCP 50000–50100（库创建通配监听，应用仅接受目标为所选 IP 的连接），主动模式从所选地址发起。两种模式均要求数据对端 IP 与控制连接一致。不会自动修改防火墙。客户端空闲超时 180 秒不等于服务自动关闭。

`go test ./ftp` 在回环地址测试真实 FTP 控制和数据连接。`.\dev.ps1 -Smoke` 还会在隐藏 WebView2 中操作 FTP 面板，使用临时空目录、只读和回环地址，不共享用户目录。
