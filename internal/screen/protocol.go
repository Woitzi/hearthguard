// Package screen is the remote screen: what the main PC and hearthguard-screen on the managed
// PC say to each other over SSH, and the side of the main PC.
package screen

import (
	"encoding/binary"
	"errors"
	"io"
	"strconv"
	"strings"
)

// Messages: kind (1 byte), length (4), data. The first group comes from the managed PC, those
// in lower case directly from hearthguard-video.
const (
	Frame   = 'f' // number (4), width (2), height (2), µs it took (4), H.264
	Outputs = 'o' // "chosen name:width:height …"
	Pointer = 'c' // "x y" on the chosen monitor (0–65535), "-1 -1" = not there
	Problem = 'n' // "off", "card", "buffer" or "format": no picture right now
	State   = 'S' // one of the states below
	Failed  = 'E' // text of an error; the end

	Key     = 'K' // code (2), pressed (1)
	Move    = 'M' // x, y on the chosen monitor (2 + 2)
	Button  = 'B' // code (2), pressed (1)
	Wheel   = 'W' // vertical, horizontal in 1/120 notches (2 + 2, signed)
	Ack     = 'A' // number of the frame (4)
	Choose  = 'O' // monitor (1)
	Refresh = 'R' // send a complete picture
	Alive   = 'L' // every 2 seconds, otherwise the managed PC ends the connection
)

// States of the connection
const (
	Asking      = "asking"      // the person there is being asked
	Allowed     = "allowed"     // the person agreed
	Unattended  = "unattended"  // nobody is logged in, and that is allowed for this PC
	Starting    = "starting"    // the main PC has logged in itself: no question, only the bar is still missing
	Declined    = "declined"    // the person said no; the end
	NoAnswer    = "no-answer"   // nobody answered; the end
	Ended       = "ended"       // the person ended it; the end
	Nobody      = "nobody"      // nobody is logged in who could agree; the end
	Unreachable = "unreachable" // somebody is logged in but cannot be asked (text console, other user); the end
)

const maxMessage = 32 << 20

// Write sends one message in one piece.
func Write(w io.Writer, kind byte, data []byte) error {
	b := make([]byte, 5, 5+len(data))
	b[0] = kind
	binary.BigEndian.PutUint32(b[1:], uint32(len(data)))
	_, err := w.Write(append(b, data...))
	return err
}

func Read(r io.Reader) (kind byte, data []byte, err error) {
	var h [5]byte
	if _, err := io.ReadFull(r, h[:]); err != nil {
		return 0, nil, err
	}
	n := binary.BigEndian.Uint32(h[1:])
	if n > maxMessage {
		return 0, nil, errors.New("message too long")
	}
	data = make([]byte, n)
	_, err = io.ReadFull(r, data)
	return h[0], data, err
}

// Monitor of the managed PC.
type Monitor struct {
	Name string
	W, H int
}

// ParseOutputs reads an Outputs message.
func ParseOutputs(s string) (list []Monitor, chosen int) {
	f := strings.Fields(s)
	if len(f) == 0 {
		return nil, 0
	}
	chosen, _ = strconv.Atoi(f[0])
	for _, m := range f[1:] {
		if p := strings.Split(m, ":"); len(p) == 3 {
			w, _ := strconv.Atoi(p[1])
			h, _ := strconv.Atoi(p[2])
			list = append(list, Monitor{p[0], w, h})
		}
	}
	if chosen < 0 || chosen >= len(list) {
		chosen = 0
	}
	return list, chosen
}
