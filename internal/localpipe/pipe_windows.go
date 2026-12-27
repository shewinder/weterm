// Package localpipe provides the single-user, local-only WeTerm lab endpoint.
package localpipe

import (
	"context"
	"fmt"
	"net"

	"github.com/Microsoft/go-winio"
	"golang.org/x/sys/windows"
)

func endpoint(testPID int) (string, string, error) {
	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		return "", "", err
	}
	sid := user.User.Sid.String()
	name := `\\.\pipe\WeTerm.Lab.v1.` + sid
	if testPID > 0 {
		name += fmt.Sprintf(".test.%d", testPID)
	}
	return name, sid, nil
}

func Listen(testPID int) (net.Listener, error) {
	name, sid, err := endpoint(testPID)
	if err != nil {
		return nil, err
	}
	return winio.ListenPipe(name, &winio.PipeConfig{
		SecurityDescriptor: "D:P(A;;GA;;;" + sid + ")",
		InputBufferSize:    65536, OutputBufferSize: 65536,
	})
}

func Dial(ctx context.Context, testPID int) (net.Conn, error) {
	name, _, err := endpoint(testPID)
	if err != nil {
		return nil, err
	}
	return winio.DialPipeContext(ctx, name)
}
