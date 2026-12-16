// Command iota-license generates vendor keys and signs deployment manifests.
package main

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/iota-uz/iota-sdk/pkg/entitlements"
)

func main() {
	if err := run(os.Args[1:], os.Stderr); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return
		}
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(args []string, stderr io.Writer) error {
	if len(args) == 0 || args[0] == "-h" || args[0] == "--help" {
		const usage = "usage: iota-license keygen -private FILE -public FILE\n" +
			"       iota-license sign -private FILE -manifest FILE -out FILE\n"
		if _, err := io.WriteString(stderr, usage); err != nil {
			return err
		}
		if len(args) != 0 {
			return nil
		}
		return fmt.Errorf("iota-license: subcommand required")
	}

	flags := flag.NewFlagSet(args[0], flag.ContinueOnError)
	flags.SetOutput(stderr)
	switch args[0] {
	case "keygen":
		privatePath := flags.String("private", "", "new private key file (mode 0600)")
		publicPath := flags.String("public", "", "new public key file")
		if err := flags.Parse(args[1:]); err != nil {
			return err
		}
		if flags.NArg() != 0 || *privatePath == "" || *publicPath == "" {
			return fmt.Errorf("keygen requires -private and -public")
		}
		return generateKeys(*privatePath, *publicPath)
	case "sign":
		privatePath := flags.String("private", "", "vendor private key file")
		manifestPath := flags.String("manifest", "", "input JSON manifest")
		outputPath := flags.String("out", "", "new signed license file")
		if err := flags.Parse(args[1:]); err != nil {
			return err
		}
		if flags.NArg() != 0 || *privatePath == "" || *manifestPath == "" || *outputPath == "" {
			return fmt.Errorf("sign requires -private, -manifest and -out")
		}
		return sign(*privatePath, *manifestPath, *outputPath)
	default:
		return fmt.Errorf("iota-license: unknown subcommand %q", args[0])
	}
}

func generateKeys(privatePath, publicPath string) error {
	publicKey, privateKey, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return fmt.Errorf("generate Ed25519 key pair: %w", err)
	}
	if err := writeNewFile(privatePath, []byte(base64.StdEncoding.EncodeToString(privateKey)+"\n"), 0o600); err != nil {
		return err
	}
	if err := writeNewFile(publicPath, []byte(base64.StdEncoding.EncodeToString(publicKey)+"\n"), 0o644); err != nil {
		return errors.Join(err, os.Remove(privatePath))
	}
	return nil
}

func sign(privatePath, manifestPath, outputPath string) error {
	encoded, err := os.ReadFile(privatePath)
	if err != nil {
		return err
	}
	privateKey, err := base64.StdEncoding.Strict().DecodeString(strings.TrimSpace(string(encoded)))
	if err != nil {
		return fmt.Errorf("invalid base64 private key")
	}
	manifest, err := os.ReadFile(manifestPath)
	if err != nil {
		return err
	}
	license, err := entitlements.SignLicense(manifest, ed25519.PrivateKey(privateKey))
	if err != nil {
		return err
	}
	return writeNewFile(outputPath, append(license, '\n'), 0o644)
}

func writeNewFile(path string, data []byte, mode os.FileMode) error {
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, mode)
	if err != nil {
		return err
	}
	_, writeErr := file.Write(data)
	if err := errors.Join(writeErr, file.Close()); err != nil {
		return errors.Join(err, os.Remove(path))
	}
	return nil
}
