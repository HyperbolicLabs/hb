package config

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"unicode"

	"github.com/naja-go/ophio"
)

// Account is the effective account reported by Castle for a credential.
type Account struct {
	Kind         string        `json:"kind"`
	Organization *Organization `json:"organization,omitempty"`
}

type Organization struct {
	ID   string `json:"id"`
	Slug string `json:"slug"`
	Name string `json:"name"`
}

// ID is the stable local selector, or empty if the server didn't report a valid account.
func (a Account) ID() string {
	switch {
	case a.Kind == "personal" && a.Organization == nil:
		return "personal"
	case a.Kind == "organization" && a.Organization != nil:
		suffix, ok := strings.CutPrefix(a.Organization.ID, "org_")
		if ok && suffix != "" && !strings.ContainsFunc(suffix, func(r rune) bool {
			switch {
			case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '_':
				return false
			default:
				return true
			}
		}) {
			return a.Organization.ID
		}
		return ""
	default:
		return ""
	}
}

func (a Account) Label() string {
	switch {
	case a.ID() == "personal":
		return "Personal"
	case a.ID() != "":
		o := a.Organization
		// Treat names and slugs as data, never as terminal control sequences.
		clean := func(s string) string {
			return strings.Map(func(r rune) rune {
				if unicode.IsControl(r) || unicode.In(r, unicode.Cf, unicode.Zl, unicode.Zp) {
					return -1
				}
				return r
			}, s)
		}
		return fmt.Sprintf("%s (%s, %s)", clean(o.Name), clean(o.Slug), clean(o.ID))
	default:
		return "Unknown (API did not report it)"
	}
}

// Accounts keeps one verified grant per effective account on one API endpoint.
// Active is deliberately retained if its grant expires, so we don't fall back to another account.
type Accounts struct {
	Active string              `json:"active"`
	UserID string              `json:"userId"`
	Grants map[string]*Session `json:"grants"`
}

// Select resolves a saved context by stable ID first, then by an unambiguous slug.
func (a Accounts) Select(selector string) (string, error) {
	if selector == "" {
		if a.Active != "" {
			return a.Active, nil
		}
		return "", errors.New("no account context selected; run `hb account context list` or `hb login`")
	}
	if a.Grants[selector] != nil {
		return selector, nil
	}
	var found string
	for id, g := range a.Grants {
		if selector == "personal" || g == nil || g.Account.Organization == nil || g.Account.Organization.Slug != selector {
			continue
		}
		if found != "" {
			return "", fmt.Errorf("account slug %q is ambiguous; use an organization ID from `hb account context list`", selector)
		}
		found = id
	}
	if found != "" {
		return found, nil
	}
	if selector == "personal" {
		return "", errors.New("personal account is not authorized; run `hb login --personal`")
	}
	return "", fmt.Errorf("account %q is not authorized; run `hb account context list` or `hb login --orgs`", selector)
}

const accountsKey = "oauthAccounts"

func readAccounts(k *ophio.Ophio) (map[string]Accounts, error) {
	all := make(map[string]Accounts)
	if !k.Exists(accountsKey) {
		return all, nil
	}
	data, err := json.Marshal(k.Get(accountsKey))
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(data, &all); err != nil {
		return nil, fmt.Errorf("invalid saved OAuth accounts: %w", err)
	}
	if all == nil {
		all = make(map[string]Accounts)
	}
	return all, nil
}

// Use a delimiter-free key: ophio uses dots to address nested config values.
func accountScope(apiURL string) string { return fmt.Sprintf("%x", sha256.Sum256([]byte(apiURL))) }

func LoadAccounts(apiURL string) (Accounts, error) {
	k, err := loadFile()
	if err != nil {
		return Accounts{}, err
	}
	all, err := readAccounts(k)
	return all[accountScope(apiURL)], err
}

// UpdateAccounts changes an endpoint's grants and selection in the same private
// transaction as the legacy sign-in. The legacy sign-in is changed only if the
// callback assigns a different pointer.
func UpdateAccounts(ctx context.Context, apiURL string, update func(*Accounts, **Session) (bool, error)) error {
	return updateFile(ctx, func(k *ophio.Ophio) (bool, error) {
		all, err := readAccounts(k)
		if err != nil {
			return false, err
		}
		legacy, err := readSession(k)
		if err != nil {
			return false, err
		}
		old := legacy
		scope := accountScope(apiURL)
		accounts := all[scope]
		if accounts.Grants == nil {
			accounts.Grants = make(map[string]*Session)
		}
		changed, err := update(&accounts, &legacy)
		if err != nil || !changed {
			return false, err
		}
		if old != legacy {
			if err := setSession(k, legacy); err != nil {
				return false, err
			}
		}
		k.Delete(accountsKey)
		if accounts.Active == "" && len(accounts.Grants) == 0 {
			delete(all, scope)
		} else {
			all[scope] = accounts
		}
		if len(all) == 0 {
			return true, nil
		}
		data, err := json.Marshal(all)
		if err != nil {
			return false, err
		}
		var values map[string]any
		if err := json.Unmarshal(data, &values); err != nil {
			return false, err
		}
		return true, k.Set(accountsKey, values)
	})
}
