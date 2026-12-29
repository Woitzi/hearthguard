package pair

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/Woitzi/hearthguard/internal/i18n"
)

// InTerminal lets this PC be managed and shows the code in the terminal; it ends when the
// main PC is connected. account "" = the first one with admin rights.
func InTerminal(ctx context.Context, account string) error {
	if account == "" {
		admins := Admins()
		if len(admins) == 0 {
			return errors.New(i18n.T("No account with admin rights was found on this PC."))
		}
		account = admins[0]
	}
	name, err := Offer(ctx, account, AsRoot(false), func(s Shown) {
		fmt.Printf(i18n.T("Code:    %s\nAddress: %s\n\nEnter the code on the main PC (\"Connect PC with a code\"). It is valid until %s, for one connection.\nWhoever enters it gets full control over this PC, with the account %s and root. Ctrl+C ends it.\n"),
			s.Code, strings.Join(s.Addresses, ", "), s.Until.Format("15:04"), account)
	})
	if err != nil {
		if ctx.Err() != nil {
			return errors.New(i18n.T("Cancelled. Nothing was changed on this PC."))
		}
		return err
	}
	fmt.Printf(i18n.T("Done: this PC is managed by %q now.\n"), name)
	return nil
}
