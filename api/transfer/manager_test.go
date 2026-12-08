package transfer_test

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"app/transfer"
)

func TestStartFinishLifecycle(t *testing.T) {
	manager := transfer.NewManager()
	handle := manager.Start(context.Background(), transfer.Spec{Operation: "upload", Title: "a.txt", BytesTotal: 10})

	handle.SetTotals(20, 2)
	handle.AddBytes(5)
	handle.ItemDone()

	job := manager.List()[0]
	if job.Status != "running" || job.BytesDone != 5 || job.BytesTotal != 20 || job.ItemsDone != 1 || job.ItemsTotal != 2 || job.FinishedAt != nil {
		t.Fatalf("running job = %+v", job)
	}

	handle.Finish(nil)

	job = manager.List()[0]
	if job.Status != "done" || job.FinishedAt == nil || job.Message != nil || job.BytesDone != 20 {
		t.Fatalf("done job = %+v", job)
	}

	handle.Finish(errors.New("late"))

	if manager.List()[0].Status != "done" {
		t.Fatal("finished job changed")
	}

	if handle.Context().Err() == nil {
		t.Fatal("context not released after finish")
	}
}

func TestFinishOutcomes(t *testing.T) {
	manager := transfer.NewManager()

	cancelled := manager.Start(context.Background(), transfer.Spec{Operation: "copy"})
	cancelled.Finish(context.Canceled)

	failed := manager.Start(context.Background(), transfer.Spec{Operation: "copy"})
	failed.Finish(errors.New("secret internal detail"))

	jobs := manager.List()

	if jobs[1].Status != "cancelled" {
		t.Fatalf("cancelled = %+v", jobs[1])
	}

	if jobs[0].Status != "error" || jobs[0].Message == nil || *jobs[0].Message == "" {
		t.Fatalf("failed = %+v", jobs[0])
	}

	if *jobs[0].Message == "secret internal detail" {
		t.Fatal("internal error leaked")
	}
}

func TestCancelAndClear(t *testing.T) {
	manager := transfer.NewManager()
	running := manager.Start(context.Background(), transfer.Spec{Operation: "move"})
	finished := manager.Start(context.Background(), transfer.Spec{Operation: "move"})
	finished.Finish(nil)

	if manager.Cancel("missing") {
		t.Fatal("cancel of unknown id succeeded")
	}

	if !manager.Cancel(running.ID()) {
		t.Fatal("cancel failed")
	}

	if running.Context().Err() == nil {
		t.Fatal("context not cancelled")
	}

	if got := manager.List()[1].Status; got != "cancelled" {
		t.Fatalf("status = %s", got)
	}

	live := manager.Start(context.Background(), transfer.Spec{Operation: "move"})

	manager.Clear()

	jobs := manager.List()
	if len(jobs) != 1 || jobs[0].ID != live.ID() {
		t.Fatalf("after clear = %+v", jobs)
	}
}

func TestOrderAndLimit(t *testing.T) {
	manager := transfer.NewManager()

	var ids []string

	for index := 0; index < 130; index++ {
		handle := manager.Start(context.Background(), transfer.Spec{Operation: "upload", Title: fmt.Sprint(index)})
		handle.Finish(nil)

		ids = append(ids, handle.ID())
	}

	jobs := manager.List()
	if len(jobs) != 100 {
		t.Fatalf("len = %d", len(jobs))
	}

	if jobs[0].ID != ids[129] || jobs[99].ID != ids[30] {
		t.Fatalf("order wrong: %s %s", jobs[0].Title, jobs[99].Title)
	}
}

func TestSubscribe(t *testing.T) {
	manager := transfer.NewManager()
	events, stop := manager.Subscribe()

	handle := manager.Start(context.Background(), transfer.Spec{Operation: "upload"})
	handle.Finish(nil)

	first := <-events
	last := <-events

	if first.Status != "running" || last.Status != "done" {
		t.Fatalf("events = %+v, %+v", first, last)
	}

	stop()
	stop()

	manager.Start(context.Background(), transfer.Spec{Operation: "upload"})

	if manager.Watchers() != 0 {
		t.Fatal("subscriber leaked")
	}
}

func TestSlowSubscriberDoesNotBlock(t *testing.T) {
	manager := transfer.NewManager()
	_, stop := manager.Subscribe()
	defer stop()

	done := make(chan struct{})

	go func() {
		handle := manager.Start(context.Background(), transfer.Spec{Operation: "upload"})

		for index := 0; index < 500; index++ {
			handle.SetTotals(int64(index), index)
		}

		handle.Finish(nil)
		close(done)
	}()

	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("manager blocked on slow subscriber")
	}
}
