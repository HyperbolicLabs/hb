package key

import (
	"fmt"

	"github.com/naja-go/naja"

	"github.com/HyperbolicLabs/hb/internal/config"
)

func newRemoveCmd() *naja.Command {
	return &naja.Command{
		Use:   "remove",
		Short: "Remove the saved key",
		Args:  naja.NoArgs,
		RunE:  runRemove,
	}
}

func runRemove(cmd *naja.Command, _ []string) error {
	removed, err := config.RemoveKey()
	if err != nil {
		return err
	}
	msg := "No saved API key to remove."
	if removed {
		path, _ := config.Path()
		msg = fmt.Sprintf("Removed the saved API key from %s.", path)
	}
	if envKeySet() {
		msg += "\nHYPERBOLIC_API_KEY is still set in this shell, so hb keeps using that key."
	}
	_, err = fmt.Fprintln(cmd.OutOrStdout(), msg)
	return err
}
