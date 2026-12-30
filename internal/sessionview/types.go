package sessionview

// Tab is the desktop view of a connected terminal and its Agent handoff state.
type Tab struct {
	Logging      bool   `json:"logging"`
	Host         string `json:"host"`
	Protocol     string `json:"protocol"`
	Port         int    `json:"port"`
	Encoding     string `json:"encoding"`
	Enter        string `json:"enter"`
	Backspace    string `json:"backspace"`
	TerminalType string `json:"terminalType"`
	Peer         string `json:"peer"`
	Offered      bool   `json:"offered"`
	Paused       bool   `json:"paused"`
	Borrowed     bool   `json:"borrowed"`
	ID           string `json:"id"`
	Managed      bool   `json:"managed"`
}

// Screen is the acknowledged terminal grid at a particular output revision.
type Screen struct {
	Revision  int    `json:"revision"`
	Cols      int    `json:"cols"`
	Rows      int    `json:"rows"`
	CursorX   int    `json:"cursor_x"`
	CursorY   int    `json:"cursor_y"`
	Alternate bool   `json:"alternate"`
	Text      string `json:"screen"`
}
