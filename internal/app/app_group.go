package app

import (
	"context"
	"errors"
	"fg-b/internal/apitypes"
	"fg-b/locales"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
)

func (a *App) openNewGroupDialog() {
	a.editingGroupID = 0
	a.groupDialogTitle.Set(locales.GroupDialogAdd())
	a.groupError.Set("")
	a.gName.Set("")
	a.gSort.Set("0")
	a.showGroupDialog.Set(true)
}

func (a *App) openEditGroupDialog(g apitypes.Group) {
	a.editingGroupID = g.ID
	a.groupDialogTitle.Set(locales.GroupDialogEdit())
	a.groupError.Set("")
	a.gName.Set(g.Name)
	a.gSort.Set(strconv.Itoa(g.Sort))
	a.showGroupDialog.Set(true)
}

func validateGroupForm(name, sortStr string) (apitypes.Group, error) {
	var g apitypes.Group
	g.Name = strings.TrimSpace(name)
	if g.Name == "" || len(g.Name) > 64 {
		return g, errors.New(locales.GroupErrName())
	}
	sort, err := strconv.Atoi(strings.TrimSpace(sortStr))
	if err != nil || sort < -999999 || sort > 999999 {
		return g, errors.New(locales.GroupErrSort())
	}
	g.Sort = sort
	return g, nil
}

func (a *App) saveGroup(c *ui.Context) {
	if a.busy.Peek() {
		return
	}
	g, err := validateGroupForm(a.gName.Peek(), a.gSort.Peek())
	if err != nil {
		a.groupError.Set(err.Error())
		return
	}
	a.groupError.Set("")
	editID := a.editingGroupID
	api := a.api
	a.exec(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		if editID > 0 {
			_, err = api.UpdateGroup(ctx, editID, g)
		} else {
			_, err = api.CreateGroup(ctx, g)
		}
		if err != nil {
			e := friendlyErr(err)
			c.Post(func() { a.groupError.Set(e) })
			return
		}
		c.Post(func() {
			a.showGroupDialog.Set(false)
			a.editingGroupID = 0
			if editID > 0 {
				c.Toast(locales.ToastGroupUpdated())
			} else {
				c.Toast(locales.ToastGroupAdded())
			}
			a.refreshData(c)
		})
	})
}

func copyGroupName(base string, existing map[string]bool) string {
	for n := 1; ; n++ {
		suffix := locales.GroupCopySuffix()
		if n > 1 {
			suffix = locales.GroupCopySuffixN(n)
		}
		maxBase := 64 - len(suffix)
		b := base
		if len(b) > maxBase {
			runes := []rune(b)
			for len(string(runes)) > maxBase {
				runes = runes[:len(runes)-1]
			}
			b = string(runes)
		}
		cand := b + suffix
		if !existing[strings.ToLower(cand)] {
			return cand
		}
	}
}

func (a *App) duplicateGroup(c *ui.Context, g apitypes.Group) {
	if a.busy.Peek() {
		return
	}
	names := make(map[string]bool, len(a.appGroups.Peek()))
	for _, ex := range a.appGroups.Peek() {
		names[strings.ToLower(ex.Name)] = true
	}
	cp := apitypes.Group{Name: copyGroupName(g.Name, names), Sort: g.Sort}
	api := a.api
	a.exec(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		if _, err := api.CreateGroup(ctx, cp); err != nil {
			msg := friendlyErr(err)
			c.Post(func() { c.Toast(locales.ToastCopyGroupFailed(msg)) })
			return
		}
		c.Post(func() {
			c.Toast(locales.ToastGroupCopied(cp.Name))
			a.refreshData(c)
		})
	})
}

func (a *App) askDeleteGroup(g apitypes.Group) {
	a.deleteTarget = deleteTarget{kind: "group", group: g}
	a.showDeleteDialog.Set(true)
}

// --- account actions ---

// accountBindingLabel renders "Type · Username" for a bound account.
