package main

import (
	"flag"
	"github.com/WillBeebe/memoria/pulse/study"
	"log"
)

func main() {
	output := flag.String("out", "build/pulse.json", "network rows")
	smoke := flag.Bool("smoke", false, "one development seed")
	score := flag.String("score", "", "aggregate existing rows into this file")
	flag.Parse()
	if *score != "" {
		if err := study.Score(*output, *score); err != nil {
			log.Fatal(err)
		}
		return
	}
	if err := study.Replay(*output, *smoke); err != nil {
		log.Fatal(err)
	}
}
