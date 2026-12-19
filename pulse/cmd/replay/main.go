package main

import (
	"flag"
	"github.com/WillBeebe/memoria/pulse/study"
	"log"
)

func main() {
	output := flag.String("out", "build/pulse.json", "network rows")
	smoke := flag.Bool("smoke", false, "one development seed")
	flag.Parse()
	if err := study.Replay(*output, *smoke); err != nil {
		log.Fatal(err)
	}
}
