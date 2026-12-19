package study

import (
	"encoding/json"
	"os"
	"sync"
)

// Replay generates paired network rows, always in seed order.
func Replay(path string, smoke bool) error {
	seed, count := First, Seeds
	if smoke {
		seed, count = 320000, 1
	}
	rows := make([]row, count)
	jobs := make(chan int)
	var group sync.WaitGroup
	for range min(count, 5) {
		group.Go(func() {
			for i := range jobs {
				rows[i] = network(seed + i)
			}
		})
	}
	for i := range rows {
		jobs <- i
	}
	close(jobs)
	group.Wait()
	data, err := json.Marshal(rows)
	if err != nil {
		return err
	}
	return os.WriteFile(path, append(data, '\n'), 0644)
}
