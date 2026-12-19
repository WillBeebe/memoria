package main

import (
	"context"
	"fmt"
	s "github.com/WillBeebe/memoria/speculate"
	"github.com/WillBeebe/memoria/speculate/study"
	"log"
	"os"
	"runtime"
)

func check(err error) {
	if err != nil {
		log.Fatal(err)
	}
}
func main() {
	runtime.GOMAXPROCS(min(5, runtime.GOMAXPROCS(0)))
	if len(os.Args) != 2 {
		log.Fatal("use train, forecast, near, score, follow or replicate")
	}
	check(os.MkdirAll("build/speculate", 0755))
	const memory = "build/speculate/memory.json"
	const forecasts = "build/speculate/forecasts.json"
	if os.Args[1] == "train" {
		b := study.Train()
		check(b.Save(memory))
		fmt.Printf("Recorded %d verified transitions\n", b.Total)
		return
	}
	b, id, err := s.LoadBank(memory)
	check(err)
	switch os.Args[1] {
	case "near":
		g, err := b.Graph(s.Shared)
		check(err)
		check(g.Prepare(id).Save("build/speculate/near.json"))
	case "replicate":
		check(study.Replicate(b, id, forecasts, "build/speculate/near.json", "build/speculate/replication.json"))
	case "follow":
		check(study.Follow(b, id, forecasts, "build/speculate/near.json", "build/speculate/follow.json"))
	case "score":
		check(study.Score(b, id, forecasts, "build/speculate/score.json"))
	case "forecast":
		count := 0
		batch, err := s.Forecast(context.Background(), b, id, study.Monitors(), func(i int) { count++ })
		check(err)
		check(batch.Save(forecasts))
		fmt.Printf("%d independent forecasts sealed with %d methods\n", count, len(batch.Methods))
	default:
		log.Fatal("unknown command")
	}
}
