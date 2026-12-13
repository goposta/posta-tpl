// SPDX-License-Identifier: Apache-2.0

package postatpl_test

import (
	"context"
	"embed"
	"errors"
	"io/fs"
	"log"
	"os"

	postatpl "github.com/goposta/posta-tpl"
)

func Example() {
	proj, err := postatpl.LoadProject("templates")
	if err != nil {
		log.Fatal(err)
	}
	client := postatpl.NewClient(postatpl.Profile{
		URL:    "https://posta.example.com",
		APIKey: os.Getenv("POSTA_API_KEY"),
	})
	ctx := context.Background()
	plan, err := client.Plan(ctx, proj, postatpl.PlanOptions{})
	if err != nil {
		log.Fatal(err)
	}
	plan.Print(os.Stdout)
	if plan.Changes() > 0 {
		if err := client.Push(ctx, plan, postatpl.PushOptions{Output: os.Stdout}); err != nil {
			log.Fatal(err)
		}
	}
}

func ExampleConfig_Profile() {
	cfg, err := postatpl.LoadConfig("templates")
	if err != nil {
		log.Fatal(err)
	}
	profile, err := cfg.Profile("production")
	if err != nil {
		log.Fatal(err)
	}
	client := postatpl.NewClient(profile, postatpl.WithUserAgent("my-app/1.0"))
	if err := client.Pull(context.Background(), "templates", postatpl.PullOptions{}); err != nil {
		log.Fatal(err)
	}
}

//go:embed examples
var examplesFS embed.FS

func ExampleClient_Sync() {
	sub, err := fs.Sub(examplesFS, "examples")
	if err != nil {
		log.Fatal(err)
	}
	proj, err := postatpl.LoadProjectFS(sub)
	if err != nil {
		log.Fatal(err)
	}
	client := postatpl.NewClient(postatpl.Profile{
		URL:    "https://posta.example.com",
		APIKey: os.Getenv("POSTA_API_KEY"),
	})
	if _, err := client.Sync(context.Background(), proj, postatpl.SyncOptions{Output: os.Stderr}); err != nil {
		if errors.Is(err, postatpl.ErrBlocked) {
			log.Print(err)
			return
		}
		log.Fatal(err)
	}
}
