package cli

import (
	"context"
	"errors"
	"flag"
	"fmt"

	"github.com/GLEZH/GophKeeper/internal/domain/user"
)

func (c *CLI) register(ctx context.Context, args []string) error {
	flags := flag.NewFlagSet("register", flag.ContinueOnError)
	login := flags.String("l", "", "login")
	if done, err := c.parse(flags, args); done || err != nil {
		return err
	}
	if err := c.askLine(ctx, login, "Login: "); err != nil {
		return err
	}
	password, err := c.newMasterPassword(ctx)
	if err != nil {
		return err
	}
	if err = c.vault.Register(ctx, *login, password); err != nil {
		return err
	}
	fmt.Fprintf(c.out, "Registered as %s\n", *login)
	fmt.Fprintln(c.out, "The master password cannot be restored: without it the data is lost")
	return nil
}

func (c *CLI) login(ctx context.Context, args []string) error {
	flags := flag.NewFlagSet("login", flag.ContinueOnError)
	login := flags.String("l", "", "login")
	if done, err := c.parse(flags, args); done || err != nil {
		return err
	}
	if err := c.askLine(ctx, login, "Login: "); err != nil {
		return err
	}
	password, err := c.masterPassword(ctx)
	if err != nil {
		return err
	}
	if err = c.vault.Login(ctx, *login, password); err != nil {
		return err
	}
	fmt.Fprintf(c.out, "Logged in as %s, run \"gophkeeper sync\" to receive the secrets\n", *login)
	return nil
}

func (c *CLI) logout(args []string) error {
	flags := flag.NewFlagSet("logout", flag.ContinueOnError)
	force := flags.Bool("force", false, "drop the changes that were not sent to the server")
	if done, err := c.parse(flags, args); done || err != nil {
		return err
	}
	if err := c.vault.Logout(*force); err != nil {
		return err
	}
	fmt.Fprintln(c.out, "Logged out, the local vault is removed")
	return nil
}

func (c *CLI) sync(ctx context.Context, args []string) error {
	flags := flag.NewFlagSet("sync", flag.ContinueOnError)
	if done, err := c.parse(flags, args); done || err != nil {
		return err
	}
	password, err := c.masterPassword(ctx)
	if err != nil {
		return err
	}
	result, err := c.vault.Sync(ctx, password)
	if errors.Is(err, user.ErrUnauthenticated) {
		return fmt.Errorf("%w, run \"gophkeeper login\"", err)
	}
	if err != nil {
		return err
	}
	fmt.Fprintf(c.out, "Synchronized: %d received, %d sent\n", result.Pulled, result.Pushed)
	if result.Conflicts > 0 {
		fmt.Fprintf(c.out, "Conflicts: %d, local versions are kept as secrets marked (conflict)\n", result.Conflicts)
	}
	if result.Pending > 0 {
		fmt.Fprintf(c.out, "Not sent: %d, another device changed the same secrets, run sync again\n", result.Pending)
	}
	return nil
}

// newMasterPassword asks for a new master password twice to catch typing mistakes
func (c *CLI) newMasterPassword(ctx context.Context) (string, error) {
	if c.password != "" {
		return c.password, nil
	}
	password, err := c.prompt.Secret(ctx, "Master password: ")
	if err != nil {
		return "", err
	}
	repeated, err := c.prompt.Secret(ctx, "Repeat master password: ")
	if err != nil {
		return "", err
	}
	if password != repeated {
		return "", errors.New("master passwords do not match")
	}
	return password, nil
}

// askLine asks for a value that was not set by a flag
func (c *CLI) askLine(ctx context.Context, value *string, label string) error {
	if *value != "" {
		return nil
	}
	answer, err := c.prompt.Line(ctx, label)
	if err != nil {
		return err
	}
	*value = answer
	return nil
}
