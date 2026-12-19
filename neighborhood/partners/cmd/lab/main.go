// Command lab writes practice rooms or opens them for a separate drift study.
package main

import (
	"encoding/json"
	"log"
	"os"
	"runtime"

	n "github.com/WillBeebe/memoria/neighborhood"
	"github.com/WillBeebe/memoria/neighborhood/study"
)

func check(err error) {
	if err != nil {
		log.Fatal(err)
	}
}

const dir = "build/partners/"

func save(name string, x any) {
	b, e := json.Marshal(x)
	check(e)
	check(os.WriteFile(dir+name+".json", append(b, '\n'), 0644))
}
func main() {
	runtime.GOMAXPROCS(min(5, runtime.GOMAXPROCS(0)))
	check(os.MkdirAll(dir, 0755))
	if len(os.Args) != 2 {
		log.Fatal("expected train, score, retry, balance, challenge, invite or confirmation")
	}
	model, e := n.Load("neighborhood/results/room.json", "56bb98c89952caeb71c4b163e645f9be23fa56637c112d97018ded79e333ae76")
	check(e)
	switch os.Args[1] {
	case "train":
		save("history", study.TrainContacts(model, dir))
	case "score", "retry", "balance", "challenge", "invite", "confirmation":
		data, err := os.ReadFile(dir + "history.json")
		check(err)
		var h study.Histories
		check(json.Unmarshal(data, &h))
		if os.Args[1] == "invite" || os.Args[1] == "confirmation" {
			save(os.Args[1], study.Invitations(model, dir, h, os.Args[1] == "confirmation"))
			return
		}
		if os.Args[1] == "challenge" {
			save("challenge", study.Challenge(model, dir, h))
			return
		}
		if os.Args[1] == "balance" {
			save("balance", study.CompareBalance(model, dir, h))
			return
		}
		if os.Args[1] == "retry" {
			save("retry", study.RetryContacts(model, dir, h))
			return
		}
		save("score", study.ScoreContacts(model, dir, h))
	default:
		log.Fatal("expected train, score, retry, balance, challenge, invite or confirmation")
	}
}
