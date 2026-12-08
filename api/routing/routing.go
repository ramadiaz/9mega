package routing

type Strategy string

const (
	MostFree   Strategy = "most-free"
	FillFirst  Strategy = "fill-first"
	RoundRobin Strategy = "round-robin"
)

type Account struct {
	ID   string
	Free int64
}

func Valid(strategy string) bool {
	switch Strategy(strategy) {
	case MostFree, FillFirst, RoundRobin:
		return true
	}

	return false
}

func Pick(strategy Strategy, accounts []Account, size, reserve int64, excluded []string, lastIndex int) (string, bool) {
	need := max(size, 0) + max(reserve, 0)

	skip := make(map[string]bool, len(excluded))
	for _, id := range excluded {
		skip[id] = true
	}

	fits := func(account Account) bool {
		return !skip[account.ID] && account.Free >= need
	}

	switch strategy {
	case FillFirst:
		for _, account := range accounts {
			if fits(account) {
				return account.ID, true
			}
		}
	case RoundRobin:
		for offset := 1; offset <= len(accounts); offset++ {
			account := accounts[(lastIndex+offset+len(accounts))%len(accounts)]
			if fits(account) {
				return account.ID, true
			}
		}
	default:
		best := -1
		for index, account := range accounts {
			if fits(account) && (best < 0 || account.Free > accounts[best].Free) {
				best = index
			}
		}

		if best >= 0 {
			return accounts[best].ID, true
		}
	}

	return "", false
}

func IndexOf(accounts []Account, id string) int {
	for index, account := range accounts {
		if account.ID == id {
			return index
		}
	}

	return -1
}
