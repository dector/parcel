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
			{Name: "link", Usage: "Link the current directory to a Parcel app and save its upload token", Action: linkRepo},
			{
				Name:      "upload",
				Usage:     "Upload an APK to the linked app",
				ArgsUsage: "APK",
				Flags: []cli.Flag{
					&cli.StringFlag{Name: "server", Usage: "Server name for a link that does not specify one"},
					&cli.BoolFlag{Name: "init-package-id", Usage: "Register the APK's package ID on first upload (requires a token scoped to this app)"},
					&cli.StringFlag{Name: "notes", Usage: "Attach release notes to the build"},
					&cli.BoolFlag{Name: "include-git", Usage: "Attach the current Git commit and working tree status"},
				},
				Action: uploadAPK,
			},
		},
	}
	if err := cmd.Run(context.Background(), os.Args); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
