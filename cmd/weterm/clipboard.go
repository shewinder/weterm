package main

import (
	"errors"
	"strings"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/transfer"
)

// Desktop-only bridge. Terminal input still goes through xterm and Exchange.
func (b *WeTermBridge) ReadClipboardText() (string, error) {
	data, err := mygo.Clipboard.ReadFormat(transfer.Text)
	if errors.Is(err, transfer.ErrFormat) {
		return "", nil
	}
	return string(data), err
}

func (b *WeTermBridge) CopyTerminalText(text string) error {
	return mygo.Clipboard.Write(transfer.TextData(text))
}

// Only the explicit credential-bearing copy action fills in the placeholder.
func (b *WeTermBridge) CopyAgentGuideWithToken(guide string) error {
	const header = "Authorization: Bearer <token>"
	if b.testWindow || strings.Count(guide, header) != 1 {
		return errors.New("无效的 HTTP API 说明")
	}
	token := b.GetAgentToken()
	if token == "" {
		return errors.New("远程令牌不可用，请检查远程接入设置")
	}
	text := strings.Replace(guide, header, "Authorization: Bearer "+token, 1)
	return mygo.Clipboard.Write(transfer.TextData(text), mygo.ClipboardOptions{Concealed: true})
}
