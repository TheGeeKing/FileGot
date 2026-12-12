// Command signtool creates the release signing key and signs releases.
//
//	go run ./internal/update/signtool keygen -out <private key file>
//	go run ./internal/update/signtool sign -dir <directory of zips>
//
// sign reads the private key from UPDATE_SIGNING_KEY.
package main

import (
	"crypto/ed25519"
	"encoding/base64"
	"errors"
	"flag"
	"fmt"
	"log"
	"os"

	"github.com/TheGeeKing/FileGot/internal/update"
)

const publicKeyFile = "internal/update/release_key.pub"

func main() {
	log.SetFlags(0)
	if err := run(os.Args[1:]); err != nil {
		log.Fatal(err)
	}
}

func run(arguments []string) error {
	if len(arguments) == 0 {
		return errors.New("usage: signtool keygen|sign")
	}
	flags := flag.NewFlagSet(arguments[0], flag.ExitOnError)
	out := flags.String("out", "", "new file for the private key, outside the repository")
	directory := flags.String("dir", "", "directory holding the release zips")
	if err := flags.Parse(arguments[1:]); err != nil {
		return err
	}
	switch arguments[0] {
	case "keygen":
		return keygen(*out)
	case "sign":
		return update.SignRelease(*directory, os.Getenv("UPDATE_SIGNING_KEY"), update.PublicKey())
	default:
		return fmt.Errorf("unknown command %q", arguments[0])
	}
}

// keygen must run from the repository root.
func keygen(out string) error {
	if out == "" {
		return errors.New("keygen needs -out")
	}
	if _, err := os.Stat(publicKeyFile); err != nil {
		return fmt.Errorf("run from the repository root: %w", err)
	}
	if update.PublicKey() != nil {
		return fmt.Errorf("%s already holds a key; installed copies only trust that one", publicKeyFile)
	}
	public, private, err := ed25519.GenerateKey(nil)
	if err != nil {
		return err
	}
	file, err := os.OpenFile(out, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	_, writeErr := fmt.Fprintln(file, base64.StdEncoding.EncodeToString(private.Seed()))
	if err := errors.Join(writeErr, file.Close()); err != nil {
		return err
	}
	encoded := base64.StdEncoding.EncodeToString(public) + "\n"
	if err := os.WriteFile(publicKeyFile, []byte(encoded), 0o644); err != nil {
		return err
	}
	fmt.Printf("Public key written to %s; commit it.\n", publicKeyFile)
	fmt.Printf("Private key written to %s; store it in the UPDATE_SIGNING_KEY secret and keep a backup.\n", out)
	return nil
}
