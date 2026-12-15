package main

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"

	"github.com/dector/kdly"
	"github.com/urfave/cli/v3"
	"golang.org/x/term"
)

func initServer(ctx context.Context, cmd *cli.Command) error {
	if cmd.Args().Present() {
		return errors.New("usage: parcel +init")
	}
	path, doc, servers, err := readManifest()
	if err != nil {
		return err
	}
	p := newPrompts()
	rawURL, err := p.ask("Server URL: ")
	if err != nil {
		return err
	}
	base, err := serverURL(rawURL)
	if err != nil {
		return err
	}
	name, err := p.ask("Server name [default]: ")
	if err != nil {
		return err
	}
	if name == "" {
		name = "default"
	}
	var existing *kdly.Node
	for _, server := range servers {
		if server.name == name {
			ok, err := p.confirm(fmt.Sprintf("Replace server %q?", name))
			if err != nil || !ok {
				return err
			}
			existing = &doc.Nodes[server.nodeIndex]
			break
		}
	}
	var health struct {
		Status string `json:"status"`
	}
	if err := fetchJSON(ctx, base, "health", "", &health); err != nil {
		return fmt.Errorf("server health check: %w", err)
	}
	if health.Status != "ok" {
		return errors.New("server health check: expected status ok")
	}
	properties := []kdly.Property{stringProperty("name", name), stringProperty("url", base.String())}
	if existing != nil {
		existing.Properties = properties
	} else {
		doc.Nodes = append(doc.Nodes, kdly.Node{Name: "server", Properties: properties})
	}
	if err := saveManifest(path, doc); err != nil {
		return err
	}
	fmt.Printf("Saved server %q in %s\n", name, path)
	return nil
}

func initRepo(ctx context.Context, cmd *cli.Command) error {
	if cmd.Args().Present() {
		return errors.New("usage: parcel init")
	}
	if _, err := os.Lstat(repoConfigPath); err == nil {
		return fmt.Errorf("%s already exists; it was not changed", repoConfigPath)
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	_, _, servers, err := readManifest()
	if err != nil {
		return err
	}
	if len(servers) == 0 {
		return errors.New("no servers configured; run parcel +init first")
	}
	fd := int(os.Stdin.Fd())
	if !term.IsTerminal(fd) {
		return errors.New("parcel init requires a terminal for the upload token prompt")
	}
	p := newPrompts()
	server := servers[0]
	if len(servers) > 1 {
		for i, candidate := range servers {
			fmt.Fprintf(os.Stderr, "%d. %q (%q)\n", i+1, candidate.name, candidate.url)
		}
		index, err := p.choose("Choose server", len(servers))
		if err != nil {
			return err
		}
		server = servers[index]
	}
	base, err := serverURL(server.url)
	if err != nil {
		return fmt.Errorf("server %q: %w", server.name, err)
	}
	fmt.Fprintf(os.Stderr, "Upload token for %q (%s): ", server.name, base)
	secret, err := term.ReadPassword(fd)
	fmt.Fprintln(os.Stderr)
	defer clear(secret)
	if err != nil {
		return err
	}
	token := bytes.TrimSpace(secret)
	if len(token) == 0 {
		return errors.New("upload token is required")
	}
	var apps []struct {
		UID  string `json:"uid"`
		Name string `json:"name"`
	}
	if err := fetchJSON(ctx, base, "api/v1/apps", string(token), &apps); err != nil {
		return fmt.Errorf("list apps: %w", err)
	}
	if len(apps) == 0 {
		return errors.New("no apps available for this upload token")
	}
	for _, app := range apps {
		if app.UID == "" {
			return errors.New("server returned an app without a UID")
		}
	}
	index := 0
	if len(apps) > 1 {
		for i, app := range apps {
			fmt.Fprintf(os.Stderr, "%d. %q (UID: %q)\n", i+1, app.Name, app.UID)
		}
		index, err = p.choose("Choose app", len(apps))
		if err != nil {
			return err
		}
	}
	app := apps[index]
	ok, err := p.confirm(fmt.Sprintf("Link this directory to %q (UID: %q)?", app.Name, app.UID))
	if err != nil || !ok {
		return err
	}
	if err := saveRepoConfig(app.UID, server.name); err != nil {
		return err
	}
	fmt.Printf("Saved %s\n", repoConfigPath)
	return nil
}

type prompts struct {
	input *bufio.Reader
}

func newPrompts() prompts {
	return prompts{input: bufio.NewReader(os.Stdin)}
}

func (p prompts) ask(label string) (string, error) {
	fmt.Fprint(os.Stderr, label)
	line, err := p.input.ReadString('\n')
	if errors.Is(err, io.EOF) && len(line) > 0 {
		err = nil
	}
	return strings.TrimSpace(line), err
}

func (p prompts) confirm(label string) (bool, error) {
	answer, err := p.ask(label + " [y/N]: ")
	return strings.EqualFold(answer, "y") || strings.EqualFold(answer, "yes"), err
}

func (p prompts) choose(label string, count int) (int, error) {
	for {
		answer, err := p.ask(fmt.Sprintf("%s [1-%d]: ", label, count))
		if err != nil {
			return 0, err
		}
		if n, err := strconv.Atoi(answer); err == nil && n >= 1 && n <= count {
			return n - 1, nil
		}
	}
}
