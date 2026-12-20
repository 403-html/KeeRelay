// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Tymoteusz Stępień <t.stepien@fireside.sh>

package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"strconv"
	"strings"

	"github.com/403-html/keerelay/adapter/dbfile"
	"github.com/403-html/keerelay/app/client"
	"github.com/403-html/keerelay/core/merge"
	"github.com/403-html/keerelay/core/replica"
	"github.com/403-html/keerelay/core/vault"
)

// timeLayout is the format of a time in the output.
const timeLayout = "2006-01-02 15:04:05"

// kindText describes each conflict kind.
var kindText = map[merge.ConflictKind]string{
	merge.ModifyModify: "both sides changed it",
	merge.DeleteModify: "one side deleted it, the other side changed it",
	merge.AddAdd:       "both sides added it with different content",
	merge.MoveMove:     "both sides moved it, or the moves make a loop",
}

func (program *program) printf(format string, values ...any) {
	_, _ = io.WriteString(program.out, printable(fmt.Sprintf(format, values...)))
}

// warnf prints one line to the standard error. An error can have text
// from the server, so a new line in it must not look like other output.
func (program *program) warnf(format string, values ...any) {
	text := strings.Join(strings.Fields(fmt.Sprintf(format, values...)), " ")
	_, _ = io.WriteString(program.errs, "keerelay: "+printable(text)+"\n")
}

// printable escapes the characters that can control a terminal.
func printable(text string) string {
	var out strings.Builder
	for _, char := range text {
		if char == '\n' || strconv.IsPrint(char) {
			out.WriteRune(char)
			continue
		}
		quoted := strconv.QuoteRune(char)
		out.WriteString(quoted[1 : len(quoted)-1])
	}
	return out.String()
}

func (program *program) sync(ctx context.Context, flags *flag.FlagSet, args []string) error {
	dryRun := flags.Bool("dry-run", false, "show the operation, but change nothing")
	accept := flags.Uint64("accept-revision", 0, "accept this revision, although it has old data")
	acceptKey := flags.Bool("accept-key", false, "accept a master key that another device changed")
	if _, err := parse(flags, args, 0); err != nil {
		return err
	}
	config, err := program.config()
	if err != nil {
		return err
	}
	service, err := program.service(ctx, config)
	if err != nil {
		return err
	}
	result, err := service.Sync(ctx, client.Options{
		DryRun: *dryRun, AcceptRevision: *accept, AcceptKey: *acceptKey,
	})
	if err != nil {
		for _, operation := range result.Operations {
			program.printf("Completed before the error: %s.\n", operation)
		}
		return err
	}
	return program.showSync(result, *dryRun)
}

// operationText has the text of each operation, done and planned.
var operationText = map[replica.Operation][2]string{
	replica.Upload:   {"Uploaded the local database.", "Would upload the local database."},
	replica.Download: {"Downloaded the remote database.", "Would download the remote database."},
	replica.Restore:  {"Restored the local database from the last sync.", ""},
	replica.Merge:    {"Merged the remote changes.", "Would merge the remote changes and upload the result."},
}

func (program *program) showSync(result client.Result, dryRun bool) error {
	planned := 0
	if dryRun {
		planned = 1
	}
	if result.Dropped {
		program.printf("A database changed after you made choices. KeeRelay dropped the old choices.\n")
	}
	for _, operation := range result.Operations {
		program.printf("%s\n", operationText[operation][planned])
		if operation == replica.Merge {
			program.showMerge(result)
		}
	}
	if result.Conflict != nil {
		program.printf("Nothing was published.\n")
		return program.showConflict(*result.Conflict)
	}
	if len(result.Operations) == 0 {
		program.printf("Nothing to do.\n")
	}
	if !dryRun {
		program.printf("The local database is at revision %d.\n", result.Base.Revision)
	}
	if result.AckError != nil {
		program.warnf("warning: the server did not record the sync: %v", result.AckError)
	}
	return nil
}

func (program *program) showMerge(result client.Result) {
	summary := result.Summary
	program.printf("  added %d, modified %d, deleted %d, moved %d\n",
		summary.Added, summary.Modified, summary.Deleted, summary.Moved)
	for _, item := range result.Plan.Conflicts {
		if item.Kind == merge.DeleteNonEmpty {
			program.printf("  kept the deleted group %s, because it has kept entries\n", item.UUID)
		}
	}
}

// showConflict prints the conflicts without database content.
func (program *program) showConflict(conflict replica.Conflict) error {
	for _, item := range conflict.Items {
		key := replica.KeyOf(item)
		program.printf("  %s  %s: %s  [%s]\n", key, item.Object, kindText[item.Kind], choiceText(conflict, key))
	}
	return program.showNext(conflict)
}

// showNext prints the progress and the next command. It returns
// errConflicts if a conflict has no choice.
func (program *program) showNext(conflict replica.Conflict) error {
	open := conflict.Open()
	program.printf("%d of %d conflicts have a choice.\n", len(conflict.Items)-len(open), len(conflict.Items))
	if len(open) == 0 {
		program.printf("Next: run \"keerelay sync\".\n")
		return nil
	}
	program.printf("Next: run \"keerelay conflicts\" to compare the versions. Then run \"keerelay resolve <id>=local\" or \"<id>=remote\".\n")
	return errConflicts
}

func choiceText(conflict replica.Conflict, key string) string {
	if choice := conflict.Choices[key]; choice != "" {
		return string(choice)
	}
	return "no choice"
}

func (program *program) status(ctx context.Context, flags *flag.FlagSet, args []string) error {
	if _, err := parse(flags, args, 0); err != nil {
		return err
	}
	program.printf("Config:   %s\n", program.store.ConfigPath())
	program.showCopies()
	program.showDaemon(ctx)
	config, err := program.config()
	if err != nil {
		return err
	}
	program.printf("Server:   %s\nDatabase: %s\n", config.Server, config.Database)
	device, err := program.store.LoadDevice()
	if err != nil {
		return err
	}
	program.printf("Device:   %q (%s)\n", device.Name, device.DeviceID)
	state, err := program.store.Load()
	if err != nil {
		return err
	}
	program.printf("Revision: %d\n", state.Base.Revision)
	data, err := dbfile.Store{}.Read(config.Database)
	if err != nil {
		return err
	}
	changed := "no"
	if vault.Sum(data) != state.Base.SHA256 {
		changed = "yes"
	}
	program.printf("Changed:  %s\n", changed)
	if state.Conflict == nil {
		return nil
	}
	return program.showConflict(*state.Conflict)
}

func (program *program) conflicts(ctx context.Context, flags *flag.FlagSet, args []string) error {
	secrets := flags.Bool("show-secrets", false, "show passwords and other secret fields")
	if _, err := parse(flags, args, 0); err != nil {
		return err
	}
	config, err := program.config()
	if err != nil {
		return err
	}
	state, err := program.store.Load()
	if err != nil {
		return err
	}
	if state.Conflict == nil {
		program.printf("There are no conflicts.\n")
		return nil
	}
	comparisons, err := program.offline(ctx, config).Conflicts()
	if err != nil {
		return err
	}
	for _, comparison := range comparisons {
		program.showComparison(comparison, *state.Conflict, *secrets)
	}
	return program.showNext(*state.Conflict)
}

func (program *program) showComparison(comparison merge.Comparison, conflict replica.Conflict, secrets bool) {
	key := replica.KeyOf(comparison.Conflict)
	program.printf("%s %s: %s  [%s]\n", comparison.Conflict.Object, key,
		kindText[comparison.Conflict.Kind], choiceText(conflict, key))
	program.printf("  local:  %s\n  remote: %s\n", versionText(comparison.Local, secrets), versionText(comparison.Remote, secrets))
	for _, field := range comparison.Fields {
		program.printf("  %s\n    local:  %s\n    remote: %s\n", quoteName(field.Name),
			valueText(field.Local, secrets), valueText(field.Remote, secrets))
	}
	program.printf("\n")
}

func versionText(version merge.Version, secrets bool) string {
	if !version.Exists {
		return "deleted"
	}
	text := valueText(merge.Value{Exists: true, Secret: version.SecretName, Text: version.Name}, secrets)
	if version.Group != "" {
		text += fmt.Sprintf(" in %q", version.Group)
	}
	if !version.Modified.IsZero() {
		text += ", modified " + version.Modified.Local().Format(timeLayout)
	}
	return text
}

// valueText hides a secret value. The quotes also make control
// characters harmless for the terminal.
func valueText(value merge.Value, secrets bool) string {
	switch {
	case !value.Exists:
		return "(none)"
	case value.Secret && !secrets:
		return "(hidden)"
	}
	return fmt.Sprintf("%q", value.Text)
}

func quoteName(name string) string {
	quoted := fmt.Sprintf("%q", name)
	return quoted[1 : len(quoted)-1]
}

func (program *program) resolve(ctx context.Context, flags *flag.FlagSet, args []string) error {
	all := flags.String("all", "", "local or remote, for all conflicts without a choice")
	rest, err := parse(flags, args, -1)
	if err != nil {
		return err
	}
	if len(rest) == 0 && *all == "" {
		return errors.New("give <id>=local, <id>=remote or -all")
	}
	config, err := program.config()
	if err != nil {
		return err
	}
	state, err := program.store.Load()
	if err != nil {
		return err
	}
	if state.Conflict == nil {
		return replica.ErrNoConflict
	}
	choices, err := readChoices(*state.Conflict, rest, *all)
	if err != nil {
		return err
	}
	conflict, err := program.offline(ctx, config).Resolve(choices)
	if err != nil {
		return err
	}
	return program.showConflict(conflict)
}

func readChoices(conflict replica.Conflict, args []string, all string) (map[string]merge.Choice, error) {
	choices := map[string]merge.Choice{}
	if all != "" {
		for _, key := range conflict.Open() {
			choices[key] = merge.Choice(all)
		}
	}
	for _, arg := range args {
		text, choice, ok := strings.Cut(arg, "=")
		if !ok {
			return nil, fmt.Errorf("want <id>=local or <id>=remote, got %q", arg)
		}
		key, err := findKey(conflict, strings.ToLower(text))
		if err != nil {
			return nil, err
		}
		choices[key] = merge.Choice(choice)
	}
	return choices, nil
}

// findKey returns the conflict whose ID starts with the text.
func findKey(conflict replica.Conflict, text string) (string, error) {
	var found []string
	for _, item := range conflict.Items {
		if key := replica.KeyOf(item); text != "" && strings.HasPrefix(key, text) {
			found = append(found, key)
		}
	}
	switch len(found) {
	case 0:
		return "", fmt.Errorf("%w: %q", replica.ErrNoConflict, text)
	case 1:
		return found[0], nil
	}
	return "", fmt.Errorf("%q matches more than one conflict", text)
}

// showCopies lists the other copies in the status of the main copy.
func (program *program) showCopies() {
	names, err := program.home.Copies()
	if err == nil && len(names) > 0 && program.copyName == "" {
		program.printf("Copies:   %s (keerelay -copy <name> status)\n", strings.Join(names, ", "))
	}
}
