package mega

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"strconv"
	"strings"
	"sync"
)

const (
	hashcashSlots    = 262144
	hashcashSlotSize = 48
)

func parseHashcash(header string) (easiness int, token string, ok bool) {
	parts := strings.Split(header, ":")
	if len(parts) != 4 {
		return 0, "", false
	}
	if v, err := strconv.Atoi(parts[0]); err != nil || v != 1 {
		return 0, "", false
	}
	e, err := strconv.Atoi(parts[1])
	if err != nil || e < 0 || e > 255 {
		return 0, "", false
	}
	if parts[3] == "" {
		return 0, "", false
	}
	return e, parts[3], true
}

func hashcashThreshold(easiness int) uint32 {
	base := uint64(((easiness & 63) << 1) + 1)
	shift := uint((easiness>>6)*7 + 3)
	return uint32(base << shift)
}

func solveHashcash(ctx context.Context, token string, easiness, workers int) (string, error) {
	tokenBytes, err := b64dec(token)
	if err != nil {
		return "", err
	}
	if len(tokenBytes) == 0 || len(tokenBytes) > hashcashSlotSize {
		return "", errors.New("mega: invalid hashcash token")
	}
	if workers < 1 {
		workers = 1
	}
	threshold := hashcashThreshold(easiness)
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	results := make(chan string, workers)
	var wg sync.WaitGroup
	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func(start uint32) {
			defer wg.Done()
			buf := make([]byte, 4+hashcashSlots*hashcashSlotSize)
			for i := 0; i < hashcashSlots; i++ {
				copy(buf[4+i*hashcashSlotSize:], tokenBytes)
			}
			counter := start
			for {
				if ctx.Err() != nil {
					return
				}
				binary.LittleEndian.PutUint32(buf[:4], counter)
				sum := sha256.Sum256(buf)
				if binary.BigEndian.Uint32(sum[:4]) <= threshold {
					results <- b64enc(buf[:4])
					return
				}
				next := counter + uint32(workers)
				if next < counter {
					return
				}
				counter = next
			}
		}(uint32(w))
	}
	done := make(chan struct{})
	go func() {
		wg.Wait()
		close(done)
	}()
	select {
	case r := <-results:
		cancel()
		<-done
		return r, nil
	case <-done:
		select {
		case r := <-results:
			return r, nil
		default:
		}
		if err := ctx.Err(); err != nil {
			return "", err
		}
		return "", errors.New("mega: hashcash space exhausted")
	case <-ctx.Done():
		<-done
		select {
		case r := <-results:
			return r, nil
		default:
		}
		return "", ctx.Err()
	}
}
