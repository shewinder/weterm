// weterm-mcp only relays stdio. The MCP server lives with the simulator in WeTerm.
package main

import (
	"context"
	"flag"
	"io"
	"log"
	"os"
	"time"

	"weterm.local/weterm/internal/localpipe"
)

func main() {
	testPID := flag.Int("test-pid", 0, "use a hidden integration test instance")
	flag.Parse()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	conn, err := localpipe.Dial(ctx, *testPID)
	if err != nil {
		log.Fatalf("Start WeTerm.exe with MCP available first: %v", err)
	}
	defer conn.Close()
	done := make(chan error, 2)
	go func() { _, err := io.Copy(conn, os.Stdin); done <- err }()
	go func() { _, err := io.Copy(os.Stdout, conn); done <- err }()
	if err := <-done; err != nil {
		log.Print(err)
	}
}
