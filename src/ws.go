package main

import (
	"bufio"
	"crypto/sha1"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

const wsGUID = "258EAFA5-E914-47DA-95CA-C5AB0DC85B11"

// maxFrame: سقف أي إطار جاي من الموبايل. الأوامر نص صغير، فمفيش داعي لأكتر من كده.
const maxFrame = 64 << 10

func frameTooBig(n int) bool { return n < 0 || n > maxFrame }

type wsConn struct {
	c  net.Conn
	br *bufio.Reader
	mu sync.Mutex
}

func upgrade(w http.ResponseWriter, r *http.Request) (*wsConn, error) {
	if !strings.EqualFold(r.Header.Get("Upgrade"), "websocket") {
		return nil, errors.New("ليس WebSocket")
	}
	key := r.Header.Get("Sec-WebSocket-Key")
	if key == "" {
		return nil, errors.New("مفتاح ناقص")
	}
	hj, ok := w.(http.Hijacker)
	if !ok {
		return nil, errors.New("لا أستطيع استلام الاتصال")
	}
	conn, brw, err := hj.Hijack()
	if err != nil {
		return nil, err
	}
	h := sha1.Sum([]byte(key + wsGUID))
	accept := base64.StdEncoding.EncodeToString(h[:])
	resp := "HTTP/1.1 101 Switching Protocols\r\nUpgrade: websocket\r\nConnection: Upgrade\r\nSec-WebSocket-Accept: " + accept + "\r\n\r\n"
	if _, err := conn.Write([]byte(resp)); err != nil {
		conn.Close()
		return nil, err
	}
	conn.SetDeadline(time.Time{})
	return &wsConn{c: conn, br: brw.Reader}, nil
}

func (w *wsConn) writeFrame(opcode byte, payload []byte) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	// سقف زمن للكتابة: اتصال بيسحب مبتعلقش البرنامج
	w.c.SetWriteDeadline(time.Now().Add(5 * time.Second))
	hdr := []byte{0x80 | opcode}
	n := len(payload)
	switch {
	case n < 126:
		hdr = append(hdr, byte(n))
	case n < 65536:
		hdr = append(hdr, 126, byte(n>>8), byte(n))
	default:
		hdr = append(hdr, 127, 0, 0, 0, 0, byte(n>>24), byte(n>>16), byte(n>>8), byte(n))
	}
	if _, err := w.c.Write(hdr); err != nil {
		return err
	}
	_, err := w.c.Write(payload)
	return err
}

func (w *wsConn) WriteBinary(b []byte) error { return w.writeFrame(0x2, b) }
func (w *wsConn) WriteText(s string) error   { return w.writeFrame(0x1, []byte(s)) }
func (w *wsConn) Ping() error                { return w.writeFrame(0x9, nil) }
func (w *wsConn) Close() error               { w.writeFrame(0x8, nil); return w.c.Close() }

// ReadMessage يقرأ رسالة واحدة (بيفك القناع ويرد على ping لوحده)
func (w *wsConn) ReadMessage() (byte, []byte, error) {
	for {
		// المهلة بتتجدد مع كل إطار (حتى pong)، مش مع كل رسالة
		w.c.SetReadDeadline(time.Now().Add(60 * time.Second))
		var h [2]byte
		if _, err := io.ReadFull(w.br, h[:]); err != nil {
			return 0, nil, err
		}
		opcode := h[0] & 0x0f
		masked := h[1]&0x80 != 0
		n := int(h[1] & 0x7f)
		if n == 126 {
			var b [2]byte
			if _, err := io.ReadFull(w.br, b[:]); err != nil {
				return 0, nil, err
			}
			n = int(binary.BigEndian.Uint16(b[:]))
		} else if n == 127 {
			var b [8]byte
			if _, err := io.ReadFull(w.br, b[:]); err != nil {
				return 0, nil, err
			}
			n = int(binary.BigEndian.Uint64(b[:]))
		}
		if frameTooBig(n) {
			return 0, nil, errors.New("رسالة كبيرة")
		}
		if !masked {
			return 0, nil, errors.New("إطار من غير قناع")
		}
		var mask [4]byte
		if masked {
			if _, err := io.ReadFull(w.br, mask[:]); err != nil {
				return 0, nil, err
			}
		}
		payload := make([]byte, n)
		if n > 0 {
			if _, err := io.ReadFull(w.br, payload); err != nil {
				return 0, nil, err
			}
		}
		if masked {
			for i := range payload {
				payload[i] ^= mask[i%4]
			}
		}
		switch opcode {
		case 0x9: // ping
			w.writeFrame(0xA, payload)
			continue
		case 0x8:
			return opcode, nil, io.EOF
		case 0xA:
			continue
		}
		return opcode, payload, nil
	}
}

type inMsg struct {
	T string  `json:"t"`
	X float64 `json:"x"`
	Y float64 `json:"y"`
	B int     `json:"b"`
	D int     `json:"d"`
	K string  `json:"k"`
	S string  `json:"s"`
}

var wsActive int32

// عدّادات الأوامر اللي وصلت لطبقة التنفيذ (بتظهر في التشخيص)
var (
	inMu sync.Mutex
	inC  = map[string]int{}
)

func countInput(kind string) {
	inMu.Lock()
	inC[kind]++
	inMu.Unlock()
}

func inputStats() map[string]int {
	inMu.Lock()
	defer inMu.Unlock()
	out := map[string]int{}
	for k, v := range inC {
		out[k] = v
	}
	return out
}

func wsHandler(w http.ResponseWriter, r *http.Request) {
	if !rAuthed(r) {
		http.Error(w, "no", http.StatusForbidden)
		return
	}
	// جلسة واحدة = اتصال بث واحد بس.
	if !originOK(r) {
		http.Error(w, "bad origin", http.StatusForbidden)
		return
	}
	if atomic.AddInt32(&wsActive, 1) > 1 {
		atomic.AddInt32(&wsActive, -1)
		http.Error(w, "busy", http.StatusServiceUnavailable)
		return
	}
	defer atomic.AddInt32(&wsActive, -1)
	c, err := upgrade(w, r)
	if err != nil {
		return
	}
	defer c.Close()
	logEv("remote-ws-open", map[string]any{"ip": r.RemoteAddr})

	done := make(chan struct{})
	var once sync.Once
	stop := func() { once.Do(func() { close(done) }) }

	// بث الشاشة: ٨ كادر في الثانية بحد أقصى
	go func() {
		t := time.NewTicker(125 * time.Millisecond)
		defer t.Stop()
		fails := 0
		for {
			select {
			case <-done:
				return
			case <-t.C:
				jpg, err := captureJPEG(1280, 55)
				if err != nil {
					fails++
					if fails == 3 {
						c.WriteText(`{"t":"err","msg":"لا أستطيع قراءة الشاشة"}`)
					}
					continue
				}
				fails = 0
				if err := c.WriteBinary(jpg); err != nil {
					stop()
					return
				}
				rMu.Lock()
				if rSess == nil || time.Now().After(rSess.Expires) {
					rMu.Unlock()
					stop()
					return
				}
				rMu.Unlock()
			}
		}
	}()

	// ping كل ٢٠ ثانية: المتصفح بيرد pong تلقائي، فالاتصال بيفضل عايش
	go func() {
		t := time.NewTicker(20 * time.Second)
		defer t.Stop()
		for {
			select {
			case <-done:
				return
			case <-t.C:
				if err := c.writeFrame(0x9, nil); err != nil {
					stop()
					return
				}
			}
		}
	}()

	for {
		c.c.SetReadDeadline(time.Now().Add(60 * time.Second))
		_, data, err := c.ReadMessage()
		if err != nil {
			break
		}
		var m inMsg
		if json.Unmarshal(data, &m) != nil {
			continue
		}
		// النبضة وأي رسالة مش أمر: مش بتتحسب أمر ومش بتغيّر «آخر أمر»
		if m.T != "m" && m.T != "md" && m.T != "mu" && m.T != "w" && m.T != "k" && m.T != "txt" {
			continue
		}
		rMu.Lock()
		if rSess != nil {
			rSess.Inputs++
			rSess.LastInput = time.Now()
		}
		rMu.Unlock()
		switch m.T {
		case "m":
			moveMouse(m.X, m.Y)
			countInput("move")
		case "md":
			mouseButton(m.B, true)
			countInput("buttonDown")
		case "mu":
			mouseButton(m.B, false)
			countInput("buttonUp")
		case "w":
			mouseWheel(m.D)
			countInput("wheel")
		case "k":
			keyByName(m.K, m.D == 1)
			countInput("key")
		case "txt":
			if len(m.S) <= 500 {
				typeText(m.S)
				countInput("text")
			}
		}
	}
	stop()
	logEv("remote-ws-close", map[string]any{"ip": r.RemoteAddr})
}
