package mega

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

const (
	defaultBase    = "https://g.api.mega.co.nz"
	defaultTimeout = 60 * time.Second
	maxBackoff     = 5 * time.Second
)

type apiClient struct {
	base    string
	http    *http.Client
	retries int
	backoff time.Duration
	timeout time.Duration
	workers int
	https   bool
	logf    func(format string, args ...any)
	seq     atomic.Int64
	mu      sync.RWMutex
	sid     string
}

func (c *apiClient) session() string {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.sid
}

func (c *apiClient) setSession(sid string) {
	c.mu.Lock()
	c.sid = sid
	c.mu.Unlock()
}

func sleepCtx(ctx context.Context, d time.Duration) error {
	if d <= 0 {
		return ctx.Err()
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

func (c *apiClient) sslFlag() int {
	if c.https {
		return 2
	}
	return 0
}

func (c *apiClient) forceScheme(u string) string {
	if c.https && strings.HasPrefix(u, "http://") {
		return "https://" + strings.TrimPrefix(u, "http://")
	}
	return u
}

func responseError(data []byte) error {
	data = bytes.TrimSpace(data)
	if len(data) == 0 {
		return EBADRESP
	}
	switch data[0] {
	case '-':
		n, err := strconv.Atoi(string(data))
		if err != nil {
			return EBADRESP
		}
		return parseError(ErrorCode(n))
	case '[':
		var items []json.RawMessage
		if err := json.Unmarshal(data, &items); err != nil {
			return EBADRESP
		}
		if len(items) == 0 {
			return nil
		}
		var n int
		if err := json.Unmarshal(items[0], &n); err == nil && n < 0 {
			return parseError(ErrorCode(n))
		}
		return nil
	case '{':
		return nil
	}
	if _, err := strconv.Atoi(string(data)); err == nil {
		return nil
	}
	return EBADRESP
}

type httpResult struct {
	status int
	header http.Header
	body   []byte
}

func (c *apiClient) send(ctx context.Context, target string, body []byte, header http.Header) (httpResult, error) {
	ctx, cancel := context.WithTimeout(ctx, c.timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, target, bytes.NewReader(body))
	if err != nil {
		return httpResult{}, err
	}
	req.Header.Set("Content-Type", "application/json")
	for k, v := range header {
		req.Header[k] = v
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return httpResult{}, err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return httpResult{}, err
	}
	return httpResult{status: resp.StatusCode, header: resp.Header, body: data}, nil
}

func (c *apiClient) post(ctx context.Context, body []byte) ([]byte, error) {
	target := fmt.Sprintf("%s/cs?id=%d", c.base, c.seq.Add(1))
	if sid := c.session(); sid != "" {
		target += "&sid=" + url.QueryEscape(sid)
	}
	header := http.Header{}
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
		res, err := c.send(ctx, target, body, header)
		for challenge := 0; err == nil && res.status == http.StatusPaymentRequired && challenge < 3; challenge++ {
			easiness, token, ok := parseHashcash(res.header.Get("X-Hashcash"))
			if !ok {
				break
			}
			cash, solveErr := solveHashcash(ctx, token, easiness, c.workers)
			if solveErr != nil {
				return nil, solveErr
			}
			header.Set("X-Hashcash", fmt.Sprintf("1:%s:%s", token, cash))
			res, err = c.send(ctx, target, body, header)
		}
		if err != nil {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			last = err
			continue
		}
		if res.status != http.StatusOK {
			last = fmt.Errorf("mega: http status %d", res.status)
			continue
		}
		if err := responseError(res.body); err != nil {
			if errors.Is(err, EAGAIN) {
				last = err
				continue
			}
			return nil, err
		}
		return res.body, nil
	}
	if last == nil {
		last = EINTERNAL
	}
	return nil, last
}

func (c *apiClient) call(ctx context.Context, cmd any, out any) error {
	body, err := json.Marshal([]any{cmd})
	if err != nil {
		return err
	}
	data, err := c.post(ctx, body)
	if err != nil {
		return err
	}
	if out == nil {
		return nil
	}
	var items []json.RawMessage
	if err := json.Unmarshal(data, &items); err != nil || len(items) == 0 {
		return EBADRESP
	}
	if err := json.Unmarshal(items[0], out); err != nil {
		return fmt.Errorf("%w: %v", EBADRESP, err)
	}
	return nil
}
