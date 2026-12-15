package main

import (
	"bytes"
	"encoding/binary"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestProbeAnswersOneByte(t *testing.T) {
	go serveProbePort("127.0.0.1:18281")
	time.Sleep(200 * time.Millisecond)
	c, err := net.Dial("udp", "127.0.0.1:18281")
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	_, _ = c.Write([]byte{7, 0x14})
	rep := make([]byte, 32)
	_ = c.SetReadDeadline(time.Now().Add(2 * time.Second))
	n, err := c.Read(rep)
	if err != nil || n != 1 || rep[0] != 7 {
		t.Fatalf("reply %x (%v), want the single byte 07", rep[:n], err)
	}
}

func record(name string, pid uint64) []byte {
	r := make([]byte, 0x17+len(name))
	r[0] = byte(len(name))
	binary.LittleEndian.PutUint64(r[8:], pid)
	r[0x15] = 0x20<<2 | 1 // ready
	copy(r[0x17:], name)
	return r
}

func statePacket(lobbyField uint64, seq uint32, rec []byte) []byte {
	st := make([]byte, stateLen)
	binary.LittleEndian.PutUint64(st, lobbyField)
	binary.LittleEndian.PutUint32(st[8:], seq)
	for i := 17; i < 49; i++ {
		st[i] = 0xff
	}
	st[17+3] = 9 // edge-03 answers fastest
	return append(st, rec...)
}

func TestLobbyCreateJoinAndHub(t *testing.T) {
	w := newWorld()
	ha := &net.UDPAddr{IP: net.IPv4(10, 0, 0, 1), Port: 1000}
	ja := &net.UDPAddr{IP: net.IPv4(10, 0, 0, 2), Port: 2000}
	la := &net.UDPAddr{IP: net.IPv4(10, 0, 0, 3), Port: 3000}
	h := w.handleState(statePacket(lobbyCreate, 1, record("host", 11)), ha)
	id := binary.LittleEndian.Uint64(h[0x10:])
	if id == 0 || h[0x20] != 0 || binary.LittleEndian.Uint32(h[0x18:]) != 1 {
		t.Fatalf("create reply %x", h[:0x48])
	}
	if e := binary.LittleEndian.Uint64(h[0:]); e != 4 {
		t.Fatalf("edge %d, want 4 (edge-03, 1-based)", e)
	}
	hs := binary.LittleEndian.Uint64(h[8:])
	if hs == 0 {
		t.Fatal("no session for the host")
	}
	if len(h) != 0x48+0x17+4+3 {
		t.Fatalf("reply len %d", len(h))
	}

	j := w.handleState(statePacket(id, 1, record("join", 22)), ja)
	if binary.LittleEndian.Uint64(j[0x10:]) != id || j[0x20] != 1 {
		t.Fatalf("join reply %x", j[:0x48])
	}
	js := binary.LittleEndian.Uint64(j[8:])

	if r := w.handleState(statePacket(0x1234560, 1, record("lost", 33)), la); binary.LittleEndian.Uint64(r[0x10:]) != 0 {
		t.Fatal("join of a missing lobby should leave the player idle")
	}
	sess := func(s uint64, acks [4]uint32, off int, data []byte) []byte {
		p := make([]byte, sessionHeader)
		binary.LittleEndian.PutUint64(p, s)
		for i, a := range acks {
			binary.LittleEndian.PutUint32(p[8+4*i:], a)
		}
		binary.LittleEndian.PutUint32(p[24:], uint32(off)<<8|uint32(len(data)))
		return append(p, data...)
	}
	_ = w.handleSession(sess(js, [4]uint32{}, 0, nil), ja)
	out := w.handleSession(sess(hs, [4]uint32{}, 0, []byte{0x00, 0x11}), ha)
	if len(out) != 2 {
		t.Fatalf("want an ack to the host and a push to the joiner, got %d packets", len(out))
	}
	if a := out[0].pkt; a[1] != 2 || a[0]>>4 != 3 {
		t.Fatalf("host ack %x: want 2 bytes held, slots 0+1 present", a)
	}
	p := out[1].pkt
	if out[1].to != ja || p[0]&0x0f != 1 || binary.LittleEndian.Uint32(p[4:]) != 2 || p[8] != 0x00 || p[9] != 0x11 {
		t.Fatalf("push to joiner %x", p)
	}
	// A resend of the same bytes adds nothing and pushes nothing.
	if out := w.handleSession(sess(hs, [4]uint32{}, 0, []byte{0x00, 0x11}), ha); len(out) != 1 {
		t.Fatalf("resend pushed %d packets", len(out))
	}
	// Once the joiner holds the host's 2 bytes, its answers carry no chunk.
	out = w.handleSession(sess(js, [4]uint32{2, 0, 0, 0}, 0, nil), ja)
	if out[0].pkt[0]&0x0f != 0 || len(out[0].pkt) != 4 {
		t.Fatalf("joiner answer %x, want header only", out[0].pkt)
	}
}

func TestProgressRoundTripByToken(t *testing.T) {
	s := testServer()
	tok := bytes.Repeat([]byte{7}, reqHeader)
	block := bytes.Repeat([]byte{0x5a}, progressBlock)
	post := func(path string, body []byte) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		s.route(rec, httptest.NewRequest(http.MethodPost, "https://x.spelunky2.net"+path, bytes.NewReader(body)))
		return rec
	}
	if got := post("/get", tok).Body.Len(); got != 0 {
		t.Fatalf("get before put: %d bytes", got)
	}
	post("/put", append(append([]byte(nil), tok...), block...))
	if got := post("/get", tok).Body.Bytes(); !bytes.Equal(got, block) {
		t.Fatalf("get after put: %d bytes", len(got))
	}
	a, b := post("/64b", tok).Body.Bytes(), post("/64b", tok).Body.Bytes()
	if len(a) != 4 || !bytes.Equal(a, b) || binary.LittleEndian.Uint32(a) > 0x1ffffff {
		t.Fatalf("64b %x / %x", a, b)
	}
}

func TestNoSessionUntilEveryoneIsReady(t *testing.T) {
	w := newWorld()
	ha := &net.UDPAddr{IP: net.IPv4(10, 0, 0, 1), Port: 1000}
	ja := &net.UDPAddr{IP: net.IPv4(10, 0, 0, 2), Port: 2000}
	host := record("host", 11)
	host[0x15] &^= 1
	h := w.handleState(statePacket(lobbyCreate, 1, host), ha)
	id := binary.LittleEndian.Uint64(h[0x10:])
	if id == 0 || binary.LittleEndian.Uint64(h[0:]) != 0 || binary.LittleEndian.Uint64(h[8:]) != 0 {
		t.Fatalf("unready host got %x", h[:0x18])
	}
	j := w.handleState(statePacket(id, 1, record("join", 22)), ja)
	if j[0x20] != 1 || binary.LittleEndian.Uint64(j[8:]) != 0 {
		t.Fatalf("join before the host is ready: %x", j[:0x21])
	}
	host[0x15] |= 1
	h = w.handleState(statePacket(lobbyCreate, 2, host), ha)
	if binary.LittleEndian.Uint64(h[0:]) == 0 || binary.LittleEndian.Uint64(h[8:]) == 0 {
		t.Fatalf("all ready, host still without a session: %x", h[:0x18])
	}
	if j = w.handleState(statePacket(id, 2, record("join", 22)), ja); binary.LittleEndian.Uint64(j[8:]) == 0 {
		t.Fatal("all ready, joiner still without a session")
	}
}

func TestLobbyMemberSourceIPBindingAndNATRebind(t *testing.T) {
	now := time.Unix(1_700_000_000, 0)
	w := newWorld()
	w.now = func() time.Time { return now }

	hostAddr1 := &net.UDPAddr{IP: net.IPv4(198, 51, 100, 10), Port: 40001}
	hostAddr2 := &net.UDPAddr{IP: net.IPv4(198, 51, 100, 10), Port: 50002} // same IP, new port (NAT rebind)
	spoofAddr := &net.UDPAddr{IP: net.IPv4(203, 0, 113, 99), Port: 40001} // different IP

	h := w.handleState(statePacket(lobbyCreate, 1, record("host", 11)), hostAddr1)
	if h == nil {
		t.Fatal("initial create failed")
	}
	lobbyID := binary.LittleEndian.Uint64(h[0x10:])
	sessID := binary.LittleEndian.Uint64(h[8:])
	if lobbyID == 0 || sessID == 0 {
		t.Fatalf("expected active lobby and session, got lobby=%x sess=%x", lobbyID, sessID)
	}

	// Same IP with a different UDP port (NAT rebind) must succeed and preserve the session.
	rebound := w.handleState(statePacket(lobbyID, 2, record("host", 11)), hostAddr2)
	if rebound == nil {
		t.Fatal("same-IP NAT port rebind was rejected")
	}
	if gotSess := binary.LittleEndian.Uint64(rebound[8:]); gotSess != sessID {
		t.Fatalf("rebound session = %x, want %x", gotSess, sessID)
	}

	// Spoofed state packet from a different IP trying to read the session must be dropped (nil reply).
	if leaked := w.handleState(statePacket(lobbyID, 3, record("host", 11)), spoofAddr); leaked != nil {
		t.Fatalf("spoofed packet received a reply (sess leak): %x", leaked)
	}

	// Spoofed idle packet (lobby=0) from a different IP must NOT evict the live member.
	if evict := w.handleState(statePacket(0, 4, record("host", 11)), spoofAddr); evict != nil {
		t.Fatalf("spoofed eviction received a reply: %x", evict)
	}
	check := w.handleState(statePacket(lobbyID, 5, record("host", 11)), hostAddr2)
	if check == nil || binary.LittleEndian.Uint64(check[0x10:]) != lobbyID || binary.LittleEndian.Uint64(check[8:]) != sessID {
		t.Fatalf("live member evicted or altered by spoofed packet: %x", check)
	}

	// After memberTTL expiry, the pid is no longer active and can re-register from a new IP.
	now = now.Add(memberTTL + time.Second)
	fresh := w.handleState(statePacket(lobbyCreate, 6, record("host", 11)), spoofAddr)
	if fresh == nil || binary.LittleEndian.Uint64(fresh[0x10:]) == 0 {
		t.Fatal("expired pid could not register from a new IP")
	}
	if binary.LittleEndian.Uint64(fresh[8:]) == sessID {
		t.Fatal("expired pid reused previous edge session id")
	}
}
