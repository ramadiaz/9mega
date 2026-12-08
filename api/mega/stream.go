package mega

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"
)

const uploadChunkTimeout = 5 * time.Minute

type byteWindow struct {
	alignedStart int64
	skip         int
	end          int64
	total        int64
	full         bool
}

func planWindow(size, offset, length int64) (byteWindow, error) {
	if offset < 0 || offset > size {
		return byteWindow{}, ERANGE
	}
	end := size
	if length > 0 && offset+length < size {
		end = offset + length
	}
	aligned := offset - offset%aes.BlockSize
	return byteWindow{
		alignedStart: aligned,
		skip:         int(offset - aligned),
		end:          end,
		total:        end - offset,
		full:         offset == 0 && end == size,
	}, nil
}

type downloadReader struct {
	body      io.ReadCloser
	cancel    context.CancelFunc
	stream    cipher.Stream
	skip      int
	remaining int64
	mac       *fileMAC
	wantMAC   []byte
	err       error
}

func (r *downloadReader) Read(p []byte) (int, error) {
	if r.err != nil {
		return 0, r.err
	}
	if r.skip > 0 {
		buf := make([]byte, r.skip)
		n, err := io.ReadFull(r.body, buf)
		r.stream.XORKeyStream(buf[:n], buf[:n])
		r.skip -= n
		if err != nil {
			r.err = unexpected(err)
			return 0, r.err
		}
	}
	if r.remaining == 0 {
		r.err = r.finish()
		return 0, r.err
	}
	if int64(len(p)) > r.remaining {
		p = p[:r.remaining]
	}
	if len(p) == 0 {
		return 0, nil
	}
	n, err := r.body.Read(p)
	if n > 0 {
		r.stream.XORKeyStream(p[:n], p[:n])
		r.remaining -= int64(n)
		if r.mac != nil {
			_, _ = r.mac.Write(p[:n])
		}
	}
	if err != nil {
		if errors.Is(err, io.EOF) {
			if r.remaining > 0 {
				r.err = io.ErrUnexpectedEOF
				return n, r.err
			}
			r.err = r.finish()
			if n > 0 && r.err != nil && !errors.Is(r.err, io.EOF) {
				return n, nil
			}
			return n, r.err
		}
		r.err = err
		return n, err
	}
	if r.remaining == 0 {
		if ferr := r.finish(); ferr != nil && !errors.Is(ferr, io.EOF) {
			r.err = ferr
		}
	}
	return n, nil
}

func (r *downloadReader) finish() error {
	if r.mac != nil {
		sum, err := r.mac.Sum()
		if err != nil {
			return err
		}
		if !bytes.Equal(sum, r.wantMAC) {
			return EMACMISMATCH
		}
	}
	return io.EOF
}

func unexpected(err error) error {
	if errors.Is(err, io.EOF) {
		return io.ErrUnexpectedEOF
	}
	return err
}

func (r *downloadReader) Close() error {
	r.cancel()
	return r.body.Close()
}

type emptyReader struct{}

func (emptyReader) Read([]byte) (int, error) { return 0, io.EOF }
func (emptyReader) Close() error             { return nil }

func (a *account) Open(ctx context.Context, handle string, offset, length int64) (io.ReadCloser, error) {
	n, err := a.lookup(handle)
	if err != nil {
		return nil, err
	}
	if n.kind != KindFile {
		return nil, EARGS
	}
	key, nonce, mac, err := splitFileKey(n.key)
	if err != nil {
		return nil, err
	}
	var res respDownload
	if err := a.api.call(ctx, cmdDownload{Cmd: "g", G: 1, N: handle, SSL: a.api.sslFlag()}, &res); err != nil {
		return nil, err
	}
	if err := parseError(res.Err); err != nil {
		return nil, err
	}
	win, err := planWindow(res.Size, offset, length)
	if err != nil {
		return nil, err
	}
	if win.total == 0 {
		return emptyReader{}, nil
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	rctx, cancel := context.WithCancel(ctx)
	body, err := a.api.fetchRange(rctx, a.api.forceScheme(res.G), win.alignedStart, win.end)
	if err != nil {
		cancel()
		return nil, err
	}
	rd := &downloadReader{
		body:      body,
		cancel:    cancel,
		stream:    ctrStream(block, nonce, win.alignedStart),
		skip:      win.skip,
		remaining: win.total,
	}
	if win.full {
		rd.mac = newFileMAC(block, nonce, res.Size)
		rd.wantMAC = mac
	}
	return rd, nil
}

func (c *apiClient) fetchRange(ctx context.Context, base string, start, end int64) (io.ReadCloser, error) {
	target := fmt.Sprintf("%s/%d-%d", strings.TrimRight(base, "/"), start, end-1)
	wait := c.backoff
	var last error
	for attempt := 0; attempt <= c.retries; attempt++ {
		if attempt > 0 {
			if err := sleepCtx(ctx, wait); err != nil {
				return nil, err
			}
			wait *= 2
			if wait > maxBackoff {
				wait = maxBackoff
			}
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
		if err != nil {
			return nil, err
		}
		resp, err := c.http.Do(req)
		if err != nil {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			last = err
			continue
		}
		if resp.StatusCode == http.StatusOK || resp.StatusCode == http.StatusPartialContent {
			return resp.Body, nil
		}
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 512))
		resp.Body.Close()
		last = fmt.Errorf("mega: storage status %d", resp.StatusCode)
		if resp.StatusCode == http.StatusNotFound || resp.StatusCode == http.StatusForbidden {
			return nil, last
		}
	}
	return nil, last
}

func (c *apiClient) postChunk(ctx context.Context, target string, data []byte) ([]byte, error) {
	wait := c.backoff
	var last error
	for attempt := 0; attempt <= c.retries; attempt++ {
		if attempt > 0 {
			if err := sleepCtx(ctx, wait); err != nil {
				return nil, err
			}
			wait *= 2
			if wait > maxBackoff {
				wait = maxBackoff
			}
		}
		actx, cancel := context.WithTimeout(ctx, uploadChunkTimeout)
		req, err := http.NewRequestWithContext(actx, http.MethodPost, target, bytes.NewReader(data))
		if err != nil {
			cancel()
			return nil, err
		}
		resp, err := c.http.Do(req)
		if err != nil {
			cancel()
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			last = err
			continue
		}
		body, rerr := io.ReadAll(resp.Body)
		resp.Body.Close()
		cancel()
		if rerr != nil {
			last = rerr
			continue
		}
		if resp.StatusCode != http.StatusOK {
			last = fmt.Errorf("mega: storage status %d", resp.StatusCode)
			continue
		}
		trimmed := bytes.TrimSpace(body)
		if len(trimmed) > 0 && trimmed[0] == '-' {
			n, perr := strconv.Atoi(string(trimmed))
			if perr == nil {
				e := parseError(ErrorCode(n))
				if errors.Is(e, EAGAIN) {
					last = e
					continue
				}
				return nil, e
			}
		}
		return trimmed, nil
	}
	return nil, last
}

func (a *account) Upload(ctx context.Context, parent, name string, size int64, body io.Reader, progress func(done int64)) (Entry, error) {
	name = strings.TrimSpace(name)
	if name == "" || size < 0 || body == nil {
		return Entry{}, EARGS
	}
	if _, err := a.lookupFolder(parent); err != nil {
		return Entry{}, err
	}
	var up respUpload
	if err := a.api.call(ctx, cmdUpload{Cmd: "u", S: size, SSL: a.api.sslFlag()}, &up); err != nil {
		return Entry{}, err
	}
	if up.P == "" {
		return Entry{}, EBADRESP
	}
	uploadURL := strings.TrimRight(a.api.forceScheme(up.P), "/")
	key, err := randomBytes(aes.BlockSize)
	if err != nil {
		return Entry{}, err
	}
	nonce, err := randomBytes(8)
	if err != nil {
		return Entry{}, err
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return Entry{}, err
	}
	mac := newFileMAC(block, nonce, size)
	chunks := chunkLayout(size)
	var completion []byte
	if size == 0 {
		completion, err = a.api.postChunk(ctx, uploadURL+"/0", nil)
		if err != nil {
			return Entry{}, err
		}
	}
	buf := make([]byte, maxChunk)
	var done int64
	for _, ch := range chunks {
		if err := ctx.Err(); err != nil {
			return Entry{}, err
		}
		plain := buf[:ch.size]
		if _, err := io.ReadFull(body, plain); err != nil {
			if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
				return Entry{}, fmt.Errorf("mega: upload body shorter than declared size %d", size)
			}
			return Entry{}, err
		}
		if _, err := mac.Write(plain); err != nil {
			return Entry{}, err
		}
		ctrStream(block, nonce, ch.position).XORKeyStream(plain, plain)
		resp, err := a.api.postChunk(ctx, fmt.Sprintf("%s/%d", uploadURL, ch.position), plain)
		if err != nil {
			return Entry{}, err
		}
		if len(resp) > 0 {
			completion = resp
		}
		done += int64(ch.size)
		if progress != nil {
			progress(done)
		}
	}
	if len(completion) == 0 {
		return Entry{}, EFAILED
	}
	sum, err := mac.Sum()
	if err != nil {
		return Entry{}, err
	}
	return a.putFile(ctx, parent, name, string(completion), joinFileKey(key, nonce, sum))
}

func (a *account) putFile(ctx context.Context, parent, name, completion string, comp []byte) (Entry, error) {
	key, _, _, err := splitFileKey(comp)
	if err != nil {
		return Entry{}, err
	}
	attr, err := encryptAttrs(key, map[string]any{"n": name})
	if err != nil {
		return Entry{}, err
	}
	encKey, err := a.encryptNodeKey(comp)
	if err != nil {
		return Entry{}, err
	}
	a.opMu.Lock()
	defer a.opMu.Unlock()
	cr, err := a.crFor(parent, [][]byte{comp})
	if err != nil {
		return Entry{}, err
	}
	cmd := cmdPut{Cmd: "p", T: parent, N: []putNode{{H: completion, T: int(KindFile), A: attr, K: encKey}}, Cr: cr}
	var res respPut
	if err := a.api.call(ctx, cmd, &res); err != nil {
		return Entry{}, err
	}
	return a.absorb(res.F, parent)
}
