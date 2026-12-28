package app

import (
	"context"
	"errors"
	"fg-b/internal/apitypes"
	"fg-b/locales"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
)

func accountBindingLabel(typ, name string) string {
	typ, name = strings.TrimSpace(typ), strings.TrimSpace(name)
	switch {
	case name == "":
		return typ
	case typ == "" || typ == name:
		return name
	default:
		return typ + " · " + name
	}
}

// envAccountLabels resolves bound account IDs to display labels. Unknown IDs
// (for example an account deleted by another session) are skipped.
func (a *App) envAccountLabels(ids []int64) []string {
	if len(ids) == 0 {
		return nil
	}
	byID := make(map[int64]apitypes.Account, len(a.accounts.Get()))
	for _, ac := range a.accounts.Get() {
		byID[ac.ID] = ac
	}
	out := make([]string, 0, len(ids))
	for _, id := range ids {
		if ac, ok := byID[id]; ok {
			out = append(out, accountBindingLabel(ac.AccountType, accountDisplayName(ac)))
		}
	}
	return out
}

// envAccountSelectionText joins the currently selected accounts in the dialog.
func (a *App) envAccountSelectionText() string {
	sel := a.envAccounts.Get()
	if len(sel) == 0 {
		return locales.EnvAccountUnbound()
	}
	ids := make([]int64, 0, len(sel))
	for _, raw := range sel {
		if id, err := strconv.ParseInt(raw, 10, 64); err == nil {
			ids = append(ids, id)
		}
	}
	labels := a.envAccountLabels(ids)
	if len(labels) == 0 {
		return locales.EnvAccountUnbound()
	}
	return strings.Join(labels, ", ")
}

// resolveCLIAccounts maps the dialog's selected IDs to account IDs; empty is
// valid and returns a non-nil slice so the API clears the binding.
func resolveCLIAccounts(accounts []apitypes.Account, selected []string) ([]int64, bool) {
	valid := make(map[int64]bool, len(accounts))
	for _, ac := range accounts {
		valid[ac.ID] = true
	}
	out := make([]int64, 0, len(selected))
	seen := make(map[int64]bool, len(selected))
	for _, raw := range selected {
		id, err := strconv.ParseInt(strings.TrimSpace(raw), 10, 64)
		if err != nil || id <= 0 || !valid[id] {
			return nil, false
		}
		if !seen[id] {
			seen[id] = true
			out = append(out, id)
		}
	}
	return out, true
}

func (a *App) accountTypeOptionLabel(v string) string {
	if v == "Other" {
		return locales.AccountTypeOther()
	}
	return v
}

// accountTypeOptionValues keeps a legacy/custom value selectable when editing.
func (a *App) accountTypeOptionValues() []string {
	vals := append([]string(nil), accountTypeOptions...)
	if cur := strings.TrimSpace(a.acType.Peek()); cur != "" && !slices.Contains(vals, cur) {
		vals = append(vals, cur)
	}
	return vals
}

// accountByID looks up an account in the tenant's loaded account list.
func (a *App) accountByID(id int64) (apitypes.Account, bool) {
	for _, ac := range a.accounts.Peek() {
		if ac.ID == id {
			return ac, true
		}
	}
	return apitypes.Account{}, false
}

// openEnvDetail shows the read-only details of a browser window, including
// its bound accounts. Clicking the window name or account line calls this.
func (a *App) openEnvDetail(r envRow) {
	cp := r
	cp.AccountIDs = append([]int64(nil), r.AccountIDs...)
	a.envDetailRow.Set(&cp)
	a.showEnvDetail.Set(true)
}

func accountDisplayName(ac apitypes.Account) string {
	for _, v := range []string{ac.Username, ac.Email, ac.PlatformUID, ac.AccountType} {
		if v = strings.TrimSpace(v); v != "" {
			return v
		}
	}
	return strconv.FormatInt(ac.ID, 10)
}

func (a *App) openNewAccountDialog() {
	a.editingAccountID = 0
	a.accountDialogTitle.Set(locales.AccountDialogAdd())
	a.accountError.Set("")
	a.acType.Set("Twitter")
	a.acUsername.Set("")
	a.acPassword.Set("")
	a.acEmail.Set("")
	a.acPhone.Set("")
	a.acPlatformUID.Set("")
	a.acHomepage.Set("")
	a.acTwoFA.Set("")
	a.acRecoveryEmail.Set("")
	a.acRemark.Set("")
	a.showAccountDialog.Set(true)
}

func (a *App) openEditAccountDialog(ac apitypes.Account) {
	a.editingAccountID = ac.ID
	a.accountDialogTitle.Set(locales.AccountDialogEdit())
	a.accountError.Set("")
	a.acType.Set(ac.AccountType)
	a.acUsername.Set(ac.Username)
	a.acPassword.Set(ac.Password)
	a.acEmail.Set(ac.Email)
	a.acPhone.Set(ac.Phone)
	a.acPlatformUID.Set(ac.PlatformUID)
	a.acHomepage.Set(ac.HomepageURL)
	a.acTwoFA.Set(ac.TwoFASecret)
	a.acRecoveryEmail.Set(ac.RecoveryEmail)
	a.acRemark.Set(ac.Remark)
	a.showAccountDialog.Set(true)
}

func validateAccountForm(typeVal, username, password, email, phone, uid, homepage, twofa, recovery, remark string) (apitypes.Account, error) {
	ac := apitypes.Account{
		AccountType:   strings.TrimSpace(typeVal),
		Username:      strings.TrimSpace(username),
		Password:      password,
		Email:         strings.TrimSpace(email),
		Phone:         strings.TrimSpace(phone),
		PlatformUID:   strings.TrimSpace(uid),
		HomepageURL:   strings.TrimSpace(homepage),
		TwoFASecret:   strings.TrimSpace(twofa),
		RecoveryEmail: strings.TrimSpace(recovery),
		Remark:        strings.TrimSpace(remark),
	}
	if ac.AccountType == "" || len(ac.AccountType) > 64 {
		return ac, errors.New(locales.AccountErrType())
	}
	if len(ac.Username) > 255 || len(ac.Password) > 512 || len(ac.Email) > 254 ||
		len(ac.Phone) > 64 || len(ac.PlatformUID) > 128 || len(ac.HomepageURL) > 1024 ||
		len(ac.TwoFASecret) > 512 || len(ac.RecoveryEmail) > 254 || len(ac.Remark) > 2000 {
		return ac, errors.New(locales.AccountErrTooLong())
	}
	return ac, nil
}

func (a *App) saveAccount(c *ui.Context) {
	if a.busy.Peek() {
		return
	}
	ac, err := validateAccountForm(
		a.acType.Peek(), a.acUsername.Peek(), a.acPassword.Peek(), a.acEmail.Peek(),
		a.acPhone.Peek(), a.acPlatformUID.Peek(), a.acHomepage.Peek(), a.acTwoFA.Peek(),
		a.acRecoveryEmail.Peek(), a.acRemark.Peek(),
	)
	if err != nil {
		a.accountError.Set(err.Error())
		return
	}
	a.accountError.Set("")
	editID := a.editingAccountID
	api := a.api
	a.exec(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		if editID > 0 {
			_, err = api.UpdateAccount(ctx, editID, ac)
		} else {
			_, err = api.CreateAccount(ctx, ac)
		}
		if err != nil {
			e := friendlyErr(err)
			c.Post(func() { a.accountError.Set(e) })
			return
		}
		c.Post(func() {
			a.showAccountDialog.Set(false)
			a.editingAccountID = 0
			if editID > 0 {
				c.Toast(locales.ToastAccountUpdated())
			} else {
				c.Toast(locales.ToastAccountAdded())
			}
			a.refreshData(c)
		})
	})
}

func (a *App) askDeleteAccount(ac apitypes.Account) {
	a.deleteTarget = deleteTarget{kind: "account", account: ac}
	a.showDeleteDialog.Set(true)
}

// --- delete confirmation ---
