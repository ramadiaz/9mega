package events_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"app/services"
	"app/tests"
	"app/transfer"
)

func TestEventsRequireSession(t *testing.T) {
	tests.New(t).GetJSON("/api/events").AssertUnauthorized()
}

func TestEventsStream(t *testing.T) {
	client := signedIn(t)
	manager := services.From(client.Context()).Transfers

	old := manager.Start(context.Background(), transfer.Spec{Operation: "upload", Title: "lama.txt"})
	old.Finish(nil)

	stream := client.WithContext(func(ctx context.Context) context.Context {
		ctx, cancel := context.WithTimeout(ctx, 1500*time.Millisecond)
		go func() {
			<-ctx.Done()
			cancel()
		}()

		return ctx
	})

	go func() {
		for manager.Watchers() == 0 {
			time.Sleep(5 * time.Millisecond)
		}

		time.Sleep(50 * time.Millisecond)

		handle := manager.Start(context.Background(), transfer.Spec{Operation: "copy", Title: "baru.txt"})
		manager.PublishTree("acc-1")
		handle.Finish(nil)
	}()

	res := stream.Get("/api/events").AssertOK()

	if !strings.HasPrefix(res.Header.Get("Content-Type"), "text/event-stream") {
		t.Fatalf("content type = %q", res.Header.Get("Content-Type"))
	}

	if res.Header.Get("Content-Encoding") == "gzip" || res.Header.Get("Cache-Control") != "no-cache" {
		t.Fatalf("headers = %v", res.Header)
	}

	body := res.Body

	for _, want := range []string{"event: job", `"title":"lama.txt"`, `"title":"baru.txt"`, "event: tree", `{"accountId":"acc-1"}`, `"status":"done"`} {
		if !strings.Contains(body, want) {
			t.Fatalf("missing %q in:\n%s", want, body)
		}
	}

	if strings.Index(body, "lama.txt") > strings.Index(body, "baru.txt") {
		t.Fatal("snapshot must come first")
	}

	deadline := time.Now().Add(3 * time.Second)
	for manager.Watchers() != 0 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}

	if manager.Watchers() != 0 {
		t.Fatalf("watchers leaked: %d", manager.Watchers())
	}
}
