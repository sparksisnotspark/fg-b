package app

import (
	"context"

	"fg-b/internal/store"
)

// initLocalBackend opens the single-user database and loads settings into the
// app without any login step.
func (a *App) initLocalBackend() error {
	path, err := store.DBPath()
	if err != nil {
		return err
	}
	st, err := store.NewLocalStore(path)
	if err != nil {
		return err
	}
	u, err := st.Me(context.Background())
	if err != nil {
		_ = st.Close()
		return err
	}
	a.localStore = st
	a.api = st
	a.applyUser(u)
	a.loadBuiltinAPI()
	a.needRestore = true
	return nil
}

func (a *App) closeLocalBackend() error {
	if a.localStore != nil {
		return a.localStore.Close()
	}
	return nil
}
