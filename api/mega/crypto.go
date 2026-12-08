package mega

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"math/big"
	"strings"
)

type chunkSize struct {
	position int64
	size     int
}

const (
	minChunk     = 131072
	maxChunk     = 1048576
	rampedChunks = 8
)

func chunkLayout(size int64) []chunkSize {
	var chunks []chunkSize
	var pos int64
	for i := 1; size > 0; i++ {
		c := maxChunk
		if i <= rampedChunks {
			c = i * minChunk
		}
		if size < int64(c) {
			c = int(size)
		}
		chunks = append(chunks, chunkSize{position: pos, size: c})
		pos += int64(c)
		size -= int64(c)
	}
	return chunks
}

func b64enc(b []byte) string {
	return base64.RawURLEncoding.EncodeToString(b)
}

func b64dec(s string) ([]byte, error) {
	s = strings.TrimRight(s, "=")
	s = strings.ReplaceAll(s, "+", "-")
	s = strings.ReplaceAll(s, "/", "_")
	return base64.RawURLEncoding.DecodeString(s)
}

func zeroPad(b []byte, q int) []byte {
	if rem := len(b) % q; rem != 0 {
		out := make([]byte, len(b)+q-rem)
		copy(out, b)
		return out
	}
	return b
}

func ecbEncrypt(block cipher.Block, src []byte) ([]byte, error) {
	bs := block.BlockSize()
	if len(src)%bs != 0 {
		return nil, EKEY
	}
	dst := make([]byte, len(src))
	for i := 0; i < len(src); i += bs {
		block.Encrypt(dst[i:i+bs], src[i:i+bs])
	}
	return dst, nil
}

func ecbDecrypt(block cipher.Block, src []byte) ([]byte, error) {
	bs := block.BlockSize()
	if len(src)%bs != 0 {
		return nil, EKEY
	}
	dst := make([]byte, len(src))
	for i := 0; i < len(src); i += bs {
		block.Decrypt(dst[i:i+bs], src[i:i+bs])
	}
	return dst, nil
}

func randomBytes(n int) ([]byte, error) {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		return nil, err
	}
	return b, nil
}

func randomID(n int) (string, error) {
	const alphabet = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789"
	b, err := randomBytes(n)
	if err != nil {
		return "", err
	}
	out := make([]byte, n)
	for i, v := range b {
		out[i] = alphabet[int(v)%len(alphabet)]
	}
	return string(out), nil
}

var zeroIV = make([]byte, aes.BlockSize)

func encryptAttrs(key []byte, attrs map[string]any) (string, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return "", err
	}
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(attrs); err != nil {
		return "", err
	}
	data := append([]byte("MEGA"), bytes.TrimRight(buf.Bytes(), "\n")...)
	data = zeroPad(data, aes.BlockSize)
	cipher.NewCBCEncrypter(block, zeroIV).CryptBlocks(data, data)
	return b64enc(data), nil
}

func decryptAttrs(key []byte, data string) (map[string]any, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	raw, err := b64dec(data)
	if err != nil {
		return nil, err
	}
	if len(raw) == 0 || len(raw)%aes.BlockSize != 0 {
		return nil, EBADATTR
	}
	cipher.NewCBCDecrypter(block, zeroIV).CryptBlocks(raw, raw)
	if !bytes.HasPrefix(raw, []byte("MEGA")) {
		return nil, EBADATTR
	}
	body := bytes.TrimRight(raw[4:], "\x00")
	attrs := map[string]any{}
	dec := json.NewDecoder(bytes.NewReader(body))
	dec.UseNumber()
	if err := dec.Decode(&attrs); err != nil {
		return nil, EBADATTR
	}
	return attrs, nil
}

func splitFileKey(comp []byte) (key, nonce, mac []byte, err error) {
	if len(comp) != 32 {
		return nil, nil, nil, EKEY
	}
	key = make([]byte, 16)
	for i := range key {
		key[i] = comp[i] ^ comp[16+i]
	}
	return key, comp[16:24], comp[24:32], nil
}

func joinFileKey(key, nonce, mac []byte) []byte {
	comp := make([]byte, 32)
	for i := 0; i < 16; i++ {
		comp[i] = key[i]
	}
	for i := 0; i < 8; i++ {
		comp[i] ^= nonce[i]
		comp[8+i] ^= mac[i]
	}
	copy(comp[16:24], nonce)
	copy(comp[24:32], mac)
	return comp
}

func ctrStream(block cipher.Block, nonce []byte, position int64) cipher.Stream {
	iv := make([]byte, aes.BlockSize)
	copy(iv, nonce[:8])
	binary.BigEndian.PutUint64(iv[8:], uint64(position/aes.BlockSize))
	return cipher.NewCTR(block, iv)
}

type fileMAC struct {
	block   cipher.Block
	macIV   []byte
	chunks  []chunkSize
	idx     int
	inChunk int
	cur     cipher.BlockMode
	curLast [16]byte
	partial [16]byte
	plen    int
	outer   cipher.BlockMode
	outLast [16]byte
	scratch []byte
}

func newFileMAC(block cipher.Block, nonce []byte, size int64) *fileMAC {
	iv := make([]byte, aes.BlockSize)
	copy(iv, nonce[:8])
	copy(iv[8:], nonce[:8])
	m := &fileMAC{
		block:   block,
		macIV:   iv,
		chunks:  chunkLayout(size),
		outer:   cipher.NewCBCEncrypter(block, zeroIV),
		scratch: make([]byte, 4096),
	}
	m.cur = cipher.NewCBCEncrypter(block, iv)
	return m
}

func (m *fileMAC) Write(p []byte) (int, error) {
	total := len(p)
	for len(p) > 0 {
		if m.idx >= len(m.chunks) {
			return total - len(p), errors.New("mega: data beyond declared size")
		}
		remaining := m.chunks[m.idx].size - m.inChunk
		take := len(p)
		if take > remaining {
			take = remaining
		}
		m.feed(p[:take])
		m.inChunk += take
		p = p[take:]
		if m.inChunk == m.chunks[m.idx].size {
			m.finishChunk()
		}
	}
	return total, nil
}

func (m *fileMAC) feed(p []byte) {
	if m.plen > 0 {
		n := copy(m.partial[m.plen:], p)
		m.plen += n
		p = p[n:]
		if m.plen == aes.BlockSize {
			m.cur.CryptBlocks(m.curLast[:], m.partial[:])
			m.plen = 0
		}
	}
	whole := len(p) - len(p)%aes.BlockSize
	for off := 0; off < whole; {
		n := whole - off
		if n > len(m.scratch) {
			n = len(m.scratch)
		}
		m.cur.CryptBlocks(m.scratch[:n], p[off:off+n])
		copy(m.curLast[:], m.scratch[n-aes.BlockSize:n])
		off += n
	}
	if rest := p[whole:]; len(rest) > 0 {
		m.plen = copy(m.partial[:], rest)
	}
}

func (m *fileMAC) finishChunk() {
	if m.plen > 0 {
		for i := m.plen; i < aes.BlockSize; i++ {
			m.partial[i] = 0
		}
		m.cur.CryptBlocks(m.curLast[:], m.partial[:])
		m.plen = 0
	}
	m.outer.CryptBlocks(m.outLast[:], m.curLast[:])
	m.idx++
	m.inChunk = 0
	m.cur = cipher.NewCBCEncrypter(m.block, m.macIV)
}

func (m *fileMAC) Sum() ([]byte, error) {
	if m.idx != len(m.chunks) {
		return nil, EINCOMPLETE
	}
	out := make([]byte, 8)
	for i := 0; i < 4; i++ {
		out[i] = m.outLast[i] ^ m.outLast[4+i]
		out[4+i] = m.outLast[8+i] ^ m.outLast[12+i]
	}
	return out, nil
}

func passwordKeyV1(password string) ([]byte, error) {
	padded := zeroPad([]byte(password), 4)
	words := len(padded) / 4
	pkey := []byte{
		0x93, 0xC4, 0x67, 0xE3, 0x7D, 0xB0, 0xC7, 0xA4,
		0xD1, 0xBE, 0x3F, 0x81, 0x01, 0x52, 0xCB, 0x56,
	}
	var ciphers []cipher.Block
	for j := 0; j < words; j += 4 {
		k := make([]byte, 16)
		end := (j + 4) * 4
		if end > len(padded) {
			end = len(padded)
		}
		copy(k, padded[j*4:end])
		b, err := aes.NewCipher(k)
		if err != nil {
			return nil, err
		}
		ciphers = append(ciphers, b)
	}
	for i := 0; i < 65536; i++ {
		for _, c := range ciphers {
			c.Encrypt(pkey, pkey)
		}
	}
	return pkey, nil
}

func stringHashV1(s string, key []byte) (string, error) {
	padded := zeroPad([]byte(s), 4)
	h := make([]byte, 16)
	for i := 0; i < len(padded)/4; i++ {
		slot := (i & 3) * 4
		for j := 0; j < 4; j++ {
			h[slot+j] ^= padded[i*4+j]
		}
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return "", err
	}
	for i := 0; i < 16384; i++ {
		block.Encrypt(h, h)
	}
	out := make([]byte, 0, 8)
	out = append(out, h[0:4]...)
	out = append(out, h[8:12]...)
	return b64enc(out), nil
}

func readMPI(b []byte) (*big.Int, []byte, error) {
	if len(b) < 2 {
		return nil, nil, EKEY
	}
	n := (int(b[0])<<8 | int(b[1]) + 7) >> 3
	if len(b) < 2+n {
		return nil, nil, EKEY
	}
	return new(big.Int).SetBytes(b[2 : 2+n]), b[2+n:], nil
}

func decryptSessionID(privk, csid string, master []byte) (string, error) {
	block, err := aes.NewCipher(master)
	if err != nil {
		return "", err
	}
	raw, err := b64dec(privk)
	if err != nil {
		return "", err
	}
	pk, err := ecbDecrypt(block, zeroPad(raw, aes.BlockSize))
	if err != nil {
		return "", err
	}
	c, err := b64dec(csid)
	if err != nil {
		return "", err
	}
	m, _, err := readMPI(c)
	if err != nil {
		return "", err
	}
	p, rest, err := readMPI(pk)
	if err != nil {
		return "", err
	}
	q, rest, err := readMPI(rest)
	if err != nil {
		return "", err
	}
	d, _, err := readMPI(rest)
	if err != nil {
		return "", err
	}
	n := new(big.Int).Mul(p, q)
	if n.Sign() == 0 {
		return "", EKEY
	}
	r := new(big.Int).Exp(m, d, n).Bytes()
	if len(r) < 43 {
		return "", EKEY
	}
	return b64enc(r[:43]), nil
}
