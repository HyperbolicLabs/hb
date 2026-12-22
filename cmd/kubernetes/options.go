package kubernetes

import (
	"fmt"
	"strings"

	"github.com/naja-go/naja"

	"github.com/HyperbolicLabs/hb/internal/command"
	"github.com/HyperbolicLabs/hb/internal/ui"
)

const optionsShortDesc = "Show supported Kubernetes versions and add-ons"
const optionsLongDesc = `Show the Kubernetes version and add-on choices for new clusters,
including the defaults applied when you omit those flags on create.`

type optionsCommander struct{ api command.API }

// NewOptionsCmd creates the cluster options command.
func NewOptionsCmd() *naja.Command { return newOptionsCmd(&optionsCommander{}) }

func newOptionsCmd(c *optionsCommander) *naja.Command {
	cmd := &naja.Command{
		Use:   "options",
		Short: optionsShortDesc,
		Long:  optionsLongDesc,
		RunE:  func(cmd *naja.Command, _ []string) error { return c.run(cmd) },
	}
	configureFlags(cmd, &c.api, c.prepare, nil)
	return cmd
}

func (c *optionsCommander) prepare(cmd *naja.Command) error { return prepareRead(cmd, &c.api) }

func (c *optionsCommander) run(cmd *naja.Command) error {
	options, err := c.api.Client.Kubernetes.Options(cmd.Context())
	if err != nil {
		return command.APIError("get Kubernetes options", err)
	}
	if c.api.JSON() {
		return command.WriteJSON(cmd, options)
	}
	minors := display(strings.Join(options.KubernetesVersions.SupportedMinors, ", "))
	if len(options.KubernetesVersions.SupportedMinors) == 0 {
		minors = "unrestricted"
	}
	out := cmd.OutOrStdout()
	if _, err := fmt.Fprintf(out, "Default Kubernetes version: %s\nSupported minors: %s\n", optional(options.KubernetesVersions.Default), minors); err != nil {
		return err
	}
	if len(options.AddOns) == 0 {
		_, err := fmt.Fprintln(out, "No add-ons listed.")
		return err
	}
	cols := []ui.Column{{Header: "ADD-ON"}, {Header: "VERSION"}, {Header: "DEFAULT"}, {Header: "DESCRIPTION"}}
	rows := make([][]ui.Cell, 0, len(options.AddOns))
	for _, addon := range options.AddOns {
		installed := "no"
		if addon.Default {
			installed = "yes"
		}
		rows = append(rows, []ui.Cell{{Text: display(addon.Name), Tone: ui.Strong}, {Text: display(addon.Version)}, {Text: installed}, {Text: optional(addon.Description)}})
	}
	_, err = fmt.Fprintln(out, table(cmd, cols, rows))
	return err
}
