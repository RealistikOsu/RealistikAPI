package app

import (
	"crypto/md5"
	"database/sql"
	"fmt"
	"maps"
	"slices"
	"sync"
	"time"

	"github.com/jmoiron/sqlx"
	"github.com/RealistikOsu/RealistikAPI/common"
)

// GetTokenFull retrieves an user ID and their token privileges knowing their API token.
func GetTokenFull(token string, db *sqlx.DB) (common.Token, bool) {
	var (
		t             common.Token
		tokenPrivsRaw uint64
		userPrivsRaw  uint64
		priv8         bool
	)
	err := db.QueryRow(`SELECT
	t.id, t.user, t.privileges, t.private, u.privileges
FROM tokens t
LEFT JOIN users u ON u.id = t.user
WHERE token = ? LIMIT 1`,
		fmt.Sprintf("%x", md5.Sum([]byte(token)))).
		Scan(
			&t.ID, &t.UserID, &tokenPrivsRaw, &priv8, &userPrivsRaw,
		)
	if priv8 {
		// all privileges, they'll get removed by canOnly anyway.
		tokenPrivsRaw = (common.PrivilegeBeatmap << 1) - 1
	}
	t.UserPrivileges = common.UserPrivileges(userPrivsRaw)
	t.TokenPrivileges = common.Privileges(tokenPrivsRaw).CanOnly(t.UserPrivileges)
	switch {
	case err == sql.ErrNoRows:
		return common.Token{}, false
	case err != nil:
		common.GenericError(err)
		return common.Token{}, false
	default:
		markTokenUsed(t.ID)
		t.Value = token
		return t, true
	}
}

var (
	usedTokensMtx sync.Mutex
	usedTokens    = make(map[int]struct{})
)

func markTokenUsed(id int) {
	usedTokensMtx.Lock()
	usedTokens[id] = struct{}{}
	usedTokensMtx.Unlock()
}

func tokenUpdater(db *sqlx.DB) {
	for range time.Tick(10 * time.Second) {
		usedTokensMtx.Lock()
		ids := slices.Collect(maps.Keys(usedTokens))
		clear(usedTokens)
		usedTokensMtx.Unlock()

		if len(ids) == 0 {
			continue
		}

		q, a, _ := sqlx.In("UPDATE tokens SET last_updated = ? WHERE id IN (?)", time.Now().Unix(), ids)

		q = db.Rebind(q)
		_, err := db.Exec(q, a...)
		if err != nil {
			common.GenericError(err)
		}
	}
}
