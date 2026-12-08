package routing_test

import (
	"testing"

	"app/routing"
)

var accounts = []routing.Account{
	{ID: "a", Free: 100},
	{ID: "b", Free: 500},
	{ID: "c", Free: 300},
	{ID: "d", Free: 500},
}

func pick(t *testing.T, strategy routing.Strategy, size, reserve int64, excluded []string, last int) (string, bool) {
	t.Helper()

	return routing.Pick(strategy, accounts, size, reserve, excluded, last)
}

func TestMostFreePicksTheEmptiestAccount(t *testing.T) {
	if id, ok := pick(t, routing.MostFree, 10, 0, nil, -1); !ok || id != "b" {
		t.Fatalf("got %q %v, want b (first of the tie)", id, ok)
	}

	if id, ok := pick(t, routing.MostFree, 10, 0, []string{"b", "d"}, -1); !ok || id != "c" {
		t.Fatalf("got %q %v, want c", id, ok)
	}
}

func TestFillFirstPicksTheFirstThatFits(t *testing.T) {
	if id, ok := pick(t, routing.FillFirst, 50, 0, nil, -1); !ok || id != "a" {
		t.Fatalf("got %q %v, want a", id, ok)
	}

	if id, ok := pick(t, routing.FillFirst, 150, 0, nil, -1); !ok || id != "b" {
		t.Fatalf("got %q %v, want b", id, ok)
	}

	if id, ok := pick(t, routing.FillFirst, 50, 60, nil, -1); !ok || id != "b" {
		t.Fatalf("reserve must count: got %q %v, want b", id, ok)
	}
}

func TestRoundRobinContinuesAfterTheLastUsedAccount(t *testing.T) {
	want := []string{"a", "b", "c", "d", "a"}
	last := -1

	for step, id := range want {
		got, ok := pick(t, routing.RoundRobin, 10, 0, nil, last)
		if !ok || got != id {
			t.Fatalf("step %d: got %q %v, want %q", step, got, ok, id)
		}

		last = routing.IndexOf(accounts, got)
	}
}

func TestRoundRobinSkipsAccountsThatDoNotFit(t *testing.T) {
	if id, ok := pick(t, routing.RoundRobin, 200, 0, []string{"c"}, 1); !ok || id != "d" {
		t.Fatalf("got %q %v, want d", id, ok)
	}

	if id, ok := pick(t, routing.RoundRobin, 200, 0, []string{"c"}, 3); !ok || id != "b" {
		t.Fatalf("got %q %v, want b (wrap around)", id, ok)
	}
}

func TestRoundRobinToleratesStaleIndexes(t *testing.T) {
	if _, ok := pick(t, routing.RoundRobin, 10, 0, nil, 99); !ok {
		t.Fatal("a stale index must still find an account")
	}

	if _, ok := pick(t, routing.RoundRobin, 10, 0, nil, -9); !ok {
		t.Fatal("a very negative index must still find an account")
	}
}

func TestNothingFits(t *testing.T) {
	for _, strategy := range []routing.Strategy{routing.MostFree, routing.FillFirst, routing.RoundRobin} {
		if id, ok := pick(t, strategy, 501, 0, nil, -1); ok {
			t.Errorf("%s: size too big, got %q", strategy, id)
		}

		if id, ok := pick(t, strategy, 450, 100, nil, -1); ok {
			t.Errorf("%s: reserve makes it too big, got %q", strategy, id)
		}

		if id, ok := pick(t, strategy, 1, 0, []string{"a", "b", "c", "d"}, 0); ok {
			t.Errorf("%s: everything excluded, got %q", strategy, id)
		}

		if id, ok := routing.Pick(strategy, nil, 1, 0, nil, -1); ok {
			t.Errorf("%s: no accounts, got %q", strategy, id)
		}
	}
}

func TestExactFitIsAccepted(t *testing.T) {
	if id, ok := pick(t, routing.MostFree, 400, 100, nil, -1); !ok || id != "b" {
		t.Fatalf("got %q %v, want b", id, ok)
	}
}

func TestZeroByteFilesFitAnywhere(t *testing.T) {
	if id, ok := pick(t, routing.FillFirst, 0, 0, nil, -1); !ok || id != "a" {
		t.Fatalf("got %q %v, want a", id, ok)
	}
}

func TestValid(t *testing.T) {
	for strategy, want := range map[string]bool{"most-free": true, "fill-first": true, "round-robin": true, "random": false, "": false} {
		if routing.Valid(strategy) != want {
			t.Errorf("Valid(%q) != %v", strategy, want)
		}
	}
}
