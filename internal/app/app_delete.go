package app

import (
	"context"
	"fg-b/internal/apitypes"
	"fg-b/internal/browser"
	"fg-b/locales"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
)

func (a *App) askDeleteEnv(row envRow) {
	a.deleteTarget = deleteTarget{kind: "env", env: row}
	a.showDeleteDialog.Set(true)
}

func (a *App) askDeleteSelectedEnvs() {
	rows := a.selectedEnvRows()
	if len(rows) == 0 {
		return
	}
	a.deleteTarget = deleteTarget{kind: "env-batch", envs: rows}
	a.showDeleteDialog.Set(true)
}

func (a *App) askDeleteProxy(p apitypes.Proxy) {
	a.deleteTarget = deleteTarget{kind: "proxy", proxy: p}
	a.showDeleteDialog.Set(true)
}

func (a *App) confirmDelete(c *ui.Context) {
	t := a.deleteTarget
	a.showDeleteDialog.Set(false)
	api := a.api
	if t.kind == "env" {
		row := t.env
		if row.Mode == "cli" || a.mode() == "cli" {
			root := a.effectiveProfilesDir()
			a.exec(func() {
				if a.procs.Running(row.RecordID) {
					_ = a.stopProcessTree(row.RecordID)
				}
				ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
				defer cancel()
				if row.RecordID > 0 {
					if err := api.DeleteEnvironment(ctx, row.RecordID); err != nil {
						msg := friendlyErr(err)
						c.Post(func() { c.Toast(locales.ToastDeleteFailed(msg)) })
						return
					}
				}
				removed, rerr := browser.RemoveProfileDir(root, row.ProfileDir)
				c.Post(func() {
					msg := locales.ToastEnvDeleted(row.ProfileName)
					if rerr != nil {
						msg = locales.ToastEnvDeletedDirFailed(row.ProfileName, rerr.Error())
					} else if removed {
						msg = locales.ToastEnvDeletedCleaned(row.ProfileName)
					}
					c.Toast(msg)
					a.refreshData(c)
				})
			})
			return
		}
		apiKey := strings.TrimSpace(a.ysKey.Peek())
		factory := a.ysFactory
		a.exec(func() {
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			if row.Status == 1 {
				_ = factory(apiKey).CloseBrowser(ctx, row.BrowserID)
			}
			if err := factory(apiKey).DeleteEnvironments(ctx, []string{strconv.FormatInt(row.BrowserID, 10)}); err != nil {
				msg := friendlyErr(err)
				c.Post(func() { c.Toast(locales.ToastDeleteFailed(msg)) })
				return
			}
			if row.RecordID > 0 {
				_ = api.DeleteEnvironment(ctx, row.RecordID)
			}
			c.Post(func() {
				c.Toast(locales.ToastEnvDeleted(row.ProfileName))
				a.refreshData(c)
			})
		})
		return
	}
	if t.kind == "env-batch" {
		rows := t.envs
		isCLI := a.mode() == "cli"
		if !isCLI {
			isCLI = true
			for _, r := range rows {
				if r.Mode != "cli" {
					isCLI = false
					break
				}
			}
		}
		root := a.effectiveProfilesDir()
		apiKey := strings.TrimSpace(a.ysKey.Peek())
		factory := a.ysFactory
		a.exec(func() {
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second+time.Duration(len(rows))*5*time.Second)
			defer cancel()
			if isCLI {
				okCount, failCount, dirFailCount := 0, 0, 0
				firstErr, firstDirErr := "", ""
				var deletedIDs []int64
				for _, row := range rows {
					if row.RecordID > 0 && a.procs.Running(row.RecordID) {
						_ = a.stopProcessTree(row.RecordID)
					}
					if row.RecordID > 0 {
						if err := api.DeleteEnvironment(ctx, row.RecordID); err != nil {
							failCount++
							if firstErr == "" {
								firstErr = friendlyErr(err)
							}
							continue
						}
					}
					okCount++
					deletedIDs = append(deletedIDs, row.RecordID)
					if _, rerr := browser.RemoveProfileDir(root, row.ProfileDir); rerr != nil {
						dirFailCount++
						if firstDirErr == "" {
							firstDirErr = rerr.Error()
						}
					}
				}
				c.Post(func() {
					switch {
					case okCount == 0:
						c.Toast(locales.EnvBatchDeleteNone(firstErr))
					case failCount > 0:
						c.Toast(locales.EnvBatchDeletedPartial(okCount, failCount, firstErr))
					case dirFailCount > 0:
						c.Toast(locales.EnvBatchDeletedDirFailed(okCount, dirFailCount, firstDirErr))
					default:
						c.Toast(locales.EnvBatchDeleted(okCount))
					}
					a.removeEnvSelection(deletedIDs)
					a.refreshData(c)
				})
				return
			}
			// Legacy API-mode batch delete: close running browsers through the
			// YSBrowser service, delete them there and remove local records.
			okCount, failCount := 0, 0
			firstErr := ""
			var deletedIDs []int64
			for _, row := range rows {
				if row.Status == 1 {
					_ = factory(apiKey).CloseBrowser(ctx, row.BrowserID)
				}
				if err := factory(apiKey).DeleteEnvironments(ctx, []string{strconv.FormatInt(row.BrowserID, 10)}); err != nil {
					failCount++
					if firstErr == "" {
						firstErr = friendlyErr(err)
					}
					continue
				}
				if row.RecordID > 0 {
					_ = api.DeleteEnvironment(ctx, row.RecordID)
				}
				okCount++
				deletedIDs = append(deletedIDs, row.RecordID)
			}
			c.Post(func() {
				switch {
				case okCount == 0:
					c.Toast(locales.EnvBatchDeleteNone(firstErr))
				case failCount > 0:
					c.Toast(locales.EnvBatchDeletedPartial(okCount, failCount, firstErr))
				default:
					c.Toast(locales.EnvBatchDeleted(okCount))
				}
				a.removeEnvSelection(deletedIDs)
				a.refreshData(c)
			})
		})
		return
	}
	if t.kind == "account" {
		ac := t.account
		a.exec(func() {
			ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
			defer cancel()
			if err := api.DeleteAccount(ctx, ac.ID); err != nil {
				msg := friendlyErr(err)
				c.Post(func() { c.Toast(locales.ToastDeleteFailed(msg)) })
				return
			}
			c.Post(func() {
				c.Toast(locales.ToastAccountDeleted(accountDisplayName(ac)))
				a.refreshData(c)
			})
		})
		return
	}
	if t.kind == "group" {
		g := t.group
		a.exec(func() {
			ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
			defer cancel()
			if err := api.DeleteGroup(ctx, g.ID); err != nil {
				msg := friendlyErr(err)
				c.Post(func() { c.Toast(locales.ToastDeleteFailed(msg)) })
				return
			}
			c.Post(func() {
				c.Toast(locales.ToastGroupDeleted(g.Name))
				a.refreshData(c)
			})
		})
		return
	}
	if t.kind == "proxy" {
		p := t.proxy
		a.exec(func() {
			ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
			defer cancel()
			if err := api.DeleteProxy(ctx, p.ID); err != nil {
				msg := friendlyErr(err)
				c.Post(func() { c.Toast(locales.ToastDeleteFailed(msg)) })
				return
			}
			// Deleting the proxy may reset the global launch proxy selection.
			var me *apitypes.User
			if u, merr := api.Me(ctx); merr == nil {
				me = &u
			}
			c.Post(func() {
				if me != nil {
					a.applyUser(*me)
				}
				c.Toast(locales.ToastProxyDeleted(p.Name))
				a.refreshData(c)
			})
		})
	}
}

// --- global launch config ---
