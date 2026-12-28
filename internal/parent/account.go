package parent

import (
	"context"
	"crypto/rand"
	"math/big"

	"github.com/Woitzi/hearthguard/internal/remote"
)

// The accounts of the people on a PC.

func (h *Household) Accounts(ctx context.Context, id string) (accounts []remote.Account, err error) {
	err = h.on(id, func(pc remote.PC, pw string) (err error) {
		accounts, err = pc.Accounts(ctx, pw)
		return err
	})
	return accounts, err
}

func (h *Household) CreateAccount(ctx context.Context, id string, a remote.Account, password string, renew bool) error {
	return h.on(id, func(pc remote.PC, pw string) error { return pc.CreateAccount(ctx, pw, a, password, renew) })
}

// LockAccount locks an account and logs it out, or unlocks it.
func (h *Household) LockAccount(ctx context.Context, id, name string, lock bool) error {
	return h.on(id, func(pc remote.PC, pw string) error {
		if lock {
			return pc.LockAccount(ctx, pw, name)
		}
		return pc.UnlockAccount(ctx, pw, name)
	})
}

func (h *Household) SetAccountPassword(ctx context.Context, id, name, password string, renew bool) error {
	return h.on(id, func(pc remote.PC, pw string) error {
		err := pc.SetAccountPassword(ctx, pw, name, password, renew)
		if err == nil && name == pc.Admin && pw != "" { // the one entered before is no longer right
			h.SetPassword(id, password)
		}
		return err
	})
}

// NewPassword suggests a password that is easy to read out: no 0/o or 1/l.
func NewPassword() string {
	const chars = "abcdefghijkmnpqrstuvwxyz23456789"
	var b []byte
	for i := range 14 {
		if i == 4 || i == 9 {
			b = append(b, '-')
			continue
		}
		n, err := rand.Int(rand.Reader, big.NewInt(int64(len(chars))))
		if err != nil {
			panic(err) // no random numbers, no password
		}
		b = append(b, chars[n.Int64()])
	}
	return string(b)
}
