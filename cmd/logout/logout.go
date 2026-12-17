// Package logout removes the saved Clerk sign-in and revokes its refresh token.
package logout

import (
	"context"
	"fmt"
	"time"

	"github.com/naja-go/naja"

	"github.com/HyperbolicLabs/hb/internal/command"
	"github.com/HyperbolicLabs/hb/internal/config"
	"github.com/HyperbolicLabs/hb/internal/session"
)

const logoutShortDesc = "Remove the saved sign-in and revoke its refresh token"

const logoutLongDesc = `Sign out of the saved Clerk sign-in.

hb removes the session from the config and asks the issuer to revoke its
refresh token. A network failure does not prevent local sign-out.
A saved API key is not touched.`

// NewLogoutCmd creates the logout command.
func NewLogoutCmd() *naja.Command {
	return &naja.Command{
		Use:   "logout",
		Short: logoutShortDesc,
		Long:  logoutLongDesc,
		Args:  naja.NoArgs,
		RunE:  runLogout,
	}
}

func runLogout(cmd *naja.Command, _ []string) error {
	ctx, cancel := context.WithTimeout(cmd.Context(), 15*time.Second)
	defer cancel()
	var removed *config.Session
	if err := config.UpdateSession(ctx, func(s *config.Session) (*config.Session, error) {
		removed = s
		return nil, nil
	}); err != nil {
		return err
	}
	if removed == nil {
		_, err := fmt.Fprintln(cmd.OutOrStdout(), "No saved sign-in to remove."+command.ActiveKeyNotice())
		return err
	}
	if err := session.Revoke(ctx, removed); err != nil {
		_, _ = fmt.Fprintf(cmd.ErrOrStderr(), "Could not revoke the refresh token remotely: %v\n", err)
	}
	_, err := fmt.Fprintln(cmd.OutOrStdout(), "Signed out; removed the saved sign-in."+command.ActiveKeyNotice())
	return err
}
