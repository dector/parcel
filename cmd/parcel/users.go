package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"

	"golang.org/x/term"

	"parcel/internal/store"
)

const databasePath = "data/data.db"

func createUser(ctx context.Context, username string) error {
	fd := int(os.Stdin.Fd())
	if !term.IsTerminal(fd) {
		return errors.New("ctl user new requires a terminal for the password prompt")
	}
	readPassword := func(prompt string) ([]byte, error) {
		fmt.Fprint(os.Stderr, prompt)
		password, err := term.ReadPassword(fd)
		fmt.Fprintln(os.Stderr)
		return password, err
	}

	password, err := readPassword("Password: ")
	if err != nil {
		return err
	}
	defer clear(password)
	confirmation, err := readPassword("Confirm password: ")
	if err != nil {
		return err
	}
	defer clear(confirmation)
	if !bytes.Equal(password, confirmation) {
		return errors.New("passwords do not match")
	}

	db, err := store.Open(ctx, databasePath)
	if err != nil {
		return err
	}
	defer db.Close()
	if err := store.CreateUser(ctx, db, username, string(password)); err != nil {
		return err
	}
	fmt.Printf("Created user %s\n", username)
	return nil
}
