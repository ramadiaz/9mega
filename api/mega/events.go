package mega

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
)

func (a *account) startEvents() {
	ctx, cancel := context.WithCancel(context.Background())
	a.cancel = cancel
	a.done = make(chan struct{})
	go func() {
		defer close(a.done)
		a.pollEvents(ctx)
	}()
}

func (a *account) pollEvents(ctx context.Context) {
	wait := a.api.backoff
	failed := false
	for ctx.Err() == nil {
		if failed {
			if err := sleepCtx(ctx, wait); err != nil {
				return
			}
			wait *= 2
			if wait > maxBackoff {
				wait = maxBackoff
			}
		} else {
			wait = a.api.backoff
		}
		changed, err := a.pollOnce(ctx)
		failed = err != nil
		if err != nil && ctx.Err() == nil {
			a.api.logf("mega: event poll: %v", err)
			if err == ESID {
				return
			}
		}
		if changed {
			a.notify()
		}
	}
}

func (a *account) pollOnce(ctx context.Context) (bool, error) {
	target := fmt.Sprintf("%s/sc?sn=%s&sid=%s", a.api.base, url.QueryEscape(a.sn), url.QueryEscape(a.api.session()))
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, target, nil)
	if err != nil {
		return false, err
	}
	resp, err := a.api.http.Do(req)
	if err != nil {
		return false, err
	}
	data, err := io.ReadAll(resp.Body)
	resp.Body.Close()
	if err != nil {
		return false, err
	}
	if resp.StatusCode != http.StatusOK {
		return false, fmt.Errorf("mega: event status %d", resp.StatusCode)
	}
	return a.applyBatch(ctx, data)
}

func (a *account) applyBatch(ctx context.Context, data []byte) (bool, error) {
	if err := responseError(data); err != nil {
		return false, err
	}
	var sc scResponse
	if err := json.Unmarshal(data, &sc); err != nil {
		return false, EBADRESP
	}
	if sc.W != "" {
		if err := a.waitURL(ctx, sc.W); err != nil {
			return false, err
		}
		return false, nil
	}
	if sc.Sn != "" {
		a.sn = sc.Sn
	}
	changed := false
	for _, raw := range sc.A {
		var ev scEvent
		if err := json.Unmarshal(raw, &ev); err != nil {
			continue
		}
		if a.tree.applyEvent(ev) {
			changed = true
		}
	}
	return changed, nil
}

func (a *account) waitURL(ctx context.Context, target string) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return err
	}
	resp, err := a.api.http.Do(req)
	if err != nil {
		return err
	}
	_, _ = io.Copy(io.Discard, resp.Body)
	return resp.Body.Close()
}
