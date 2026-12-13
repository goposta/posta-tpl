// SPDX-License-Identifier: Apache-2.0

// Command posta-tpl keeps Posta email templates in a folder and syncs them with a Posta workspace.
package main

import (
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
)

var version = "dev"

const usage = `posta-tpl keeps Posta email templates in a folder and syncs them with a workspace.

Usage:
  posta-tpl <command> [flags] [template...]

Commands:
  init       create posta.yaml
  validate   check the folder without contacting the server
  plan       show what push would change
  push       create or update templates on the server
  pull       write server templates into the folder
  version    print the version

Common flags:
  -C, --dir DIR        template folder (default ".")
  -p, --profile NAME   profile from posta.yaml (or POSTA_PROFILE)

Environment:
  POSTA_API_KEY        API key (or the variable named by the profile's api_key_env)
  POSTA_URL            server URL, overrides the profile
  POSTA_WORKSPACE_ID   workspace ID, overrides the profile

Run "posta-tpl <command> -h" for a command's flags.
`

type common struct {
	dir     string
	profile string
}

func main() {
	if err := run(os.Args[1:]); err != nil {
		var ec exitCode
		if errors.As(err, &ec) {
			os.Exit(int(ec))
		}
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}

type exitCode int

func (e exitCode) Error() string { return fmt.Sprintf("exit %d", int(e)) }

func run(args []string) error {
	if len(args) == 0 || args[0] == "-h" || args[0] == "--help" || args[0] == "help" {
		fmt.Print(usage)
		return nil
	}
	cmd, args := args[0], args[1:]
	fs := flag.NewFlagSet(cmd, flag.ContinueOnError)
	var c common
	fs.StringVar(&c.dir, "C", ".", "template folder")
	fs.StringVar(&c.dir, "dir", ".", "template folder")
	fs.StringVar(&c.profile, "p", "", "profile from posta.yaml")
	fs.StringVar(&c.profile, "profile", "", "profile from posta.yaml")

	switch cmd {
	case "version":
		fmt.Println("posta-tpl", version)
		return nil
	case "init":
		url := fs.String("url", "http://localhost:9000", "Posta server URL")
		workspace := fs.String("workspace", "", "workspace ID")
		if _, err := parse(fs, args); err != nil {
			return err
		}
		return initProject(c.dir, *url, *workspace)
	case "validate":
		if _, err := parse(fs, args); err != nil {
			return err
		}
		proj, err := loadProject(c.dir)
		if err != nil {
			return err
		}
		fmt.Printf("ok: %d template(s), %d stylesheet(s)\n", len(proj.Templates), len(proj.StyleSheets))
		return nil
	case "plan", "push":
		force := fs.Bool("force", false, "update templates last edited with the visual builder")
		exit := fs.Bool("exit-code", false, "plan: exit 2 when there are changes")
		draft := fs.Bool("draft", false, "push: create new versions without activating them")
		names, err := parse(fs, args)
		if err != nil {
			return err
		}
		proj, err := loadProject(c.dir)
		if err != nil {
			return err
		}
		api, err := connect(c)
		if err != nil {
			return err
		}
		plan, err := buildPlan(api, proj, planOptions{Names: names, Force: *force, Draft: *draft})
		if err != nil {
			return err
		}
		printPlan(os.Stdout, plan)
		if cmd == "plan" {
			if *exit && (plan.Changes() > 0 || plan.Blocked() > 0) {
				return exitCode(2)
			}
			return nil
		}
		if plan.Changes() > 0 {
			fmt.Println()
			if err := applyPlan(os.Stdout, api, plan, pushOptions{Draft: *draft}); err != nil {
				return err
			}
		}
		if plan.Blocked() > 0 {
			return fmt.Errorf("%d template(s) blocked; see above", plan.Blocked())
		}
		return nil
	case "pull":
		force := fs.Bool("force", false, "overwrite local folders that differ from the server")
		names, err := parse(fs, args)
		if err != nil {
			return err
		}
		api, err := connect(c)
		if err != nil {
			return err
		}
		if err := os.MkdirAll(c.dir, 0o755); err != nil {
			return err
		}
		return pull(os.Stdout, api, c.dir, pullOptions{Names: names, Force: *force})
	default:
		return fmt.Errorf("unknown command %q; run posta-tpl --help", cmd)
	}
}

// parse accepts flags after positional arguments too, as in "push welcome --draft".
func parse(fs *flag.FlagSet, args []string) ([]string, error) {
	var positional []string
	for {
		if err := fs.Parse(args); err != nil {
			if errors.Is(err, flag.ErrHelp) {
				return nil, exitCode(0)
			}
			return nil, exitCode(2)
		}
		args = fs.Args()
		if len(args) == 0 {
			return positional, nil
		}
		positional = append(positional, args[0])
		args = args[1:]
	}
}

func connect(c common) (*API, error) {
	cfg, err := loadConfig(c.dir)
	if err != nil {
		return nil, err
	}
	p, err := resolveProfile(cfg, c.profile)
	if err != nil {
		return nil, err
	}
	return NewAPI(p, "posta-tpl/"+version), nil
}

func initProject(dir, url, workspace string) error {
	cfgPath := filepath.Join(dir, configFile)
	if _, err := os.Stat(cfgPath); err == nil {
		return fmt.Errorf("%s already exists", cfgPath)
	}
	ws := ""
	if workspace != "" {
		ws = fmt.Sprintf("    workspace: %q\n", workspace)
	}
	cfg := fmt.Sprintf(`default_profile: default
profiles:
  default:
    url: %s
%s    api_key_env: POSTA_API_KEY
`, url, ws)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(cfgPath, []byte(cfg), 0o644); err != nil {
		return err
	}
	fmt.Printf("created %s\nnext: export POSTA_API_KEY=..., then posta-tpl pull to fetch the workspace's templates\n", cfgPath)
	return nil
}
