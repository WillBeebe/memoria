package main

import (
	"context"
	"flag"
	"fmt"
	"os"

	"github.com/WillBeebe/memoria/precision"
)

func main() {
	folder := flag.String("folder", "", "local MLX model folder (for mlx8)")
	endpoint := flag.String("endpoint", os.Getenv("MEMORIA_INFERENCE_URL"), "OpenAI-compatible chat completions endpoint")
	apiKey := flag.String("api-key", os.Getenv("MEMORIA_API_KEY"), "optional bearer token")
	device := flag.String("device", "go-runner", "device label recorded in output metadata")
	flag.Parse()
	args := flag.Args()
	if len(args) != 3 {
		fmt.Fprintln(os.Stderr, "usage: run [--folder dir] [--endpoint url] <mlx8|8B|14B> <jobs.json> <output.jsonl>")
		os.Exit(2)
	}
	model, jobsPath, outPath := args[0], args[1], args[2]
	if *endpoint == "" {
		fmt.Fprintln(os.Stderr, "precision run: -endpoint or MEMORIA_INFERENCE_URL is required")
		os.Exit(2)
	}
	modelID := "Qwen/Qwen3-" + model
	cfg := precision.RunConfig{
		Model:    model,
		JobsPath: jobsPath,
		OutPath:  outPath,
		Folder:   *folder,
		Device:   *device,
		Forward:  precision.HTTPForward(nil, *endpoint, *apiKey, modelID),
		Log:      os.Stdout,
	}
	if err := precision.RunJobs(context.Background(), cfg); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
