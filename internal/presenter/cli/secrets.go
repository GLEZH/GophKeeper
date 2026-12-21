package cli

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"text/tabwriter"

	"github.com/GLEZH/GophKeeper/internal/domain/record"
	"github.com/GLEZH/GophKeeper/internal/domain/secret"
	"github.com/GLEZH/GophKeeper/internal/usecase/vault"
)

const (
	outputFileMode = 0o600
	// maxFileSize limits a file read into a secret, a larger one cannot fit into a record anyway
	maxFileSize = record.MaxPayloadSize
)

// kindFlags lists the flags that make sense for every kind of secret
var kindFlags = map[secret.Kind][]string{
	secret.KindCredentials: {"name", "meta", "login", "password"},
	secret.KindText:        {"name", "meta", "text", "file"},
	secret.KindBinary:      {"name", "meta", "file"},
	secret.KindCard:        {"name", "meta", "number", "holder", "expiry", "cvv"},
}

// secretFlags holds the values of the flags shared by add and edit
//
// The password, the card number and the CVV are never taken from arguments:
// they would stay in the shell history and in the process list. Edit has
// boolean flags that ask for new values instead
type secretFlags struct {
	name, meta     string
	login          string
	text, file     string
	holder, expiry string
	password       bool
	number         bool
	cvv            bool
	set            map[string]bool
}

func newSecretFlags(flags *flag.FlagSet, edit bool) *secretFlags {
	values := &secretFlags{set: map[string]bool{}}
	flags.StringVar(&values.name, "name", "", "name of the secret")
	flags.StringVar(&values.meta, "meta", "", "free-form text attached to the secret")
	flags.StringVar(&values.login, "login", "", "login")
	flags.StringVar(&values.text, "text", "", "text")
	flags.StringVar(&values.file, "file", "", "path to the file with the text or the binary data")
	flags.StringVar(&values.holder, "holder", "", "card holder")
	flags.StringVar(&values.expiry, "expiry", "", "card expiry date, MM/YY")
	if edit {
		flags.BoolVar(&values.password, "password", false, "ask for a new password")
		flags.BoolVar(&values.number, "number", false, "ask for a new card number")
		flags.BoolVar(&values.cvv, "cvv", false, "ask for a new card security code")
	}
	return values
}

// collect remembers which flags were set and rejects the ones of another kind
func (f *secretFlags) collect(flags *flag.FlagSet, kind secret.Kind) error {
	flags.Visit(func(used *flag.Flag) { f.set[used.Name] = true })
	for name := range f.set {
		if !contains(kindFlags[kind], name) {
			return fmt.Errorf("flag -%s is not used for %s secrets", name, kind)
		}
	}
	return nil
}

// apply copies the values of the set flags into a secret
func (f *secretFlags) apply(value *secret.Secret) error {
	if f.set["name"] {
		value.Name = f.name
	}
	if f.set["meta"] {
		value.Metadata = f.meta
	}
	if f.set["login"] {
		value.Credentials.Login = f.login
	}
	if f.set["text"] {
		value.Text = f.text
	}
	if f.set["file"] {
		if f.set["text"] {
			return errors.New("flags -text and -file cannot be used together")
		}
		content, err := readSecretFile(f.file)
		if err != nil {
			return err
		}
		if value.Kind == secret.KindText {
			value.Text = string(content)
		} else {
			value.Binary = secret.Binary{Filename: filepath.Base(f.file), Content: content}
		}
	}
	if f.set["holder"] {
		value.Card.Holder = f.holder
	}
	if f.set["expiry"] {
		value.Card.Expiry = f.expiry
	}
	return nil
}

// askChanged asks for the new values that edit flags request
func (c *CLI) askChanged(ctx context.Context, f *secretFlags, value *secret.Secret) error {
	if f.password {
		if err := c.askSecret(ctx, &value.Credentials.Password, "Password: "); err != nil {
			return err
		}
	}
	if f.number {
		if err := c.askCardNumber(ctx, &value.Card); err != nil {
			return err
		}
	}
	if f.cvv {
		return c.askSecret(ctx, &value.Card.CVV, "CVV: ")
	}
	return nil
}

// readSecretFile reads a file of at most maxFileSize bytes
//
// The limit is checked while reading, so a huge file or a device like
// /dev/zero does not exhaust the memory
func readSecretFile(path string) ([]byte, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("read file: %w", err)
	}
	defer file.Close()
	content, err := io.ReadAll(io.LimitReader(file, maxFileSize+1))
	if err != nil {
		return nil, fmt.Errorf("read file: %w", err)
	}
	if len(content) > maxFileSize {
		return nil, fmt.Errorf("file %s is larger than %d bytes", path, maxFileSize)
	}
	return content, nil
}

// writePrivateFile replaces a file with new content readable only by the owner
//
// The data goes to a new temporary file that is renamed over the target, so the
// permissions of an existing file are never reused and a failed write leaves it intact
func writePrivateFile(path string, data []byte) (err error) {
	temp, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+".*.tmp")
	if err != nil {
		return err
	}
	defer func() {
		if err != nil {
			_ = temp.Close()
			_ = os.Remove(temp.Name())
		}
	}()
	if err = temp.Chmod(outputFileMode); err != nil {
		return err
	}
	if _, err = temp.Write(data); err != nil {
		return err
	}
	if err = temp.Sync(); err != nil {
		return err
	}
	if err = temp.Close(); err != nil {
		return err
	}
	return os.Rename(temp.Name(), path)
}

func (c *CLI) add(ctx context.Context, args []string) error {
	if len(args) == 0 {
		return errors.New("expected a secret kind: login, text, binary or card")
	}
	flags := flag.NewFlagSet("add", flag.ContinueOnError)
	values := newSecretFlags(flags, false)
	if args[0] == "-h" || args[0] == "-help" || args[0] == "--help" {
		_, err := c.parse(flags, args)
		return err
	}
	kind, err := secret.ParseKind(args[0])
	if err != nil {
		return fmt.Errorf("%w %q, expected login, text, binary or card", err, args[0])
	}
	if done, err := c.parse(flags, args[1:]); done || err != nil {
		return err
	}
	if flags.NArg() != 0 {
		return fmt.Errorf("unexpected argument %q", flags.Arg(0))
	}
	if err = values.collect(flags, kind); err != nil {
		return err
	}
	value := secret.Secret{Kind: kind}
	if err = values.apply(&value); err != nil {
		return err
	}
	if err = c.askMissing(ctx, &value, values.set); err != nil {
		return err
	}
	if err = value.Validate(); err != nil {
		return err
	}
	password, err := c.masterPassword(ctx)
	if err != nil {
		return err
	}
	id, err := c.vault.Add(password, value)
	if err != nil {
		return err
	}
	fmt.Fprintf(c.out, "Added %s (%s), run \"gophkeeper sync\" to send it to the server\n", value.Name, id)
	return nil
}

// askMissing asks for the values of a new secret that were not set by flags
func (c *CLI) askMissing(ctx context.Context, value *secret.Secret, set map[string]bool) error {
	if !set["name"] {
		if err := c.askLine(ctx, &value.Name, "Name: "); err != nil {
			return err
		}
	}
	switch value.Kind {
	case secret.KindCredentials:
		if !set["login"] {
			if err := c.askLine(ctx, &value.Credentials.Login, "Login: "); err != nil {
				return err
			}
		}
		return c.askSecret(ctx, &value.Credentials.Password, "Password: ")
	case secret.KindText:
		if !set["text"] && !set["file"] {
			return c.askLine(ctx, &value.Text, "Text: ")
		}
	case secret.KindBinary:
		if !set["file"] {
			return errors.New("flag -file is required for binary secrets")
		}
	case secret.KindCard:
		if err := c.askCardNumber(ctx, &value.Card); err != nil {
			return err
		}
		if !set["holder"] {
			if err := c.askLine(ctx, &value.Card.Holder, "Holder: "); err != nil {
				return err
			}
		}
		if !set["expiry"] {
			if err := c.askLine(ctx, &value.Card.Expiry, "Expiry (MM/YY): "); err != nil {
				return err
			}
		}
		return c.askSecret(ctx, &value.Card.CVV, "CVV: ")
	}
	return nil
}

func (c *CLI) askCardNumber(ctx context.Context, card *secret.Card) error {
	var number string
	if err := c.askSecret(ctx, &number, "Card number: "); err != nil {
		return err
	}
	parsed, err := secret.ParseCardNumber(number)
	if err != nil {
		return err
	}
	card.Number = parsed
	return nil
}

func (c *CLI) askSecret(ctx context.Context, value *string, label string) error {
	answer, err := c.prompt.Secret(ctx, label)
	if err != nil {
		return err
	}
	*value = answer
	return nil
}

func (c *CLI) list(ctx context.Context, args []string) error {
	flags := flag.NewFlagSet("list", flag.ContinueOnError)
	if done, err := c.parse(flags, args); done || err != nil {
		return err
	}
	password, err := c.masterPassword(ctx)
	if err != nil {
		return err
	}
	items, err := c.vault.List(password)
	if err != nil {
		return err
	}
	if len(items) == 0 {
		fmt.Fprintln(c.out, "No secrets")
		return nil
	}
	table := tabwriter.NewWriter(c.out, 0, 0, 2, ' ', 0)
	fmt.Fprintln(table, "ID\tKIND\tNAME\tSYNCED\tMETADATA")
	for _, item := range items {
		fmt.Fprintf(table, "%s\t%s\t%s\t%s\t%s\n", item.ID, item.Secret.Kind, item.Secret.Name, yesNo(item.Synced), strings.Join(strings.Fields(item.Secret.Metadata), " "))
	}
	return table.Flush()
}

func (c *CLI) get(ctx context.Context, args []string) error {
	leading, args := splitReference(args)
	flags := flag.NewFlagSet("get", flag.ContinueOnError)
	output := flags.String("o", "", "file to save binary data to")
	if done, err := c.parse(flags, args); done || err != nil {
		return err
	}
	name, err := reference(leading, flags)
	if err != nil {
		return err
	}
	password, err := c.masterPassword(ctx)
	if err != nil {
		return err
	}
	item, err := c.vault.Get(password, name)
	if err != nil {
		return err
	}
	if *output != "" && item.Secret.Kind != secret.KindBinary {
		return errors.New("flag -o is used only for binary secrets")
	}
	c.show(item)
	if item.Secret.Kind != secret.KindBinary {
		return nil
	}
	if *output == "" {
		fmt.Fprintln(c.out, "Use -o <file> to save the data")
		return nil
	}
	if err = writePrivateFile(*output, item.Secret.Binary.Content); err != nil {
		return fmt.Errorf("write file: %w", err)
	}
	fmt.Fprintf(c.out, "Saved to %s\n", *output)
	return nil
}

func (c *CLI) show(item vault.Item) {
	value := item.Secret
	fmt.Fprintf(c.out, "ID: %s\n", item.ID)
	fmt.Fprintf(c.out, "Name: %s\n", value.Name)
	fmt.Fprintf(c.out, "Kind: %s\n", value.Kind)
	fmt.Fprintf(c.out, "Synced: %s\n", yesNo(item.Synced))
	if value.Metadata != "" {
		fmt.Fprintf(c.out, "Metadata: %s\n", value.Metadata)
	}
	switch value.Kind {
	case secret.KindCredentials:
		fmt.Fprintf(c.out, "Login: %s\n", value.Credentials.Login)
		fmt.Fprintf(c.out, "Password: %s\n", value.Credentials.Password)
	case secret.KindText:
		fmt.Fprintf(c.out, "Text: %s\n", value.Text)
	case secret.KindBinary:
		fmt.Fprintf(c.out, "Filename: %s\n", value.Binary.Filename)
		fmt.Fprintf(c.out, "Size: %d bytes\n", len(value.Binary.Content))
	case secret.KindCard:
		fmt.Fprintf(c.out, "Number: %s\n", value.Card.Number)
		fmt.Fprintf(c.out, "Holder: %s\n", value.Card.Holder)
		fmt.Fprintf(c.out, "Expiry: %s\n", value.Card.Expiry)
		fmt.Fprintf(c.out, "CVV: %s\n", value.Card.CVV)
	}
}

func (c *CLI) edit(ctx context.Context, args []string) error {
	leading, args := splitReference(args)
	flags := flag.NewFlagSet("edit", flag.ContinueOnError)
	values := newSecretFlags(flags, true)
	if done, err := c.parse(flags, args); done || err != nil {
		return err
	}
	name, err := reference(leading, flags)
	if err != nil {
		return err
	}
	password, err := c.masterPassword(ctx)
	if err != nil {
		return err
	}
	item, err := c.vault.Get(password, name)
	if err != nil {
		return err
	}
	if err = values.collect(flags, item.Secret.Kind); err != nil {
		return err
	}
	if len(values.set) == 0 {
		return errors.New("nothing to change, set at least one flag")
	}
	if err = values.apply(&item.Secret); err != nil {
		return err
	}
	if err = c.askChanged(ctx, values, &item.Secret); err != nil {
		return err
	}
	if err = c.vault.Update(password, item.ID, item.Secret); err != nil {
		return err
	}
	fmt.Fprintf(c.out, "Updated %s (%s), run \"gophkeeper sync\" to send it to the server\n", item.Secret.Name, item.ID)
	return nil
}

func (c *CLI) delete(ctx context.Context, args []string) error {
	leading, args := splitReference(args)
	flags := flag.NewFlagSet("delete", flag.ContinueOnError)
	if done, err := c.parse(flags, args); done || err != nil {
		return err
	}
	name, err := reference(leading, flags)
	if err != nil {
		return err
	}
	password, err := c.masterPassword(ctx)
	if err != nil {
		return err
	}
	if err = c.vault.Delete(password, name); err != nil {
		return err
	}
	fmt.Fprintf(c.out, "Deleted %s, run \"gophkeeper sync\" to delete it on the server\n", name)
	return nil
}

func contains(values []string, value string) bool {
	for _, item := range values {
		if item == value {
			return true
		}
	}
	return false
}

func yesNo(value bool) string {
	if value {
		return "yes"
	}
	return "no"
}
