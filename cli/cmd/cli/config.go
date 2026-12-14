package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/dector/kdly"
	"github.com/dector/kdly/pkg/parser"
)

const repoConfigPath = ".parcel.kdl"

type serverConfig struct {
	name      string
	url       string
	nodeIndex int
}

func readManifest() (string, *kdly.Document, []serverConfig, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", nil, nil, err
	}
	path := filepath.Join(dir, "parcel", "manifest.kdl")
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return path, &kdly.Document{Document: &parser.Document{}}, nil, nil
	}
	if err != nil {
		return "", nil, nil, err
	}
	doc, err := kdly.Parse(string(data))
	if err != nil {
		return "", nil, nil, fmt.Errorf("parse %s: %w", path, err)
	}
	var servers []serverConfig
	seen := make(map[string]bool)
	for i, node := range doc.Nodes {
		if node.Name != "server" {
			continue
		}
		server := serverConfig{nodeIndex: i}
		for _, prop := range node.Properties {
			if prop.Value.Type != kdly.ValueTypeString {
				continue
			}
			switch prop.Key {
			case "name":
				server.name = prop.Value.Value
			case "url":
				server.url = prop.Value.Value
			}
		}
		if server.name == "" || server.url == "" {
			return "", nil, nil, fmt.Errorf("each server in %s needs a name and URL", path)
		}
		if seen[server.name] {
			return "", nil, nil, fmt.Errorf("duplicate server name %q in %s", server.name, path)
		}
		seen[server.name] = true
		servers = append(servers, server)
	}
	return path, doc, servers, nil
}

func saveManifest(path string, doc *kdly.Document) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	file, err := os.CreateTemp(dir, ".manifest-*")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	_, writeErr := file.WriteString(kdly.ToKDL(doc) + "\n")
	if err := errors.Join(writeErr, file.Close()); err != nil {
		return err
	}
	return os.Rename(file.Name(), path)
}

func saveRepoConfig(uid string) error {
	doc := &kdly.Document{Document: &parser.Document{Nodes: []kdly.Node{{
		Name:       "app",
		Properties: []kdly.Property{stringProperty("uid", uid)},
	}}}}
	file, err := os.OpenFile(repoConfigPath, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0644)
	if err != nil {
		return err
	}
	_, writeErr := file.WriteString(kdly.ToKDL(doc) + "\n")
	if err := errors.Join(writeErr, file.Close()); err != nil {
		return errors.Join(err, os.Remove(repoConfigPath))
	}
	return nil
}

func stringProperty(key, value string) kdly.Property {
	return kdly.Property{Key: key, Value: kdly.Value{Type: kdly.ValueTypeString, Value: value}}
}
