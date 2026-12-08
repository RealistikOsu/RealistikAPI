package websockets

import (
	"crypto/md5"
	"encoding/json"
	"fmt"

	"database/sql"

	"github.com/RealistikOsu/RealistikAPI/common"
)

type websocketUser struct {
	ID              int     `json:"id"`
	Username        string  `json:"username"`
	UserPrivileges  uint64  `json:"user_privileges"`
	TokenPrivileges uint64  `json:"token_privileges"`
	ApplicationID   *string `json:"application_id"`
}

type identifyMessage struct {
	Token    string `json:"token"`
	IsBearer bool   `json:"is_bearer"`
}

// Identify sets the identity of the user.
func Identify(c *conn, message incomingMessage) {
	var idMsg identifyMessage
	err := json.Unmarshal(message.Data, &idMsg)
	if err != nil {
		c.WriteJSON(TypeInvalidMessage, err.Error())
		return
	}

	// OAuth is gone. Bearer tokens still get the reply they got when the lookup failed.
	if idMsg.IsBearer {
		c.WriteJSON(TypeUnexpectedError, nil)
		return
	}

	var wsu websocketUser
	err = db.Get(&wsu, `
SELECT
	t.user as id, t.privileges as token_privileges,
	u.username, u.privileges as user_privileges
FROM tokens t
INNER JOIN users u ON t.user = u.id
WHERE t.token = ?`, fmt.Sprintf("%x", md5.Sum([]byte(idMsg.Token))))

	switch err {
	case nil:
		break
	case sql.ErrNoRows:
		c.WriteJSON(TypeNotFound, nil)
		return
	default:
		common.WSErr(err)
		c.WriteJSON(TypeUnexpectedError, nil)
		return
	}

	wsu.TokenPrivileges = uint64(
		common.Privileges(wsu.TokenPrivileges).CanOnly(
			common.UserPrivileges(wsu.UserPrivileges),
		),
	)

	c.Mtx.Lock()
	c.User = &wsu
	c.Mtx.Unlock()

	c.WriteJSON(TypeIdentified, wsu)
}
