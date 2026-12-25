package sessions

import (
	"github.com/Atharvmm/relay/internal/store"
)

func ImportInto(st *store.Store) (int, error) {
	return importSessions(st, ListExisting())
}

func importSessions(st *store.Store, existing []Session) (int, error) {
	imported := 0
	for _, sess := range existing {
		if sess.ID == "" {
			continue
		}
		existing, err := st.FindBySession(sess.Provider, sess.ID)
		if err != nil {
			return imported, err
		}
		if existing != nil {
			continue
		}
		cwd := sess.Cwd
		if cwd == "" {
			cwd = "."
		}
		if sess.WatchOnly {
			_, err = st.ImportWatchSession(sess.Provider, sess.ID, cwd, sess.Title, sess.UpdatedAt)
		} else {
			_, err = st.ImportSession(sess.Provider, sess.ID, cwd, sess.Title, sess.UpdatedAt)
		}
		if err != nil {
			return imported, err
		}
		imported++
	}
	return imported, nil
}
