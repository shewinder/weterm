package main

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unsafe"

	"github.com/dop251/goja"
	"github.com/dop251/goja/parser"
	"golang.org/x/sys/windows"
)

// The same executable hosts a short-lived VM, with no desktop, credentials or
// network handles passed to JS. The parent owns all terminal operations.
const quickWorkerFlag = "--quick-js"

type quickSource struct {
	Body string
	Vars map[string]string
}

// JSON cannot carry Infinity. Only the worker encodes it as -1, and
// only for operations waiting for terminal output.
const infiniteWait = -1
const maxQuickMillis = int(math.MaxInt64 / int64(time.Millisecond))

func waitsForOutput(op string) bool { return op == "exec" || op == "wait" || op == "expect" }

type quickCall struct {
	Patterns         []string `json:",omitempty"`
	Op, Text, Marker string
	Millis           int
}

func (s *quickSession) script(body string, vars map[string]string) error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	cmd := exec.CommandContext(s.ctx, exe, quickWorkerFlag)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	in, err := cmd.StdinPipe()
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	defer out.Close()
	if err = cmd.Start(); err != nil {
		return err
	}
	defer func() { _ = cmd.Process.Kill(); _ = cmd.Wait() }()
	// Do not send the source until the worker is inside its memory-limited job.
	job, err := limitQuickWorker(cmd.Process.Pid)
	if err != nil {
		return fmt.Errorf("无法限制脚本进程：%w", err)
	}
	defer windows.CloseHandle(job)
	enc := json.NewEncoder(in)
	if err = enc.Encode(quickSource{body, vars}); err != nil {
		return err
	}
	scan := bufio.NewScanner(out)
	scan.Buffer(nil, 512<<10)
	for scan.Scan() {
		if err = s.ctx.Err(); err != nil {
			return err
		}
		var call quickCall
		if err = json.Unmarshal(scan.Bytes(), &call); err != nil {
			return err
		}
		if call.Op == "done" {
			if call.Text != "" {
				return errors.New(call.Text)
			}
			return nil
		}
		// Logs are one-way. Never queue a reply for the next terminal call.
		if call.isLog() {
			if s.print != nil {
				s.print(call.Op, call.Text)
			}
			continue
		}
		result, err := s.invoke(call)
		if err != nil {
			return err
		}
		if err = enc.Encode(result); err != nil {
			return err
		}
	}
	return errors.New("JavaScript 进程异常退出或超出资源限制")
}

func limitQuickWorker(pid int) (windows.Handle, error) {
	proc, err := windows.OpenProcess(windows.PROCESS_SET_QUOTA|windows.PROCESS_TERMINATE, false, uint32(pid))
	if err != nil {
		return 0, err
	}
	defer windows.CloseHandle(proc)
	job, err := windows.CreateJobObject(nil, nil)
	if err != nil {
		return 0, err
	}
	var limits windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION
	limits.BasicLimitInformation.LimitFlags = windows.JOB_OBJECT_LIMIT_PROCESS_MEMORY | windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE
	limits.ProcessMemoryLimit = 256 << 20
	_, err = windows.SetInformationJobObject(job, windows.JobObjectExtendedLimitInformation, uintptr(unsafe.Pointer(&limits)), uint32(unsafe.Sizeof(limits)))
	if err == nil {
		err = windows.AssignProcessToJobObject(job, proc)
	}
	if err != nil {
		windows.CloseHandle(job)
		return 0, err
	}
	return job, nil
}

func (s *quickSession) invoke(c quickCall) (string, error) {
	if c.Millis > maxQuickMillis || (c.Millis < 0 && !(c.Millis == infiniteWait && waitsForOutput(c.Op))) {
		return "", errors.New("无效的等待时间（毫秒）")
	}
	switch c.Op {
	case "sendKey":
		key, ok := terminalKeys[c.Text]
		if !ok {
			return "", errors.New("不支持的终端按键：" + c.Text)
		}
		return "", s.send(key)
	case "expect":
		if err := validateExpect(c.Patterns); err != nil {
			return "", err
		}
		r, err := s.waitFor(c.Patterns, c.Millis)
		if err != nil {
			return "", err
		}
		data, err := json.Marshal(r)
		return string(data), err
	case "screen", "currentLine":
		return s.view(c.Op == "currentLine")
	case "input", "confirm", "message":
		return s.ask(c.Op, c.Text)
	case "sleep":
		return "", s.sleep(c.Millis)
	case "send":
		return "", s.send(c.Text)
	case "exec", "sendLine":
		if !singleLine(c.Text) {
			return "", errors.New("exec 和 sendLine 只接受不含控制字符的单行命令")
		}
		if err := s.send(c.Text + "\r"); err != nil || c.Op == "sendLine" {
			return "", err
		}
		return s.wait(c.Marker, c.Millis)
	case "wait":
		if c.Text == "" {
			return "", errors.New("等待文本不能为空")
		}
		return s.wait(c.Text, c.Millis)
	default:
		return "", errors.New("未知终端操作")
	}
}

func runQuickWorker() {
	dec := json.NewDecoder(os.Stdin)
	enc := json.NewEncoder(os.Stdout)
	var src quickSource
	if dec.Decode(&src) != nil {
		return
	}
	err := evaluateQuick(src, func(call quickCall) string {
		var result string
		if enc.Encode(call) != nil {
			os.Exit(1)
		}
		if call.isLog() {
			return ""
		}
		if dec.Decode(&result) != nil {
			os.Exit(1)
		}
		return result
	})
	done := quickCall{Op: "done"}
	if err != nil {
		done.Text = err.Error()
		if len(done.Text) > 4096 {
			done.Text = done.Text[:4096]
		}
	}
	_ = enc.Encode(done)
}

func evaluateQuick(src quickSource, dispatch func(quickCall) string) error {
	vm := goja.New()
	vm.SetParserOptions(parser.WithDisableSourceMaps)
	vm.SetMaxCallStackSize(512)
	term := vm.NewObject()
	stringify, _ := goja.AssertFunction(vm.Get("JSON").ToObject(vm).Get("stringify"))
	for _, level := range []string{"log", "warn", "error"} {
		_ = term.Set(level, func(args goja.FunctionCall) goja.Value {
			dispatch(quickCall{Op: level, Text: quickLogText(stringify, args.Arguments)})
			return goja.Undefined()
		})
	}
	for prop, key := range map[string]string{"host": "host", "username": "username", "localIP": "local_ip", "ftpIP": "ftp_ip", "ftpUser": "ftp_user", "port": "port", "ftpPort": "ftp_port"} {
		value, ok := src.Vars[key]
		if !ok {
			continue
		}
		if key == "port" || key == "ftp_port" {
			port, _ := strconv.Atoi(value)
			_ = term.Set(prop, port)
		} else {
			_ = term.Set(prop, value)
		}
	}
	for _, op := range []string{"send", "sendLine", "sendKey", "exec", "wait", "expect", "sleep", "input", "confirm", "message", "screen", "currentLine"} {
		_ = term.Set(op, func(args goja.FunctionCall) goja.Value {
			text := func(i int) string {
				v, ok := args.Argument(i).(goja.String)
				if !ok || v.Length() > 65536 {
					panic(vm.NewTypeError("term.%s 需要字符串参数（最多 65536 字符）", op))
				}
				return v.String()
			}
			millis := func(i int) int {
				v := args.Argument(i)
				if i > 0 && goja.IsUndefined(v) {
					return 10000
				}
				if !goja.IsNumber(v) {
					panic(vm.NewTypeError("等待时间必须是毫秒数"))
				}
				ms := v.ToFloat()
				if math.IsInf(ms, 1) && waitsForOutput(op) {
					return infiniteWait
				}
				if !(ms >= 0 && ms <= float64(maxQuickMillis)) || (op == "expect" && math.Trunc(ms) != ms) {
					panic(vm.NewTypeError("无效的等待时间（毫秒）"))
				}
				return int(v.ToInteger())
			}
			call := quickCall{Op: op}
			if op == "expect" {
				call.Patterns = jsPatterns(vm, args.Argument(0))
				call.Millis = millis(1)
				var observed quickMatch
				if err := json.Unmarshal([]byte(dispatch(call)), &observed); err != nil {
					panic(vm.NewGoError(err))
				}
				return vm.ToValue(map[string]any{"index": observed.Index, "matched": observed.Matched, "output": observed.Output, "timedOut": observed.TimedOut})
			}
			if op == "sendKey" {
				if _, ok := terminalKeys[text(0)]; !ok {
					panic(vm.NewTypeError("term.sendKey 不支持该按键"))
				}
			}
			if op == "sleep" {
				call.Millis = millis(0)
			} else if op != "screen" && op != "currentLine" {
				call.Text = text(0)
			}
			if op == "exec" || op == "wait" {
				call.Millis = millis(1)
			}
			if op == "exec" && !goja.IsUndefined(args.Argument(2)) {
				call.Marker = text(2)
			}
			result := dispatch(call)
			switch op {
			case "confirm":
				return vm.ToValue(result == "true")
			case "input", "exec", "wait", "screen", "currentLine":
				return vm.ToValue(result)
			}
			return goja.Undefined()
		})
	}
	if err := vm.Set("term", term); err != nil {
		return err
	}
	body, name := src.Body, "quick.js"
	// Skip bundling ordinary scripts. Only esbuild parses module declarations.
	if strings.Contains(body, "import") || strings.Contains(body, "export") {
		js, mapping, err := bundleQuick(body)
		if err != nil {
			return err
		}
		name = "bundle.js"
		body = js + "\n//# sourceMappingURL=bundle.js.map\n"
		vm.SetParserOptions(parser.WithSourceMapLoader(func(string) ([]byte, error) { return mapping, nil }))
	}
	_, err := vm.RunScript(name, body)
	if exception, ok := err.(*goja.Exception); ok {
		return errors.New(exception.String())
	}
	return err
}
