package main

import (
	"context"
	"flag"
	"fmt"
	"os"

	"metabase-templates/internal/databases"
	"metabase-templates/internal/embedding"
	"metabase-templates/internal/people"
	"metabase-templates/internal/subscriptions"
)

func cmdPeople(args []string) error {
	if len(args) == 0 {
		return fmt.Errorf("use people export or people apply")
	}
	switch args[0] {
	case "export":
		return cmdPeopleExport(args[1:])
	case "apply":
		return cmdPeopleApply(args[1:])
	default:
		return fmt.Errorf("use people export or people apply")
	}
}

func cmdPeopleExport(args []string) error {
	fs := flag.NewFlagSet("people export", flag.ContinueOnError)
	var opt common
	opt.flags(fs)
	out := fs.String("out", "people.yaml", "path to write")
	if err := fs.Parse(args); err != nil {
		return err
	}
	_, client, err := connect(opt)
	if err != nil {
		return err
	}
	file, err := people.Export(context.Background(), client)
	if err != nil {
		return err
	}
	if err := people.Save(*out, file); err != nil {
		return err
	}
	fmt.Printf("wrote %s (%d users)\n", *out, len(file.Users))
	return nil
}

func cmdPeopleApply(args []string) error {
	fs := flag.NewFlagSet("people apply", flag.ContinueOnError)
	var opt common
	opt.flags(fs)
	path := fs.String("file", "people.yaml", "path to read")
	if err := fs.Parse(args); err != nil {
		return err
	}
	_, client, err := connect(opt)
	if err != nil {
		return err
	}
	file, err := people.Load(*path)
	if err != nil {
		return err
	}
	invited, err := people.Apply(context.Background(), client, file)
	if err != nil {
		return err
	}
	for _, email := range invited {
		fmt.Printf("invited %s\n", email)
	}
	fmt.Printf("applied %s (%d users)\n", *path, len(file.Users))
	return nil
}

func cmdDatabases(args []string) error {
	if len(args) == 0 {
		return fmt.Errorf("use databases export or databases apply")
	}
	switch args[0] {
	case "export":
		return cmdDatabasesExport(args[1:])
	case "apply":
		return cmdDatabasesApply(args[1:])
	default:
		return fmt.Errorf("use databases export or databases apply")
	}
}

func cmdDatabasesExport(args []string) error {
	fs := flag.NewFlagSet("databases export", flag.ContinueOnError)
	var opt common
	opt.flags(fs)
	out := fs.String("out", "databases.yaml", "path to write")
	if err := fs.Parse(args); err != nil {
		return err
	}
	_, client, err := connect(opt)
	if err != nil {
		return err
	}
	file, err := databases.Export(context.Background(), client)
	if err != nil {
		return err
	}
	if err := databases.Save(*out, file); err != nil {
		return err
	}
	fmt.Printf("wrote %s (%d databases)\n", *out, len(file.Databases))
	for _, db := range file.Databases {
		if db.PasswordEnv != "" {
			fmt.Printf("  %s password comes from %s\n", db.Name, db.PasswordEnv)
		}
	}
	return nil
}

func cmdDatabasesApply(args []string) error {
	fs := flag.NewFlagSet("databases apply", flag.ContinueOnError)
	var opt common
	opt.flags(fs)
	path := fs.String("file", "databases.yaml", "path to read")
	if err := fs.Parse(args); err != nil {
		return err
	}
	_, client, err := connect(opt)
	if err != nil {
		return err
	}
	file, err := databases.Load(*path)
	if err != nil {
		return err
	}
	if err := databases.Apply(context.Background(), client, file, os.Getenv); err != nil {
		return err
	}
	fmt.Printf("applied %s (%d databases)\n", *path, len(file.Databases))
	return nil
}

func cmdEmbedding(args []string) error {
	if len(args) == 0 || args[0] != "apply" {
		return fmt.Errorf("use embedding apply")
	}
	fs := flag.NewFlagSet("embedding apply", flag.ContinueOnError)
	var opt common
	opt.flags(fs)
	if err := fs.Parse(args[1:]); err != nil {
		return err
	}
	_, client, err := connect(opt)
	if err != nil {
		return err
	}
	if err := embedding.Apply(context.Background(), client, os.Getenv("METABASE_EMBEDDING_SECRET")); err != nil {
		return err
	}
	fmt.Println("embedding secret stored")
	return nil
}

func cmdSubscriptions(args []string) error {
	if len(args) == 0 {
		return fmt.Errorf("use subscriptions export or subscriptions apply")
	}
	switch args[0] {
	case "export":
		return cmdSubscriptionsExport(args[1:])
	case "apply":
		return cmdSubscriptionsApply(args[1:])
	default:
		return fmt.Errorf("use subscriptions export or subscriptions apply")
	}
}

func cmdSubscriptionsExport(args []string) error {
	fs := flag.NewFlagSet("subscriptions export", flag.ContinueOnError)
	var opt common
	opt.flags(fs)
	out := fs.String("out", "subscriptions.yaml", "path to write")
	if err := fs.Parse(args); err != nil {
		return err
	}
	_, client, err := connect(opt)
	if err != nil {
		return err
	}
	file, err := subscriptions.Export(context.Background(), client)
	if err != nil {
		return err
	}
	if err := subscriptions.Save(*out, file); err != nil {
		return err
	}
	fmt.Printf("wrote %s (%d subscriptions)\n", *out, len(file.Subscriptions))
	return nil
}

func cmdSubscriptionsApply(args []string) error {
	fs := flag.NewFlagSet("subscriptions apply", flag.ContinueOnError)
	var opt common
	opt.flags(fs)
	path := fs.String("file", "subscriptions.yaml", "path to read")
	if err := fs.Parse(args); err != nil {
		return err
	}
	_, client, err := connect(opt)
	if err != nil {
		return err
	}
	file, err := subscriptions.Load(*path)
	if err != nil {
		return err
	}
	if err := subscriptions.Apply(context.Background(), client, file); err != nil {
		return err
	}
	fmt.Printf("applied %s (%d subscriptions)\n", *path, len(file.Subscriptions))
	return nil
}
