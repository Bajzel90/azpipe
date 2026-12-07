package main

import (
	"fmt"
	"os"

	"azpipe/internal/cli"
	"azpipe/internal/tui"
)

func main() {
	args := os.Args[1:]
	if len(args) == 0 || args[0] == "--help" || args[0] == "-h" {
		fmt.Println("azpipe PIPELINE_ID [options] | status|watch|steps|logs|follow RUN_ID | tui [--org NAME] [--project NAME]")
		return
	}
	var err error
	if args[0] == "tui" {
		org, project := "", ""
		for i := 1; i < len(args); i++ {
			if i+1 >= len(args) {
				err = fmt.Errorf("missing value for %s", args[i])
				break
			}
			switch args[i] {
			case "--org":
				org = args[i+1]
			case "--project":
				project = args[i+1]
			default:
				err = fmt.Errorf("unknown TUI option: %s", args[i])
			}
			i++
		}
		if err == nil {
			err = tui.Run(org, project)
		}
	} else {
		err = cli.Run(args)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "Error:", err)
		os.Exit(1)
	}
}
