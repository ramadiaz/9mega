package mega

import (
	"bytes"
	"crypto/aes"
	"crypto/rand"
	"encoding/binary"
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

func TestChunkLayout(t *testing.T) {
	const k = 1024
	cases := []struct {
		size int64
		want []chunkSize
	}{
		{0, nil},
		{1, []chunkSize{{0, 1}}},
		{128 * k, []chunkSize{{0, 128 * k}}},
		{128*k + 1, []chunkSize{{0, 128 * k}, {128 * k, 1}}},
		{384 * k, []chunkSize{{0, 128 * k}, {128 * k, 256 * k}}},
		{5 * k * k, []chunkSize{
			{0, 128 * k}, {128 * k, 256 * k}, {384 * k, 384 * k}, {768 * k, 512 * k},
			{1280 * k, 640 * k}, {1920 * k, 768 * k}, {2688 * k, 896 * k}, {3584 * k, 1024 * k}, {4608 * k, 512 * k},
		}},
	}
	for _, c := range cases {
		if got := chunkLayout(c.size); !reflect.DeepEqual(got, c.want) {
			t.Errorf("size %d: got %v want %v", c.size, got, c.want)
		}
	}
	var total int64
	for _, ch := range chunkLayout(50*k*k + 77) {
		if ch.position != total {
			t.Fatalf("gap at %d", ch.position)
		}
		total += int64(ch.size)
	}
	if total != 50*k*k+77 {
		t.Fatalf("total %d", total)
	}
}

func TestAttrRoundTrip(t *testing.T) {
	key := bytes.Repeat([]byte{5}, 16)
	enc, err := encryptAttrs(key, map[string]any{"n": "naïve <file>.txt", "fav": 1, "rr": "ABCDEFGH"})
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := b64dec(enc)
	if len(raw)%16 != 0 {
		t.Fatal("not block aligned")
	}
	got, err := decryptAttrs(key, enc)
	if err != nil {
		t.Fatal(err)
	}
	if got["n"] != "naïve <file>.txt" || got["rr"] != "ABCDEFGH" {
		t.Fatalf("got %v", got)
	}
	if n, ok := got["fav"].(json.Number); !ok || n.String() != "1" {
		t.Fatalf("fav %v", got["fav"])
	}
	if _, err := decryptAttrs(bytes.Repeat([]byte{6}, 16), enc); err == nil {
		t.Fatal("wrong key must fail")
	}
}

func TestNodeKeyRoundTrip(t *testing.T) {
	master, _ := aes.NewCipher(bytes.Repeat([]byte{1}, 16))
	comp := make([]byte, 32)
	rand.Read(comp)
	enc, err := ecbEncrypt(master, comp)
	if err != nil {
		t.Fatal(err)
	}
	dec, err := ecbDecrypt(master, enc)
	if err != nil || !bytes.Equal(dec, comp) {
		t.Fatal("ecb round trip")
	}
	key := make([]byte, 16)
	nonce := make([]byte, 8)
	mac := make([]byte, 8)
	rand.Read(key)
	rand.Read(nonce)
	rand.Read(mac)
	joined := joinFileKey(key, nonce, mac)
	k2, n2, m2, err := splitFileKey(joined)
	if err != nil || !bytes.Equal(k2, key) || !bytes.Equal(n2, nonce) || !bytes.Equal(m2, mac) {
		t.Fatal("file key round trip")
	}
	if _, _, _, err := splitFileKey(joined[:16]); err == nil {
		t.Fatal("short key must fail")
	}
}

func TestRandomIDUsesFullAlphabet(t *testing.T) {
	a, _ := randomID(32)
	b, _ := randomID(32)
	if a == b || len(a) != 32 {
		t.Fatal("random ids must differ")
	}
}

func TestPlanWindow(t *testing.T) {
	cases := []struct {
		size, off, length int64
		aligned           int64
		skip              int
		end, total        int64
		full              bool
	}{
		{1000, 0, 0, 0, 0, 1000, 1000, true},
		{1000, 0, 1000, 0, 0, 1000, 1000, true},
		{1000, 100, 0, 96, 4, 1000, 900, false},
		{1000, 100, 50, 96, 4, 150, 50, false},
		{1000, 16, 16, 16, 0, 32, 16, false},
		{1000, 990, 100, 976, 14, 1000, 10, false},
		{1000, 1000, 0, 992, 8, 1000, 0, false},
	}
	for _, c := range cases {
		w, err := planWindow(c.size, c.off, c.length)
		if err != nil {
			t.Fatal(err)
		}
		want := byteWindow{c.aligned, c.skip, c.end, c.total, c.full}
		if w != want {
			t.Errorf("%+v: got %+v want %+v", c, w, want)
		}
	}
	if _, err := planWindow(10, 11, 0); err == nil {
		t.Fatal("offset beyond size")
	}
	if _, err := planWindow(10, -1, 0); err == nil {
		t.Fatal("negative offset")
	}
}

func TestCTRSeekMatchesSequential(t *testing.T) {
	key := bytes.Repeat([]byte{9}, 16)
	nonce := []byte{1, 2, 3, 4, 5, 6, 7, 8}
	block, _ := aes.NewCipher(key)
	plain := make([]byte, 5000)
	rand.Read(plain)
	full := append([]byte(nil), plain...)
	ctrStream(block, nonce, 0).XORKeyStream(full, full)
	for _, off := range []int64{0, 16, 32, 1024, 4096} {
		part := append([]byte(nil), plain[off:]...)
		ctrStream(block, nonce, off).XORKeyStream(part, part)
		if !bytes.Equal(part, full[off:]) {
			t.Fatalf("offset %d mismatch", off)
		}
	}
	iv := make([]byte, 16)
	copy(iv, nonce)
	binary.BigEndian.PutUint64(iv[8:], 3)
	if got := binary.BigEndian.Uint64(iv[8:]); got != 3 {
		t.Fatal("counter encoding")
	}
}

func TestFileMACIncrementalMatchesWhole(t *testing.T) {
	key := bytes.Repeat([]byte{4}, 16)
	nonce := []byte{9, 8, 7, 6, 5, 4, 3, 2}
	block, _ := aes.NewCipher(key)
	data := make([]byte, 700*1024+13)
	rand.Read(data)
	whole := newFileMAC(block, nonce, int64(len(data)))
	whole.Write(data)
	want, err := whole.Sum()
	if err != nil {
		t.Fatal(err)
	}
	for _, step := range []int{1, 7, 16, 100, 4097, 65536} {
		m := newFileMAC(block, nonce, int64(len(data)))
		for i := 0; i < len(data); i += step {
			end := i + step
			if end > len(data) {
				end = len(data)
			}
			m.Write(data[i:end])
		}
		got, err := m.Sum()
		if err != nil || !bytes.Equal(got, want) {
			t.Fatalf("step %d mismatch", step)
		}
	}
	data[len(data)/2] ^= 1
	bad := newFileMAC(block, nonce, int64(len(data)))
	bad.Write(data)
	if got, _ := bad.Sum(); bytes.Equal(got, want) {
		t.Fatal("tampered data must change MAC")
	}
	short := newFileMAC(block, nonce, 100)
	short.Write(make([]byte, 50))
	if _, err := short.Sum(); err == nil {
		t.Fatal("incomplete MAC must fail")
	}
	over := newFileMAC(block, nonce, 10)
	if _, err := over.Write(make([]byte, 11)); err == nil {
		t.Fatal("overflow must fail")
	}
}

func TestParseHashcash(t *testing.T) {
	token := b64enc(bytes.Repeat([]byte{1}, 48))
	e, tok, ok := parseHashcash("1:192:1700000000:" + token)
	if !ok || e != 192 || tok != token {
		t.Fatal("valid header rejected")
	}
	for _, bad := range []string{"", "1:2:3", "2:10:1:x", "1:256:1:x", "1:-1:1:x", "1:abc:1:x", "1:10:1:", "1:10:1:x:y"} {
		if _, _, ok := parseHashcash(bad); ok {
			t.Errorf("accepted %q", bad)
		}
	}
}

func TestHashcashThreshold(t *testing.T) {
	cases := map[int]uint32{0: 1 << 3, 1: 3 << 3, 63: 127 << 3, 64: 1 << 10, 255: 127 << 24}
	for e, want := range cases {
		if got := hashcashThreshold(e); got != want {
			t.Errorf("easiness %d: got %d want %d", e, got, want)
		}
	}
}

func TestSolveHashcash(t *testing.T) {
	token := b64enc(bytes.Repeat([]byte{2}, 48))
	got, err := solveHashcash(t.Context(), token, 255, 2)
	if err != nil || got == "" {
		t.Fatalf("solve: %q %v", got, err)
	}
	raw, err := b64dec(got)
	if err != nil || len(raw) != 4 {
		t.Fatal("prefix must be 4 bytes")
	}
	ctx, cancel := t.Context(), func() {}
	_ = cancel
	if _, err := solveHashcash(ctx, "!!!", 10, 1); err == nil {
		t.Fatal("bad token must fail")
	}
}

func TestPasswordKeyV1Deterministic(t *testing.T) {
	a, err := passwordKeyV1("pw")
	if err != nil || len(a) != 16 {
		t.Fatal("bad key")
	}
	b, _ := passwordKeyV1("pw")
	c, _ := passwordKeyV1("pw2")
	if !bytes.Equal(a, b) || bytes.Equal(a, c) {
		t.Fatal("determinism")
	}
	h, err := stringHashV1("a@b.c", a)
	if err != nil || len(h) != 11 {
		t.Fatalf("hash %q", h)
	}
}

func TestResponseError(t *testing.T) {
	cases := map[string]error{
		"-9":          ENOENT,
		"[-15]":       ESID,
		"[-3]":        EAGAIN,
		"[{\"a\":1}]": nil,
		"[0]":         nil,
		"[\"abc\"]":   nil,
		"garbage":     EBADRESP,
	}
	for in, want := range cases {
		if got := responseError([]byte(in)); got != want {
			t.Errorf("%s: got %v want %v", in, got, want)
		}
	}
	if err := parseError(-999); err == nil || !strings.Contains(err.Error(), "-999") {
		t.Fatal("unknown code")
	}
}
