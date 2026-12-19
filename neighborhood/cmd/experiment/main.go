package main

import (
	"encoding/json"
	"fmt"
	n "github.com/WillBeebe/memoria/neighborhood"
	"github.com/WillBeebe/memoria/neighborhood/study"
	"log"
	"os"
	"runtime"
)

const dir = "build/neighborhood/"

func check(e error) {
	if e != nil {
		log.Fatal(e)
	}
}
func save(name string, v any) {
	data, err := json.MarshalIndent(v, "", "  ")
	check(err)
	check(os.WriteFile(dir+name+".json", append(data, '\n'), 0644))
}
func main() {
	runtime.GOMAXPROCS(min(5, runtime.GOMAXPROCS(0)))
	check(os.MkdirAll(dir, 0755))
	if len(os.Args) != 2 {
		log.Fatal("expected train, score or peers")
	}
	switch os.Args[1] {
	case "train":
		c := study.Train(dir + "room.json")
		fmt.Printf("%+v\n", c)
		save("calibration", c)
	case "score", "peers":
		data, err := os.ReadFile(dir + "calibration.json")
		check(err)
		var c study.Calibration
		check(json.Unmarshal(data, &c))
		m, err := n.Load(dir+"room.json", c.Digest)
		check(err)
		if os.Args[1] == "peers" {
			save("peers", study.Peers(m))
			return
		}
		save("score", study.Score(m, c))
	default:
		log.Fatal("unknown command")
	}
}
