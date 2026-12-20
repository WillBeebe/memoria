// Command rollout runs or replays greedy constrained state rollouts for memoria/compose.
package main

import (
	"fmt"
	"os"

	"github.com/WillBeebe/memoria/compose"
)

func main() {
	var runFlag, replayFlag, arrowsFlag bool
	for _, arg := range os.Args[1:] {
		switch arg {
		case "--run":
			runFlag = true
		case "--replay":
			replayFlag = true
		case "--arrows":
			arrowsFlag = true
		default:
			fmt.Fprintln(os.Stderr, "choose --run or --replay")
			os.Exit(2)
		}
	}
	if runFlag == replayFlag {
		fmt.Fprintln(os.Stderr, "choose --run or --replay")
		os.Exit(2)
	}
	if err := compose.RunRollout(".", runFlag, arrowsFlag); err != nil {
		fmt.Fprintf(os.Stderr, "compose rollout: %v\n", err)
		os.Exit(1)
	}
}
