package device

import (
	"bytes"
	"errors"
	"net"
	"testing"
	"time"
)

type writeLog struct {
	net.Conn
	writes [][]byte
	failAt int
}

func (w *writeLog) Write(b []byte) (int, error) {
	if w.failAt > 0 && len(w.writes)+1 == w.failAt {
		return 1, errors.New("gone")
	}
	w.writes = append(w.writes, append([]byte(nil), b...))
	return len(b), nil
}

func TestAPhoneIsWrittenToInSteps(t *testing.T) {
	for size, want := range map[int]int{0: 1, 10: 1, 4096: 1, 4097: 2, 40000: 10} {
		msg := bytes.Repeat([]byte("abcdefg"), size/7+1)[:size]
		w, began := &writeLog{}, time.Now()
		if n, err := (steppedConn{w}).Write(msg); n != size || err != nil {
			t.Errorf("%d: wrote %d, %v", size, n, err)
		}
		if len(w.writes) != want || !bytes.Equal(bytes.Join(w.writes, nil), msg) {
			t.Errorf("%d: %d writes, want %d, or not the message", size, len(w.writes), want)
		}
		if took, least := time.Since(began), time.Duration(want-1)*phoneWritePause; took < least {
			t.Errorf("%d: %v, with no pause between writes", size, took)
		}
		for _, b := range w.writes {
			if len(b) > maxPhoneWrite {
				t.Errorf("%d: a write of %d", size, len(b))
			}
		}
	}
	if n, err := (steppedConn{&writeLog{failAt: 2}}).Write(make([]byte, 9000)); n != 4097 || err == nil {
		t.Errorf("a failed write: %d, %v", n, err)
	}
}
