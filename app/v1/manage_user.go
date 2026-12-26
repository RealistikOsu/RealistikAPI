package v1

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/RealistikOsu/RealistikAPI/common"
	redis "github.com/redis/go-redis/v9"
)

type setAllowedData struct {
	UserID  int `json:"user_id"`
	Allowed int `json:"allowed"`
}

// UserManageSetAllowedPOST allows to set the allowed status of an user.
func UserManageSetAllowedPOST(md common.MethodData) common.CodeMessager {
	var data setAllowedData
	if err := md.Unmarshal(&data); err != nil {
		return ErrBadJSON
	}
	if data.Allowed < 0 || data.Allowed > 2 {
		return common.SimpleResponse(400, "Allowed status must be between 0 and 2")
	}
	var banDatetime int64
	var privsSet string
	if data.Allowed == 0 {
		banDatetime = time.Now().Unix()
		privsSet = "privileges = (privileges & ~3)"
	} else if data.Allowed == 1 {
		banDatetime = 0
		privsSet = "privileges = (privileges | 3)"
	} else if data.Allowed == 2 {
		banDatetime = time.Now().Unix()
		privsSet = "privileges = (privileges | 2) & (privileges & ~1)"
	}
	_, err := md.DB.Exec("UPDATE users SET "+privsSet+", ban_datetime = ? WHERE id = ?", banDatetime, data.UserID)
	if err != nil {
		md.Err(err)
		return Err500
	}
	if data.Allowed == 1 {
		if err := rebuildOverall(md.R, data.UserID); err != nil {
			md.Err(err)
			return Err500
		}
	}
	rapLog(md, fmt.Sprintf("changed UserID:%d's allowed to %d. This was done using the API's terrible ManageSetAllowed.", data.UserID, data.Allowed))
	go fixPrivileges(data.UserID, md.DB)
	query := `
SELECT users.id, users.username, register_datetime, privileges,
	latest_activity, user_profiles.username_aka,
	users.country
FROM users
LEFT JOIN user_profiles
ON users.id=user_profiles.user_id
WHERE users.id=?
LIMIT 1`
	return userPutsSingle(md, md.DB.QueryRowx(query, data.UserID))
}

type userEditData struct {
	ID            int          `json:"id"`
	Username      *string      `json:"username"`
	UsernameAKA   *string      `json:"username_aka"`
	Privileges    *uint64      `json:"privileges"`
	Country       *string      `json:"country"`
	SilenceInfo   *silenceInfo `json:"silence_info"`
	ResetUserpage bool         `json:"reset_userpage"`
	//ResetAvatar bool `json:"reset_avatar"`
}

var privChangeList = [...]string{
	"banned",
	"locked",
	"restricted",
	"removed all restrictions on",
}

// UserEditPOST allows to edit an user's information.
func UserEditPOST(md common.MethodData) common.CodeMessager {
	var data userEditData
	if err := md.Unmarshal(&data); err != nil {
		return ErrBadJSON
	}

	if data.ID == 0 {
		return common.SimpleResponse(404, "That user could not be found")
	}

	var prevUser struct {
		Username   string
		Privileges uint64
	}
	err := md.DB.Get(&prevUser, "SELECT username, privileges FROM users WHERE id = ? LIMIT 1", data.ID)

	switch err {
	case nil: // carry on
	case sql.ErrNoRows:
		return common.SimpleResponse(404, "That user could not be found")
	default:
		md.Err(err)
		return Err500
	}

	const initQuery = "UPDATE users SET\n"
	q := initQuery
	var args []interface{}

	const profileInitQuery = "UPDATE user_profiles SET\n"
	profileQ := profileInitQuery
	var profileArgs []interface{}

	if common.UserPrivileges(prevUser.Privileges)&common.AdminPrivilegeManageUsers != 0 &&
		data.ID != md.User.UserID {
		return common.SimpleResponse(403, "Can't edit that user")
	}

	var isBanned bool
	var isUnbanned bool
	var isSilenced bool
	var privilegesChanged bool
	if data.Privileges != nil {
		// If we want to modify privileges other than Normal/Public, we need to have
		// the right privilege ourselves and AdminManageUsers won't suffice.
		if (*data.Privileges&^3) != (prevUser.Privileges&^3) &&
			md.User.UserPrivileges&common.AdminPrivilegeManagePrivilege == 0 {
			return common.SimpleResponse(403, "Can't modify user privileges without AdminManagePrivileges")
		}
		q += "privileges = ?,\n"
		args = append(args, *data.Privileges)

		privilegesChanged = *data.Privileges != prevUser.Privileges
		isBanned = privilegesChanged && *data.Privileges&uint64(common.UserPrivilegeNormal) == 0

		// UserPublic became 0, so banned or restricted
		const uPublic = uint64(common.UserPrivilegePublic)
		if *data.Privileges&uPublic == 0 && prevUser.Privileges&uPublic != 0 {
			q += "ban_datetime = ?,\n"
			args = append(args, time.Now().Unix())
		}
		isUnbanned = *data.Privileges&uPublic != 0 && prevUser.Privileges&uPublic == 0

		// If we modified other privileges apart from Normal and Public, we use a generic
		// "changed user's privileges". Otherwise, we are more descriptive.
		if *data.Privileges^prevUser.Privileges > 3 {
			rapLog(md, fmt.Sprintf("has changed %s's privileges", prevUser.Username))
		} else {
			rapLog(md, fmt.Sprintf("has %s %s", privChangeList[*data.Privileges&3], prevUser.Username))
		}
	}
	if data.Username != nil {
		if strings.Contains(*data.Username, " ") && strings.Contains(*data.Username, "_") {
			return common.SimpleResponse(400, "Mixed spaces and underscores")
		}
		if usernameAvailable(md, *data.Username, data.ID) {
			return common.SimpleResponse(409, "User with that username exists")
		}
		jsonData, _ := json.Marshal(struct {
			UserID      int    `json:"userID"`
			NewUsername string `json:"newUsername"`
		}{data.ID, *data.Username})
		md.R.Publish(context.Background(), "peppy:change_username", string(jsonData))
	}
	if data.UsernameAKA != nil {
		profileQ += "username_aka = ?,\n"
		profileArgs = append(profileArgs, *data.UsernameAKA)
	}
	if data.Country != nil {
		q += "country = ?,\n"
		args = append(args, *data.Country)
		rapLog(md, fmt.Sprintf("has changed %s country to %s", prevUser.Username, *data.Country))
		appendToUserNotes(md, "country changed to "+*data.Country, data.ID)
	}
	if data.SilenceInfo != nil && md.User.UserPrivileges&common.AdminPrivilegeSilenceUsers != 0 {
		q += "silence_end = ?, silence_reason = ?,\n"
		args = append(args, time.Time(data.SilenceInfo.End).Unix(), data.SilenceInfo.Reason)
		isSilenced = true
	}
	if data.ResetUserpage {
		profileQ += "userpage_content = '',\n"
	}

	if q != initQuery {
		q = q[:len(q)-2] + " WHERE id = ? LIMIT 1"
		args = append(args, data.ID)
		_, err = md.DB.Exec(q, args...)
		if err != nil {
			md.Err(err)
			return Err500
		}

	}
	if profileQ != profileInitQuery {
		profileQ = profileQ[:len(profileQ)-2] + " WHERE user_id = ? LIMIT 1"
		profileArgs = append(profileArgs, data.ID)
		_, err = md.DB.Exec(profileQ, profileArgs...)
		if err != nil {
			md.Err(err)
			return Err500
		}
	}

	if isUnbanned {
		if err := rebuildOverall(md.R, data.ID); err != nil {
			md.Err(err)
			return Err500
		}
	}

	if isBanned {
		err = tellBancho(md.R, "peppy:ban", strconv.Itoa(data.ID))
	} else if privilegesChanged {
		err = tellBancho(md.R, "peppy:refresh_privs", strconv.Itoa(data.ID))
	}
	if err != nil {
		md.Err(err)
		return Err500
	}
	if isSilenced {
		left := max(0, time.Time(data.SilenceInfo.End).Unix()-time.Now().Unix())
		if err := tellBancho(md.R, "peppy:silence", fmt.Sprintf("%d:%d", data.ID, left)); err != nil {
			md.Err(err)
			return Err500
		}
	}

	rapLog(md, fmt.Sprintf("has updated user %s", prevUser.Username))

	return userPutsSingle(md, md.DB.QueryRowx(userFields+" WHERE users.id = ? LIMIT 1", data.ID))
}

func tellBancho(r *redis.Client, channel, message string) error {
	return r.Publish(context.Background(), channel, message).Err()
}

// rebuildOverall has the performance service rebuild a player's overall totals and board places.
func rebuildOverall(r *redis.Client, user int) error {
	return r.LPush(context.Background(), "osu-queue:performance", fmt.Sprintf(`{"table":"overall","user_id":%d}`, user)).Err()
}

type wipeUserData struct {
	ID    int   `json:"id"`
	Modes []int `json:"modes"`
}

// WipeUserPOST wipes an user's scores.
func WipeUserPOST(md common.MethodData) common.CodeMessager {
	var data wipeUserData
	if err := md.Unmarshal(&data); err != nil {
		return ErrBadJSON
	}
	if data.ID == 0 {
		return ErrMissingField("id")
	}
	if len(data.Modes) == 0 {
		return ErrMissingField("modes")
	}

	var userData struct {
		Username   string
		Privileges uint64
	}
	err := md.DB.Get(&userData, "SELECT username, privileges FROM users WHERE id = ?", data.ID)
	switch err {
	case sql.ErrNoRows:
		return common.SimpleResponse(404, "That user could not be found!")
	case nil: // carry on
	default:
		md.Err(err)
		return Err500
	}

	if common.UserPrivileges(userData.Privileges)&common.AdminPrivilegeManageUsers != 0 {
		return common.SimpleResponse(403, "Can't edit that user")
	}

	tx, err := md.DB.Beginx()
	if err != nil {
		md.Err(err)
		return Err500
	}
	defer tx.Rollback()

	// The backup is copied by column name, so a column scores_new_removed lacks fails the wipe.
	var columns string
	err = tx.Get(&columns, "SELECT GROUP_CONCAT(CONCAT('`', column_name, '`')) FROM information_schema.columns "+
		"WHERE table_schema = DATABASE() AND table_name = 'scores_new'")
	if err != nil {
		md.Err(err)
		return Err500
	}

	for _, mode := range data.Modes {
		if mode < 0 || mode > 3 {
			continue
		}
		const plays = " FROM scores_new WHERE user_id = ? AND client = 0 AND variant = 0 AND ruleset_id = ?"
		_, err = tx.Exec("INSERT INTO scores_new_removed ("+columns+") SELECT "+columns+plays, data.ID, mode)
		if err != nil {
			md.Err(err)
			return Err500
		}
		_, err = tx.Exec("DELETE"+plays, data.ID, mode)
		if err != nil {
			md.Err(err)
			return Err500
		}
		_, err = tx.Exec(`UPDATE user_stats SET total_score = 0, ranked_score = 0, replays_watched = 0,
			playcount = 0, accuracy = 0, total_hits = 0, level = 0, pp = 0
			WHERE user_id = ? AND client = 0 AND variant = 0 AND mode = ?`, data.ID, mode)
		if err != nil {
			md.Err(err)
			return Err500
		}
		_, err = tx.Exec("DELETE FROM users_beatmap_playcount WHERE user_id = ? AND game_mode = ?", data.ID, mode)
		if err != nil {
			md.Err(err)
			return Err500
		}
	}

	if err = tx.Commit(); err != nil {
		md.Err(err)
		return Err500
	}

	if err = rebuildOverall(md.R, data.ID); err != nil {
		md.Err(err)
		return Err500
	}

	rapLog(md, fmt.Sprintf("has wiped %s's account", userData.Username))

	return userPutsSingle(md, md.DB.QueryRowx(userFields+" WHERE users.id = ? LIMIT 1", data.ID))
}

func appendToUserNotes(md common.MethodData, message string, user int) {
	message = "\n[" + time.Now().Format("2006-01-02 15:04:05") + "] API: " + message
	_, err := md.DB.Exec("UPDATE users SET notes = CONCAT(COALESCE(notes, ''), ?) WHERE id = ?",
		message, user)
	if err != nil {
		md.Err(err)
	}
}

func usernameAvailable(md common.MethodData, u string, userID int) (r bool) {
	err := md.DB.QueryRow("SELECT EXISTS(SELECT 1 FROM users WHERE username_safe = ? AND id != ?)", common.SafeUsername(u), userID).Scan(&r)
	if err != nil && err != sql.ErrNoRows {
		md.Err(err)
	}
	return
}
