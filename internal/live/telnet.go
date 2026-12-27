package live

import (
	"bytes"
	"encoding/binary"
	"sync"
)

const (
	iac   byte = 255
	dont  byte = 254
	do    byte = 253
	wont  byte = 252
	will  byte = 251
	sb    byte = 250
	se    byte = 240
	echo  byte = 1
	sga   byte = 3
	ttype byte = 24
	naws  byte = 31
)

// Stateful decoder: option triples and subnegotiations can span TCP reads.
// Unsupported subnegotiations are discarded without unbounded buffering.
type telnet struct {
	mu            sync.Mutex
	state, verb   byte
	local, remote [256]bool
	sub           []byte
	cols, rows    int
}

func escape(p []byte) []byte { return bytes.ReplaceAll(p, []byte{iac}, []byte{iac, iac}) }
func (t *telnet) size() []byte {
	if !t.local[naws] {
		return nil
	}
	var p [4]byte
	binary.BigEndian.PutUint16(p[:2], uint16(t.cols))
	binary.BigEndian.PutUint16(p[2:], uint16(t.rows))
	return append(append([]byte{iac, sb, naws}, escape(p[:])...), iac, se)
}
func (t *telnet) resize(cols, rows int) []byte {
	t.mu.Lock()
	defer t.mu.Unlock()
	if cols == t.cols && rows == t.rows {
		return nil
	}
	t.cols, t.rows = cols, rows
	return t.size()
}
func (t *telnet) option(opt byte) []byte {
	switch t.verb {
	case do:
		if opt != sga && opt != ttype && opt != naws {
			return []byte{iac, wont, opt}
		}
		if !t.local[opt] {
			t.local[opt] = true
			r := []byte{iac, will, opt}
			if opt == naws {
				r = append(r, t.size()...)
			}
			return r
		}
	case dont:
		if t.local[opt] {
			t.local[opt] = false
			return []byte{iac, wont, opt}
		}
	case will:
		if opt != echo && opt != sga {
			return []byte{iac, dont, opt}
		}
		if !t.remote[opt] {
			t.remote[opt] = true
			return []byte{iac, do, opt}
		}
	case wont:
		if t.remote[opt] {
			t.remote[opt] = false
			return []byte{iac, dont, opt}
		}
	}
	return nil
}
func (t *telnet) decode(p []byte) (data, reply []byte) {
	t.mu.Lock()
	defer t.mu.Unlock()
	for _, v := range p {
		switch t.state {
		case 0:
			if v == iac {
				t.state = 1
			} else {
				data = append(data, v)
			}
		case 1:
			t.state = 0
			switch v {
			case iac:
				data = append(data, iac)
			case do, dont, will, wont:
				t.verb = v
				t.state = 2
			case sb:
				t.sub = t.sub[:0]
				t.state = 3
			}
		case 2:
			reply = append(reply, t.option(v)...)
			t.state = 0
		case 3:
			if v == iac {
				t.state = 4
			} else if len(t.sub) < 3 {
				t.sub = append(t.sub, v)
			}
		case 4:
			if v == se {
				if t.local[ttype] && bytes.Equal(t.sub, []byte{ttype, 1}) {
					reply = append(reply, iac, sb, ttype, 0, 'V', 'T', '1', '0', '0', iac, se)
				}
				t.state = 0
			} else {
				if len(t.sub) < 3 {
					t.sub = append(t.sub, iac)
				}
				t.state = 3
			}
		}
	}
	return
}
