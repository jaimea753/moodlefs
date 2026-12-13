// Package auth obtains and remembers Moodle web service tokens.
package auth

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"moodlefs/internal/moodle"
)

// Store keeps one token per site in a private JSON file.
type Store struct{ Path string }

// DefaultStore is ~/.config/moodlefs/tokens.json (or the platform equivalent).
func DefaultStore() (*Store, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return nil, err
	}
	return &Store{Path: filepath.Join(dir, "moodlefs", "tokens.json")}, nil
}

func (s *Store) load() map[string]string {
	m := map[string]string{}
	if b, err := os.ReadFile(s.Path); err == nil {
		json.Unmarshal(b, &m)
	}
	return m
}

func (s *Store) Get(site string) string { return s.load()[site] }

func (s *Store) Put(site, token string) error {
	m := s.load()
	if token == "" {
		delete(m, site)
	} else {
		m[site] = token
	}
	b, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(s.Path), 0o700); err != nil {
		return err
	}
	tmp := s.Path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, s.Path)
}

// Token returns a working token for site. A saved token is reused if it is
// still accepted (unless relogin); otherwise the user is logged in, via SSO
// if sso is set or with username and password, and the token is saved.
func Token(ctx context.Context, store *Store, site string, sso, relogin bool, in *bufio.Reader, out io.Writer) (string, error) {
	if !relogin {
		if tok := store.Get(site); tok != "" {
			_, err := moodle.NewClient(site, tok).UserID(ctx)
			var apiErr *moodle.APIError
			if err == nil {
				return tok, nil
			}
			if !errors.As(err, &apiErr) {
				return "", err // network trouble: don't discard the token
			}
			fmt.Fprintln(out, "Saved login is no longer valid.")
		}
	}
	var tok string
	var err error
	if sso {
		tok, err = ssoLogin(site, in, out)
	} else {
		tok, err = passwordLogin(ctx, site, in, out)
	}
	if err != nil {
		return "", err
	}
	if _, err := moodle.NewClient(site, tok).UserID(ctx); err != nil {
		return "", fmt.Errorf("token rejected: %w", err)
	}
	if err := store.Put(site, tok); err != nil {
		fmt.Fprintf(out, "warning: could not save token: %v\n", err)
	}
	return tok, nil
}

func passwordLogin(ctx context.Context, site string, in *bufio.Reader, out io.Writer) (string, error) {
	fmt.Fprint(out, "Username: ")
	user, err := in.ReadString('\n')
	if err != nil && user == "" {
		return "", err
	}
	user = strings.TrimSpace(user)
	fmt.Fprint(out, "Password: ")
	pass, err := readPassword(in)
	fmt.Fprintln(out)
	if err != nil {
		return "", err
	}
	tok, err := moodle.Login(ctx, site, user, pass)
	var apiErr *moodle.APIError
	if errors.As(err, &apiErr) {
		return "", fmt.Errorf("%w\n(if your site uses single sign-on, retry with -sso)", err)
	}
	return tok, err
}

func ssoLogin(site string, in *bufio.Reader, out io.Writer) (string, error) {
	link := moodle.SSOURL(site, moodle.NewPassport())
	fmt.Fprintf(out, "Open this URL in your browser and log in:\n\n  %s\n\n", link)
	fmt.Fprintln(out, "Your browser will then try to open a moodlemobile://token=... link and")
	fmt.Fprintln(out, "probably fail. Copy that address (from the address bar or the browser's")
	fmt.Fprintln(out, "developer tools, Network tab) and paste it here.")
	fmt.Fprint(out, "\nLink: ")
	line, err := in.ReadString('\n')
	if err != nil && line == "" {
		return "", err
	}
	return moodle.ParseSSOLink(line)
}

// readPassword reads a line without echo when stdin is a terminal.
func readPassword(in *bufio.Reader) (string, error) {
	off := exec.Command("stty", "-echo")
	off.Stdin = os.Stdin
	if off.Run() == nil {
		defer func() {
			on := exec.Command("stty", "echo")
			on.Stdin = os.Stdin
			on.Run()
		}()
	}
	line, err := in.ReadString('\n')
	if err != nil && line == "" {
		return "", err
	}
	return strings.TrimRight(line, "\r\n"), nil
}
