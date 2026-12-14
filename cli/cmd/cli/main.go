package main

import (
	"context"
	"fmt"
	"os"

	"github.com/urfave/cli/v3"
)

func main() {
	cmd := &cli.Command{
		Name:  "parcel",
		Usage: "Command-line client for Parcel",
		Commands: []*cli.Command{
			{Name: "+init", Usage: "Add a Parcel server to your global config", Action: initServer},
			{Name: "init", Usage: "Link the current directory to a Parcel app", Action: initRepo},
		},
	}
	if err := cmd.Run(context.Background(), os.Args); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
