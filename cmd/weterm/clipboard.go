package main

import (
	"errors"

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
