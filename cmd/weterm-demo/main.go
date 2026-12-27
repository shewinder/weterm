// weterm-demo is a deterministic operator demo, not a model. It goes through
// the same packaged stdio bridge as a third-party MCP client.
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"syscall"
	"time"
)

type listResult struct {
	Client   string `json:"client"`
	Sessions []struct {
		ID      string `json:"id"`
		Offered bool   `json:"offered"`
		Managed bool   `json:"managed"`
		Paused  bool   `json:"paused"`
	} `json:"sessions"`
}
type args = map[string]any

func run() error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, filepath.Join(filepath.Dir(exe), "weterm-mcp.exe"))
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	cmd.Stderr = os.Stderr
	c := mcp.NewClient(&mcp.Implementation{Name: "weterm-demo", Version: "0.5.0"}, nil)
	conn, err := c.Connect(ctx, &mcp.CommandTransport{Command: cmd}, nil)
	if err != nil {
		return err
	}
	defer conn.Close()
	call := func(name string, in args, out any) error {
		r, err := conn.CallTool(ctx, &mcp.CallToolParams{Name: name, Arguments: in})
		if err != nil {
			return err
		}
		if r.IsError {
			return fmt.Errorf("%s refused (paused, recalled or closed); stopped without replay", name)
		}
		if out == nil {
			return nil
		}
		data, err := json.Marshal(r.StructuredContent)
		if err != nil {
			return err
		}
		return json.Unmarshal(data, out)
	}
	var id string
	for printed := false; id == ""; {
		var l listResult
		if err := call("list_sessions", args{}, &l); err != nil {
			return err
		}
		if !printed {
			fmt.Printf("WeTerm simulator only. Select %s in the desktop and offer one tab.\n", l.Client)
			printed = true
		}
		for _, tab := range l.Sessions {
			if tab.Offered {
				if id != "" {
					return fmt.Errorf("multiple offers; please offer only one tab")
				}
				id = tab.ID
			}
		}
		if id == "" {
			time.Sleep(350 * time.Millisecond)
		}
	}
	target := args{"session_id": id}
	if err := call("claim_session", target, nil); err != nil {
		return err
	}
	fmt.Println("Claimed", id, "- try Pause / Resume / Recall in the desktop.")
	since := 0
	for _, line := range []string{"echo WeTerm demo started", "status", "progress", "echo WeTerm demo finished"} {
		time.Sleep(1700 * time.Millisecond)
		for {
			var l listResult
			if err := call("list_sessions", args{}, &l); err != nil {
				return err
			}
			owned, paused := false, false
			for _, tab := range l.Sessions {
				if tab.ID == id {
					owned = tab.Managed
					paused = tab.Paused
				}
			}
			if !owned {
				fmt.Println("Operator took control.")
				return nil
			}
			if !paused {
				break
			}
			time.Sleep(300 * time.Millisecond)
		}
		fmt.Println(line)
		var v struct {
			Revision int `json:"revision"`
		}
		err := call("interact", args{"session_id": id, "since": since, "actions": []args{{"text": line}, {"key": "Enter"}}, "quiet_ms": 40}, &v)
		if err != nil {
			return err
		}
		since = v.Revision
		if line == "progress" {
			time.Sleep(2300 * time.Millisecond)
		}
	}
	if err := call("release_session", target, nil); err != nil {
		return err
	}
	fmt.Println("Returned to manual control.")
	return nil
}
func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
