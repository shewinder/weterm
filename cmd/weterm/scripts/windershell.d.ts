/** WinderShell 快捷命令。每次运行只绑定启动时的终端。 */
interface WinderShellMatch {
  /** 命中的数组下标，从 0 开始。超时为 -1。 */
  index: number;
  /** 命中的字面串；超时为空字符串。 */
  matched: string;
  /** 截至命中位置（含匹配串）的回显；超时为本次已收到的部分。 */
  output: string;
  /** 超时不抛异常，不自动重发。 */
  timedOut: boolean;
}

type WinderShellKey = 'Enter' | 'Space' | 'Tab' | 'Backspace' | 'Escape' | 'Ctrl+C' | 'Up' | 'Down' | 'Right' | 'Left';

declare const term: {
  /** 当前设备地址或别名。 */
  readonly host: string;
  /** 设备端口。 */
  readonly port: number;
  /** 连接使用的账号。 */
  readonly username: string;
  /** 当前连接的本机源地址。 */
  readonly localIP: string;
  /** FTP 服务地址，未启动时不可用。 */
  readonly ftpIP?: string;
  /** FTP 服务端口。 */
  readonly ftpPort?: number;
  /** FTP 服务账号。 */
  readonly ftpUser?: string;
  /** 发送文本，不附加回车。 */
  send(text: string): void;
  /** 发送单行命令并回车。 */
  sendLine(line: string): void;
  /** 发送一个特殊键，不额外回车。示例：term.sendKey('Space') */
  sendKey(key: WinderShellKey): void;
  /** 发送一行并等到指定结束串或常见提示符；默认 10 秒，可传 Infinity 无限等待，超时中止。 */
  exec(line: string, timeoutMs?: number, endText?: string): string;
  /** 等到字面串，返回截至匹配处的回显；默认 10 秒，可传 Infinity 无限等待，超时中止。 */
  wait(text: string, timeoutMs?: number): string;
  /** 等待任一字面串，区分大小写。避免匹配命令自身的回显。
   * @param markers 1–32 个非空串，合计最多 4096 字节。
   * @param timeoutMs 默认 10000，可传 Infinity 无限等待，0 只检查已有输出。
   * @example const r = term.expect(['---- More ----', '<SW1>'], 5000);
   */
  expect(markers: readonly string[], timeoutMs?: number): WinderShellMatch;
  /** 读取当前渲染画面，不包括滚动历史。 */
  screen(): string;
  /** 读取光标所在整行，保留缩进。 */
  currentLine(): string;
  /** 等待指定毫秒数。 */
  sleep(ms: number): void;
  /** 输入单行参数，取消则停止。 */
  input(title: string): string;
  /** 弹窗确认。 */
  confirm(text: string): boolean;
  /** 消息弹窗，等待确认。 */
  message(text: string): void;
  /** 打印到脚本输出，不弹窗。 */
  log(...values: unknown[]): void;
  /** 打印警告。 */
  warn(...values: unknown[]): void;
  /** 打印错误，不会中止脚本。 */
  error(...values: unknown[]): void;
};
